package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

func TestBulkImportRejectsMalformedRequestsBeforeCallingLedger(t *testing.T) {
	for _, tc := range []struct {
		query string
		body  string
	}{
		{body: "null"}, {body: "{}"}, {body: "[null]"},
		{body: `[{"amount":1.005}]`}, {body: `[{"unknown":true}]`},
		{body: `[{"category":"Книги","amount":1,"date":"2026-02-01"},`}, {body: "[] []"},
		{body: "[{}" + strings.Repeat(" ", 1<<20) + "]"},
		{query: "?workers=0", body: "[]"}, {query: "?workers=9", body: "[]"},
		{query: "?workers=abc", body: "[]"}, {query: "?workers=1&workers=2", body: "[]"},
	} {
		w := serveBulkTest(nil, tc.query, tc.body, time.Second)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("query %q, body length %d: got %d %s", tc.query, len(tc.body), w.Code, w.Body)
		}
	}
}

func TestBulkImportResponseContainsOnlyPublicRowErrors(t *testing.T) {
	fake := func(_ context.Context, items []domain.Transaction, workers int) (domain.ImportSummary, error) {
		if len(items) != 2 || items[0].Amount != 1010 || workers != domain.DefaultImportWorkers {
			t.Fatalf("unexpected import: %+v, workers=%d", items, workers)
		}
		return domain.ImportSummary{Rejected: 2, Errors: []domain.ImportError{
			{Index: 0, Err: domain.ErrBudgetExceeded},
			{Index: 1, Err: errors.New("private database details")},
		}}, nil
	}
	w := serveBulkTest(fake, "", `[{"amount":10.10,"category":"Книги","date":"2026-02-01"},{}]`, time.Second)
	const want = `{"accepted":0,"rejected":2,"errors":[{"index":0,"error":"budget exceeded"},{"index":1,"error":"internal server error"}]}`
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body)
	}
}

func TestBulkImportTimeoutUsesGatewayError(t *testing.T) {
	fake := func(ctx context.Context, _ []domain.Transaction, workers int) (domain.ImportSummary, error) {
		if workers != 1 {
			t.Fatalf("worker count = %d, want 1", workers)
		}
		<-ctx.Done()
		return domain.ImportSummary{Accepted: 1}, ctx.Err()
	}
	w := serveBulkTest(fake, "?workers=1", "[{},{}]", 30*time.Millisecond)
	assertTimeout(t, w)
}

type bulkLedgerStub struct {
	Ledger
	importFunc func(context.Context, []domain.Transaction, int) (domain.ImportSummary, error)
}

func (s bulkLedgerStub) ImportTransactions(ctx context.Context, items []domain.Transaction, workers int) (domain.ImportSummary, error) {
	return s.importFunc(ctx, items, workers)
}

func serveBulkTest(importFunc func(context.Context, []domain.Transaction, int) (domain.ImportSummary, error), query, body string, timeout time.Duration) *httptest.ResponseRecorder {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(bulkLedgerStub{importFunc: importFunc}, nil, logger, timeout)
	r := httptest.NewRequest(http.MethodPost, "/api/transactions/bulk"+query, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
