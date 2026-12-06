//go:build integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger"
	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/testsupport"
)

func TestIntegrationGatewayAPI(t *testing.T) {
	testsupport.New(t, filepath.Join("..", "..", "..", "ledger")).Configure(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service, closeFn, err := ledger.Open(ctx, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeFn() })
	handler := New(service, service.Ping, logger, 2*time.Second)
	request := func(t *testing.T, method, path, body string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatalf("%s %s: %d %s, Content-Type=%q; want %d JSON", method, path, w.Code, w.Body, w.Header().Get("Content-Type"), status)
		}
		if !json.Valid(w.Body.Bytes()) {
			t.Fatalf("invalid JSON response: %s", w.Body)
		}
		return w.Body.Bytes()
	}
	t.Run("empty_lists", func(t *testing.T) {
		for _, path := range []string{"/api/budgets", "/api/transactions"} {
			if body := request(t, "GET", path, "", 200); strings.TrimSpace(string(body)) != "[]" {
				t.Fatalf("empty list: %s", body)
			}
		}
	})
	t.Run("budget_upsert_and_get", func(t *testing.T) {
		for _, limit := range []int{50, 100} {
			body := request(t, "POST", "/api/budgets", fmt.Sprintf(`{"category":"  food  ","limit":%d}`, limit), 201)
			var budget BudgetResponse
			if err := json.Unmarshal(body, &budget); err != nil || budget.Category != "food" || budget.Limit != domain.Money(limit*100) {
				t.Fatalf("created budget: %s, %v", body, err)
			}
			if bytes.Contains(body, []byte("limit_amount")) {
				t.Fatal("SQL column name leaked into the public API")
			}
		}
		var budgets []BudgetResponse
		if err := json.Unmarshal(request(t, "GET", "/api/budgets", "", 200), &budgets); err != nil || len(budgets) != 1 || budgets[0].Limit != 10_000 {
			t.Fatalf("budget list: %+v, %v", budgets, err)
		}
	})
	t.Run("bad_budgets", func(t *testing.T) {
		for _, body := range []string{`{`, `{"category":"food","limit":0}`, `{"category":"food","limit":-1}`, `{"category":"food","limit_amount":100}`} {
			request(t, "POST", "/api/budgets", body, 400)
		}
	})
	t.Run("transactions_at_limit", func(t *testing.T) {
		var lastID int64
		for _, amount := range []string{"60.10", "39.90"} {
			body := request(t, "POST", "/api/transactions", fmt.Sprintf(`{"amount":%s,"category":"food","description":"lunch","date":"2026-01-01"}`, amount), 201)
			var tx TransactionResponse
			if err := json.Unmarshal(body, &tx); err != nil || tx.ID <= lastID {
				t.Fatalf("created transaction: %s, %v", body, err)
			}
			lastID = tx.ID
		}
		var list []TransactionResponse
		if err := json.Unmarshal(request(t, "GET", "/api/transactions", "", 200), &list); err != nil || len(list) != 2 || list[0].ID != lastID {
			t.Fatalf("transactions: %+v, %v", list, err)
		}
	})
	t.Run("exceeded", func(t *testing.T) {
		body := request(t, "POST", "/api/transactions", `{"amount":0.01,"category":"food","date":"2026-01-01"}`, 409)
		if strings.TrimSpace(string(body)) != `{"error":"budget exceeded"}` {
			t.Fatalf("unexpected conflict: %s", body)
		}
	})
	t.Run("bad_transactions", func(t *testing.T) {
		for _, body := range []string{
			`{`, `{"amount":0,"category":"food","date":"2026-01-01"}`,
			`{"amount":-1,"category":"food","date":"2026-01-01"}`,
			`{"amount":1,"category":"","date":"2026-01-01"}`,
			`{"amount":1,"category":"food","date":"2026-02-30"}`,
			`{"id":99,"amount":1,"category":"food","date":"2026-01-01"}`,
		} {
			request(t, "POST", "/api/transactions", body, 400)
		}
		transactions, err := service.ListTransactions(ctx)
		if err != nil || len(transactions) != 2 {
			t.Fatalf("rejected transactions were inserted: %+v, %v", transactions, err)
		}
	})
	t.Run("report_cache", func(t *testing.T) {
		path := "/api/reports/summary?from=2026-01-01&to=2026-01-31"
		first := request(t, "GET", path, "", 200)
		second := request(t, "GET", path, "", 200)
		var report ReportSummaryResponse
		if err := json.Unmarshal(first, &report); err != nil || report.Total != 10_000 || len(report.ByCategory) != 1 || !bytes.Equal(first, second) {
			t.Fatalf("report: %s, %v", first, err)
		}
		for _, field := range []string{"cache=miss", "cache=hit", "method=GET", "path=/api/reports/summary", "duration="} {
			if !strings.Contains(logs.String(), field) {
				t.Fatalf("missing %s in log", field)
			}
		}
	})
	t.Run("bulk", func(t *testing.T) {
		const bulk = "/api/transactions/bulk"
		empty := request(t, "POST", bulk, "[]", 200)
		if strings.TrimSpace(string(empty)) != `{"accepted":0,"rejected":0,"errors":[]}` {
			t.Fatalf("empty import: %s", empty)
		}

		request(t, "POST", "/api/budgets", `{"category":"Книги","limit":1000}`, 201)
		request(t, "POST", "/api/transactions", `{"amount":650,"category":"Книги","date":"2026-01-31"}`, 201)
		const reportPath = "/api/reports/summary?from=2026-01-31&to=2026-02-28"
		request(t, "GET", reportPath, "", 200)

		body := request(t, "POST", bulk+"?workers=4", `[
			{"amount":350,"category":"Книги","date":"2026-02-01"},
			{"amount":350,"category":"Книги","date":"2026-02-02"},
			{"amount":89.50,"category":"Транспорт","date":"2026-02-02"},
			{"amount":-10,"category":"Кофе","date":"2026-02-02"}
		]`, 200)
		var summary importSummaryResponse
		if err := json.Unmarshal(body, &summary); err != nil || summary.Accepted != 2 || summary.Rejected != 2 ||
			len(summary.Errors) != 2 || summary.Errors[0].Index < 0 || summary.Errors[0].Index > 1 ||
			summary.Errors[0].Error != "budget exceeded" || summary.Errors[1].Index != 3 ||
			!strings.HasPrefix(summary.Errors[1].Error, "amount must be") {
			t.Fatalf("mixed import: %s, %v", body, err)
		}

		reportBody := request(t, "GET", reportPath, "", 200)
		var report ReportSummaryResponse
		if err := json.Unmarshal(reportBody, &report); err != nil || report.Total != 108_950 || len(report.ByCategory) != 2 {
			t.Fatalf("report after bulk import: %s, %v", reportBody, err)
		}
		totals := map[string]domain.Money{}
		for _, row := range report.ByCategory {
			totals[row.Category] = row.Amount
		}
		if totals["Книги"] != 100_000 || totals["Транспорт"] != 8_950 {
			t.Fatalf("unexpected category totals: %v", totals)
		}
	})
	t.Run("health", func(t *testing.T) { request(t, http.MethodGet, "/healthz", "", 200) })
}
