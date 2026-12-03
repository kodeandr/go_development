package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

func TestReportCalculatesCategoriesConcurrently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan string, 2)
	release := make(chan struct{})
	heartbeat := make(reportLog, 1)
	expenses := reportExpenses{sum: func(ctx context.Context, category, from, to string) (domain.Money, error) {
		if from != "2026-02-01" || to != "2026-02-28" {
			t.Errorf("unexpected period %s to %s", from, to)
		}
		started <- category
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-release:
			return map[string]domain.Money{"Книги": 35_000, "Транспорт": 8_950}[category], nil
		}
	}}
	cache := &reportCacheStub{}
	app := New(nil, expenses, nil, cache, slog.New(slog.NewTextHandler(heartbeat, nil)))

	result := startReport(ctx, app)
	waitForCategories(t, ctx, started)
	select {
	case <-heartbeat:
	case <-ctx.Done():
		t.Fatal("heartbeat did not log while the two categories were blocked")
	}
	close(release)

	got := awaitReport(t, ctx, result)
	want := domain.ReportSummary{
		From: "2026-02-01", To: "2026-02-28", Total: 43_950,
		ByCategory: []domain.CategoryTotal{{Category: "Книги", Amount: 35_000}, {Category: "Транспорт", Amount: 8_950}},
	}
	if got.err != nil || !reflect.DeepEqual(got.summary, want) || cache.writes != 1 {
		t.Fatalf("report = %+v, err = %v, cache writes = %d", got.summary, got.err, cache.writes)
	}
}

func TestReportStopsWorkersOnCancellation(t *testing.T) {
	queryErr := errors.New("query failed")
	for _, tc := range []struct {
		name       string
		failWorker bool
		want       error
	}{
		{name: "caller canceled", want: context.Canceled},
		{name: "one category failed", failWorker: true, want: queryErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guard, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			ctx, cancel := context.WithCancel(guard)
			defer cancel()
			started := make(chan string, 2)
			stopped := make(chan string, 2)
			fail := make(chan struct{})
			expenses := reportExpenses{sum: func(ctx context.Context, category, _, _ string) (domain.Money, error) {
				defer func() { stopped <- category }()
				started <- category
				if tc.failWorker && category == "Книги" {
					select {
					case <-fail:
						return 0, queryErr
					case <-ctx.Done():
						return 0, ctx.Err()
					}
				}
				<-ctx.Done()
				return 0, ctx.Err()
			}}
			cache := &reportCacheStub{}
			app := New(nil, expenses, nil, cache, slog.New(slog.NewTextHandler(io.Discard, nil)))

			result := startReport(ctx, app)
			waitForCategories(t, guard, started)
			if tc.failWorker {
				close(fail)
			} else {
				cancel()
			}

			got := awaitReport(t, guard, result)
			if !errors.Is(got.err, tc.want) || cache.writes != 0 || len(stopped) != 2 {
				t.Fatalf("err = %v, want %v, workers stopped = %d, cache writes = %d", got.err, tc.want, len(stopped), cache.writes)
			}
		})
	}
}

func TestReportHeartbeatExitsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	heartbeat := make(reportLog, 1)
	app := &Service{log: slog.New(slog.NewTextHandler(heartbeat, nil))}
	done := make(chan struct{})
	go app.reportHeartbeat(ctx, done)

	guard, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	select {
	case <-heartbeat:
	case <-guard.Done():
		t.Fatal("heartbeat did not tick")
	}
	cancel()
	select {
	case <-done:
	case <-guard.Done():
		t.Fatal("heartbeat did not exit")
	}
}

type reportExpenses struct {
	domain.ExpenseRepository
	sum func(context.Context, string, string, string) (domain.Money, error)
}

func (reportExpenses) ListCategoriesInPeriod(context.Context, string, string) ([]string, error) {
	return []string{"Книги", "Транспорт"}, nil
}

func (r reportExpenses) SumCategoryInPeriod(ctx context.Context, category, from, to string) (domain.Money, error) {
	return r.sum(ctx, category, from, to)
}

type reportCacheStub struct {
	ReportCache
	writes int
}

func (*reportCacheStub) ReportKey(context.Context, string, string) (string, error) {
	return "summary", nil
}

func (*reportCacheStub) Get(context.Context, string, *domain.ReportSummary) (bool, error) {
	return false, nil
}

func (c *reportCacheStub) Set(context.Context, string, domain.ReportSummary) error {
	c.writes++
	return nil
}

type reportLog chan struct{}

func (l reportLog) Write(line []byte) (int, error) {
	if strings.Contains(string(line), "calculating report") {
		select {
		case l <- struct{}{}:
		default:
		}
	}
	return len(line), nil
}

type reportResult struct {
	summary domain.ReportSummary
	err     error
}

func startReport(ctx context.Context, app *Service) <-chan reportResult {
	result := make(chan reportResult, 1)
	go func() {
		summary, err := app.GetReportSummary(ctx, "2026-02-01", "2026-02-28")
		result <- reportResult{summary, err}
	}()
	return result
}

func awaitReport(t *testing.T, ctx context.Context, result <-chan reportResult) reportResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-ctx.Done():
		t.Fatalf("report did not finish: %v", ctx.Err())
		return reportResult{}
	}
}

func waitForCategories(t *testing.T, ctx context.Context, started <-chan string) {
	t.Helper()
	seen := make(map[string]bool)
	for range 2 {
		select {
		case category := <-started:
			seen[category] = true
		case <-ctx.Done():
			t.Fatalf("expected two concurrent calculations, started: %v", seen)
		}
	}
	if !seen["Книги"] || !seen["Транспорт"] {
		t.Fatalf("unexpected categories: %v", seen)
	}
}
