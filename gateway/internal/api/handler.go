package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/shared/problem"
	"github.com/kodeandr/go_development/shared/session"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const maxBodyBytes = 1 << 20

type handler struct {
	auth   rpc.AuthClient
	ledger rpc.LedgerClient
	log    *slog.Logger
}

func New(auth rpc.AuthClient, ledger rpc.LedgerClient, verifier *session.Verifier, log *slog.Logger, timeout time.Duration) http.Handler {
	h := &handler{auth: auth, ledger: ledger, log: log}
	type route struct {
		public  bool
		methods map[string]http.HandlerFunc
	}
	routes := map[string]route{
		"/ping":                        {true, map[string]http.HandlerFunc{"GET": ping}},
		"/api/auth/register":           {true, map[string]http.HandlerFunc{"POST": h.register}},
		"/api/auth/login":              {true, map[string]http.HandlerFunc{"POST": h.login}},
		"/api/budgets":                 {false, map[string]http.HandlerFunc{"GET": h.listBudgets, "POST": h.putBudget}},
		"/api/transactions":            {false, map[string]http.HandlerFunc{"GET": h.listExpenses, "POST": h.addExpense}},
		"/api/reports/summary":         {false, map[string]http.HandlerFunc{"GET": h.report}},
		"/api/transactions/import.csv": {false, map[string]http.HandlerFunc{"POST": h.importCSV}},
		"/api/transactions/export.csv": {false, map[string]http.HandlerFunc{"GET": h.exportCSV}},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		defer func() {
			log.Info("HTTP request", "request_id", id, "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
		}()
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if r.Body != nil && r.Body != http.NoBody {
			controller := http.NewResponseController(w)
			done := make(chan struct{})
			stop := context.AfterFunc(ctx, func() {
				_ = controller.SetReadDeadline(time.Now())
				close(done)
			})
			defer func() {
				if !stop() {
					<-done
				}
			}()
		}
		entry, ok := routes[r.URL.Path]
		if !ok {
			writeError(w, http.StatusNotFound, &rpc.ErrorDetail{Code: "NOT_FOUND", Message: "route not found"})
			return
		}
		ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", id)
		if !entry.public {
			header := r.Header.Values("Authorization")
			if len(header) != 1 {
				h.fail(ctx, w, problem.Unauthorized())
				return
			}
			if _, err := verifier.Subject(header[0]); err != nil {
				h.fail(ctx, w, err)
				return
			}
			ctx = metadata.AppendToOutgoingContext(ctx, "authorization", header[0])
		}
		action, ok := entry.methods[r.Method]
		if !ok {
			allowed := make([]string, 0, len(entry.methods))
			for method := range entry.methods {
				allowed = append(allowed, method)
			}
			slices.Sort(allowed)
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, http.StatusMethodNotAllowed, &rpc.ErrorDetail{Code: "METHOD_NOT_ALLOWED", Message: "method not allowed"})
			return
		}
		action(w, r.WithContext(ctx))
	})
}

func ping(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "pong")
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, detail *rpc.ErrorDetail) {
	if code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	writeJSON(w, code, struct {
		Error     *rpc.ErrorDetail `json:"error"`
		RequestID string           `json:"request_id"`
	}{Error: detail, RequestID: w.Header().Get("X-Request-ID")})
}

func (h *handler) fail(ctx context.Context, w http.ResponseWriter, err error) {
	var bodyErr *httpProblem
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if errors.As(err, &bodyErr) {
		writeError(w, bodyErr.status, bodyErr.detail)
		return
	}
	if local, ok := problem.From(err); ok {
		err = problem.RPC(local)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		err = problem.RPC(err)
	}
	st := status.Convert(err)
	code, detail := httpStatus(st.Code())
	for _, item := range st.Details() {
		if issue, ok := item.(*rpc.ErrorDetail); ok && code < 500 {
			detail = issue
			break
		}
	}
	if code >= 500 {
		h.log.Warn("upstream request failed", "request_id", w.Header().Get("X-Request-ID"), "code", st.Code())
	}
	writeError(w, code, detail)
}

func httpStatus(code codes.Code) (int, *rpc.ErrorDetail) {
	switch code {
	case codes.InvalidArgument:
		return 400, &rpc.ErrorDetail{Code: "INVALID_ARGUMENT", Message: "invalid request"}
	case codes.Unauthenticated:
		return 401, problem.Unauthorized().Detail()
	case codes.PermissionDenied:
		return 403, &rpc.ErrorDetail{Code: "FORBIDDEN", Message: "access denied"}
	case codes.AlreadyExists, codes.FailedPrecondition, codes.Aborted:
		return 409, &rpc.ErrorDetail{Code: "CONFLICT", Message: "request conflicts with stored data"}
	case codes.ResourceExhausted:
		return 413, &rpc.ErrorDetail{Code: "PAYLOAD_TOO_LARGE", Message: "request exceeds the supported size"}
	case codes.Unavailable:
		return 503, &rpc.ErrorDetail{Code: "UNAVAILABLE", Message: "service unavailable"}
	case codes.Canceled, codes.DeadlineExceeded:
		return 504, &rpc.ErrorDetail{Code: "TIMEOUT", Message: "request canceled or timed out"}
	default:
		return 500, &rpc.ErrorDetail{Code: "INTERNAL", Message: "internal server error"}
	}
}

type httpProblem struct {
	status int
	detail *rpc.ErrorDetail
}

func (e *httpProblem) Error() string { return e.detail.GetMessage() }

func ensureMedia(r *http.Request, expected string) error {
	actual, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || actual != expected {
		return &httpProblem{415, &rpc.ErrorDetail{Code: "UNSUPPORTED_MEDIA_TYPE", Message: "expected " + expected}}
	}
	return nil
}

func readJSON[T any](w http.ResponseWriter, r *http.Request) (*T, error) {
	if err := ensureMedia(r, "application/json"); err != nil {
		return nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var value *T
	if err := decoder.Decode(&value); err != nil {
		return nil, jsonError(err)
	}
	if value == nil {
		return nil, jsonError(nil)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, jsonError(err)
	}
	return value, nil
}

func jsonError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &httpProblem{413, &rpc.ErrorDetail{Code: "PAYLOAD_TOO_LARGE", Message: "request body must be at most 1 MiB"}}
	}
	return problem.Invalid("", "expected one JSON object in the documented format")
}
