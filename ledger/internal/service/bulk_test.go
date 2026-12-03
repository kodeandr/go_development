package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

func TestBulkImportRunsWorkersConcurrently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	started := make(chan string, 2)
	release := make(chan struct{})
	app := newBulkTestService(func(ctx context.Context, category string) error {
		started <- category
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, nil)
	items := bulkTestItems(" Книги ", "Транспорт")
	original := slices.Clone(items)
	result := startBulkImport(ctx, app, items, 2)
	categories := []string{receiveBulk(t, ctx, started), receiveBulk(t, ctx, started)}
	slices.Sort(categories)
	if !slices.Equal(categories, []string{"Книги", "Транспорт"}) {
		t.Fatalf("started categories = %v", categories)
	}
	close(release)

	got := receiveBulk(t, ctx, result)
	if got.err != nil || got.summary.Accepted != 2 || got.summary.Rejected != 0 || len(got.summary.Errors) != 0 {
		t.Fatalf("unexpected import result: %+v", got)
	}
	if !slices.Equal(items, original) {
		t.Fatalf("import modified its input: %v", items)
	}
}

func TestBulkImportReturnsPartialSummaryOnCancel(t *testing.T) {
	guard, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(guard)
	defer cancel()

	started := make(chan string, 3)
	app := newBulkTestService(func(ctx context.Context, category string) error {
		started <- category
		if category == "Ожидание" {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}, nil)
	result := startBulkImport(ctx, app, bulkTestItems("Книги", "Ожидание", "Транспорт"), 1)
	first := receiveBulk(t, guard, started)
	second := receiveBulk(t, guard, started)
	if first != "Книги" || second != "Ожидание" {
		t.Fatalf("unexpected job order: %q, %q", first, second)
	}
	cancel()

	got := receiveBulk(t, guard, result)
	if !errors.Is(got.err, context.Canceled) || got.summary.Accepted != 1 || got.summary.Rejected != 1 ||
		len(got.summary.Errors) != 1 || got.summary.Errors[0].Index != 1 ||
		!errors.Is(got.summary.Errors[0].Err, context.Canceled) {
		t.Fatalf("unexpected partial result: %+v", got)
	}
	if len(started) != 0 {
		t.Fatal("worker started the third row after cancellation")
	}
}

func TestBulkImportCountsCommitImmediatelyBeforeCancel(t *testing.T) {
	guard, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(guard)
	defer cancel()

	app := newBulkTestService(nil, cancel)
	result := startBulkImport(ctx, app, bulkTestItems("Книги", "Транспорт"), 1)
	got := receiveBulk(t, guard, result)
	if !errors.Is(got.err, context.Canceled) || got.summary.Accepted != 1 ||
		got.summary.Rejected != 0 || len(got.summary.Errors) != 0 {
		t.Fatalf("committed row was lost or a new row started: %+v", got)
	}
}

type bulkTestStore struct {
	domain.BudgetRepository
	domain.ExpenseRepository
	ReportCache
	beforeWrite func(context.Context, string) error
	afterCommit func()
}

func newBulkTestService(beforeWrite func(context.Context, string) error, afterCommit func()) *Service {
	store := &bulkTestStore{beforeWrite: beforeWrite, afterCommit: afterCommit}
	return New(store, store, store, store, nil)
}

func (s *bulkTestStore) WithinCategory(ctx context.Context, category string, work func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
	if s.beforeWrite != nil {
		if err := s.beforeWrite(ctx, category); err != nil {
			return err
		}
	}
	if err := work(s, s); err != nil {
		return err
	}
	if s.afterCommit != nil {
		s.afterCommit()
	}
	return nil
}

func (*bulkTestStore) FindByCategory(context.Context, string) (domain.Budget, bool, error) {
	return domain.Budget{}, false, nil
}

func (*bulkTestStore) Insert(context.Context, domain.Transaction) (int64, error) {
	return 42, nil
}

func (*bulkTestStore) InvalidateReports(context.Context) error {
	return nil
}

func bulkTestItems(categories ...string) []domain.Transaction {
	items := make([]domain.Transaction, 0, len(categories))
	for _, category := range categories {
		items = append(items, domain.Transaction{Category: category, Amount: 100, Date: "2026-02-01"})
	}
	return items
}

type bulkTestResult struct {
	summary domain.ImportSummary
	err     error
}

func startBulkImport(ctx context.Context, app *Service, items []domain.Transaction, workers int) <-chan bulkTestResult {
	done := make(chan bulkTestResult, 1)
	go func() {
		summary, err := app.ImportTransactions(ctx, items, workers)
		done <- bulkTestResult{summary, err}
	}()
	return done
}

func receiveBulk[T any](t *testing.T, ctx context.Context, results <-chan T) T {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-ctx.Done():
		t.Fatalf("bulk import did not advance: %v", ctx.Err())
		var zero T
		return zero
	}
}
