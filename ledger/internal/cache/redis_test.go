package cache

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type reportStore struct {
	service.Store
	version     int64
	snapshots   int
	budgetReads int
}

func (s *reportStore) Version(context.Context, string) (int64, error) { return s.version, nil }
func (s *reportStore) ReportSnapshot(context.Context, string, domain.Period) (int64, []domain.Budget, []domain.MonthlySpending, error) {
	s.snapshots++
	return s.version, nil, []domain.MonthlySpending{
		{Month: "2026-12", Category: "Дом", CategoryKey: "дом", Amount: domain.Money(s.version * 100)},
	}, nil
}

func checkReport(t *testing.T, app *service.Service, total string) {
	t.Helper()
	p, err := domain.ParsePeriod("2026-12-01", "2026-12-31", false)
	if err != nil {
		t.Fatal(err)
	}
	report, err := app.Report(t.Context(), "owner", p)
	if err != nil || report.Total != total {
		t.Fatalf("report=%+v error=%v, want total %s", report, err, total)
	}
}

func newApp(t *testing.T, addr string) (*Redis, *reportStore, *service.Service) {
	t.Helper()
	r := NewRedis(addr, "", 0, prometheus.NewRegistry())
	t.Cleanup(func() { r.Close() })
	s := &reportStore{version: 1}
	return r, s, service.New(s, r, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func checkCount(t *testing.T, r *Redis, op, result string, want float64) {
	t.Helper()
	if got := testutil.ToFloat64(r.operations.WithLabelValues(op, result)); got != want {
		t.Fatalf("%s/%s count=%g, want %g", op, result, got, want)
	}
}

func TestReportCacheLifecycle(t *testing.T) {
	server := miniredis.RunT(t)
	r, s, app := newApp(t, server.Addr())
	checkReport(t, app, "1.00")
	key := "cashcraft:report:v1:owner:2026-12-01:2026-12-31:1"
	if got := server.TTL(key); got != reportTTL {
		t.Fatalf("TTL = %s", got)
	}
	checkReport(t, app, "1.00")
	if s.snapshots != 1 {
		t.Fatal("hit read another snapshot")
	}
	s.version++
	checkReport(t, app, "2.00")
	server.FastForward(reportTTL)
	checkReport(t, app, "2.00")
	checkCount(t, r, "get", "miss", 3)
	checkCount(t, r, "get", "hit", 1)
	checkCount(t, r, "set", "ok", 3)
}

func TestCacheFailureDoesNotCauseSecondAttempt(t *testing.T) {
	server := miniredis.RunT(t)
	r, _, app := newApp(t, server.Addr())
	server.Close()
	checkReport(t, app, "1.00")
	checkReport(t, app, "1.00")
	checkCount(t, r, "get", "error", 1)
	checkCount(t, r, "get", "bypass", 1)
	checkCount(t, r, "get", "miss", 0)
	checkCount(t, r, "set", "bypass", 0)
	checkCount(t, r, "set", "error", 0)
}

func TestWriteFailureAndCallerCancellation(t *testing.T) {
	server := miniredis.RunT(t)
	r, _, app := newApp(t, server.Addr())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := r.Get(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := r.Get(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}
	server.Close()
	if err := r.Set(t.Context(), "x", domain.ReportSummary{}); err == nil {
		t.Fatal("SET succeeded without Redis")
	}
	checkReport(t, app, "1.00")
	checkCount(t, r, "set", "error", 1)
	checkCount(t, r, "get", "bypass", 1)
}

func TestInvalidEntryDoesNotDisableOtherReports(t *testing.T) {
	server := miniredis.RunT(t)
	r, _, app := newApp(t, server.Addr())
	key := "cashcraft:report:v1:owner:2026-12-01:2026-12-31:1"
	for _, invalid := range []string{"broken", "null"} {
		if err := server.Set(key, invalid); err != nil {
			t.Fatal(err)
		}
		checkReport(t, app, "1.00")
		checkReport(t, app, "1.00")
	}
	checkCount(t, r, "get", "error", 2)
	checkCount(t, r, "get", "hit", 2)
	checkCount(t, r, "set", "ok", 2)
}

func TestSetSkippedWhileOpen(t *testing.T) {
	server := miniredis.RunT(t)
	r, _, _ := newApp(t, server.Addr())
	server.Close()
	if _, _, err := r.Get(t.Context(), "x"); err == nil {
		t.Fatal("unexpected success")
	}
	if err := r.Set(t.Context(), "y", domain.ReportSummary{}); !errors.Is(err, service.ErrCacheBypass) {
		t.Fatal(err)
	}
	checkCount(t, r, "set", "bypass", 1)
}
