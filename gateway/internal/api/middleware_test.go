package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

func TestAPITimeoutReachesReportAndBudgets(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/api/reports/summary?from=2026-02-01&to=2026-02-28", "/api/budgets"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			service := &blockingLedger{t: t}
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			handler := New(service, nil, logger, 30*time.Millisecond)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			assertTimeout(t, w)
			if !service.finished {
				t.Fatal("service did not observe the request deadline")
			}
		})
	}
}

func TestCanceledRequestDiscardsLateResponse(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := WithRequestTimeout(time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		if r.Context().Err() != context.Canceled {
			t.Errorf("request context error = %v", r.Context().Err())
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/budgets", nil))
	assertTimeout(t, w)
}

type blockingLedger struct {
	Ledger
	t        *testing.T
	finished bool
}

func (s *blockingLedger) wait(ctx context.Context) error {
	s.t.Helper()
	select {
	case <-ctx.Done():
		s.finished = true
		return ctx.Err()
	case <-time.After(2 * time.Second):
		s.t.Error("HTTP deadline was not propagated")
		return nil
	}
}

func (s *blockingLedger) GetReportSummary(ctx context.Context, _, _ string) (domain.ReportSummary, error) {
	return domain.ReportSummary{}, s.wait(ctx)
}

func (s *blockingLedger) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	return nil, s.wait(ctx)
}

func assertTimeout(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusGatewayTimeout || w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		strings.TrimSpace(w.Body.String()) != `{"error":"request canceled or timed out"}` {
		t.Fatalf("got %d %s (%s)", w.Code, w.Body, w.Header().Get("Content-Type"))
	}
}
