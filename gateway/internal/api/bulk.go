package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/kodeandr/go_development/ledger/domain"
)

type importRowErrorResponse struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type importSummaryResponse struct {
	Accepted int64                    `json:"accepted"`
	Rejected int64                    `json:"rejected"`
	Errors   []importRowErrorResponse `json:"errors"`
}

func (h *handler) importTransactions(w http.ResponseWriter, r *http.Request) {
	workers, err := importWorkerCount(r.URL.RawQuery)
	if err != nil {
		h.writeError(r.Context(), w, err)
		return
	}

	var requests []*CreateTransactionRequest
	if !decodeJSON(w, r, &requests, "array") {
		return
	}
	if requests == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request must contain one JSON array"})
		return
	}
	items := make([]domain.Transaction, len(requests))
	for index, request := range requests {
		if request == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("transaction at index %d must be a JSON object", index),
			})
			return
		}
		items[index] = request.toDomain()
	}

	ctx := r.Context()
	summary, err := h.ledger.ImportTransactions(ctx, items, workers)
	if err != nil {
		if ctx.Err() != nil {
			h.log.Info("bulk import canceled", "accepted", summary.Accepted, "rejected", summary.Rejected, "error", err)
		}
		h.writeError(ctx, w, err)
		return
	}

	response := importSummaryResponse{
		Accepted: summary.Accepted,
		Rejected: summary.Rejected,
		Errors:   make([]importRowErrorResponse, 0, len(summary.Errors)),
	}
	for _, row := range summary.Errors {
		response.Errors = append(response.Errors, importRowErrorResponse{
			Index: row.Index,
			Error: h.importRowErrorMessage(row),
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func importWorkerCount(rawQuery string) (int, error) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return 0, &domain.ValidationError{Message: "invalid query parameters"}
	}
	values := query["workers"]
	if len(values) == 0 {
		return domain.DefaultImportWorkers, nil
	}
	if len(values) == 1 {
		workers, err := strconv.Atoi(values[0])
		if err == nil {
			return workers, domain.ValidateImportWorkers(workers)
		}
	}
	return 0, &domain.ValidationError{Message: "workers must be a single integer"}
}

func (h *handler) importRowErrorMessage(row domain.ImportError) string {
	var validation *domain.ValidationError
	switch {
	case errors.Is(row.Err, domain.ErrBudgetExceeded):
		return domain.ErrBudgetExceeded.Error()
	case errors.As(row.Err, &validation):
		return validation.Error()
	default:
		h.log.Error("bulk import row failed", "index", row.Index, "error", row.Err)
		return "internal server error"
	}
}
