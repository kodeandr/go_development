package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Ledger interface {
	SetBudget(context.Context, domain.Budget) (domain.Budget, error)
	ListBudgets(context.Context) ([]domain.Budget, error)
	AddTransaction(context.Context, *domain.Transaction) error
	ImportTransactions(context.Context, []domain.Transaction, int) (domain.ImportSummary, error)
	ListTransactions(context.Context) ([]domain.Transaction, error)
	GetReportSummary(context.Context, string, string) (domain.ReportSummary, error)
}

type handler struct {
	ledger Ledger
	log    *slog.Logger
}

func New(service Ledger, health func(context.Context) error, logger *slog.Logger, requestTimeout time.Duration) http.Handler {
	h := &handler{ledger: service, log: logger}
	healthHandler := func(w http.ResponseWriter, r *http.Request) {
		// Leave time for the handler to return 503 before the HTTP deadline.
		ctx, cancel := context.WithTimeout(r.Context(), min(time.Second, requestTimeout/2))
		defer cancel()
		if err := health(ctx); err != nil {
			logger.Error("health check failed", "error", err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "dependencies unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	routes := map[string]map[string]http.HandlerFunc{
		"/api/budgets":           {http.MethodPost: h.setBudget, http.MethodGet: h.listBudgets},
		"/api/transactions":      {http.MethodPost: h.addTransaction, http.MethodGet: h.listTransactions},
		"/api/transactions/bulk": {http.MethodPost: h.importTransactions},
		"/api/reports/summary":   {http.MethodGet: h.reportSummary},
		"/ready":                 {http.MethodGet: healthHandler},
		"/healthz":               {http.MethodGet: healthHandler},
		"/ping": {http.MethodGet: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, "pong")
		}},
	}
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods, exists := routes[r.URL.Path]
		if !exists {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		next, exists := methods[r.Method]
		if !exists {
			allowed := make([]string, 0, len(methods))
			for method := range methods {
				allowed = append(allowed, method)
			}
			sort.Strings(allowed)
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		next(w, r)
	})
	return Logging(logger)(WithRequestTimeout(requestTimeout)(router))
}

func (h *handler) setBudget(w http.ResponseWriter, r *http.Request) {
	var request CreateBudgetRequest
	if !decodeJSON(w, r, &request, "object") {
		return
	}
	budget, err := h.ledger.SetBudget(r.Context(), request.toDomain())
	if err != nil {
		h.writeError(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusCreated, budgetResponse(budget))
}

func (h *handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	budgets, err := h.ledger.ListBudgets(r.Context())
	if err != nil {
		h.writeError(r.Context(), w, err)
		return
	}
	response := make([]BudgetResponse, 0, len(budgets))
	for _, budget := range budgets {
		response = append(response, budgetResponse(budget))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *handler) addTransaction(w http.ResponseWriter, r *http.Request) {
	var request CreateTransactionRequest
	if !decodeJSON(w, r, &request, "object") {
		return
	}
	transaction := request.toDomain()
	if err := h.ledger.AddTransaction(r.Context(), &transaction); err != nil {
		h.writeError(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusCreated, transactionResponse(transaction))
}

func (h *handler) listTransactions(w http.ResponseWriter, r *http.Request) {
	transactions, err := h.ledger.ListTransactions(r.Context())
	if err != nil {
		h.writeError(r.Context(), w, err)
		return
	}
	response := make([]TransactionResponse, 0, len(transactions))
	for _, tx := range transactions {
		response = append(response, transactionResponse(tx))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *handler) reportSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.ledger.GetReportSummary(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		h.writeError(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusOK, reportResponse(summary))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, result any, shape string) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be application/json"})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(result); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request must contain one JSON " + shape})
		return false
	}
	return true
}

func (h *handler) writeError(ctx context.Context, w http.ResponseWriter, err error) {
	var validationError *domain.ValidationError
	rpc := status.Convert(err)
	switch {
	case ctx.Err() != nil, errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled),
		rpc.Code() == codes.DeadlineExceeded, rpc.Code() == codes.Canceled:
		writeRequestTimeout(w)
	case errors.Is(err, domain.ErrBudgetExceeded), rpc.Code() == codes.FailedPrecondition, rpc.Code() == codes.Aborted:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "budget exceeded"})
	case rpc.Code() == codes.InvalidArgument:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": rpc.Message()})
	case errors.As(err, &validationError):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": validationError.Error()})
	default:
		h.log.Error("request failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
