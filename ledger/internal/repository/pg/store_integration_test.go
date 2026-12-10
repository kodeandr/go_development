//go:build integration

package pg_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/repository/pg"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/kodeandr/go_development/shared/database"
)

func TestConcurrentWritesAcrossConnections(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := os.Getenv("TEST_LEDGER_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set TEST_LEDGER_DATABASE_URL for the integration test")
	}
	first, err := database.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := database.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, b := service.New(pg.New(first), nil, log), service.New(pg.New(second), nil, log)
	owner := rand.Text()
	budget, _ := domain.NewBudget("Транспорт", "2026-12", "3000.00")
	if _, err := a.SetBudget(ctx, owner, budget); err != nil {
		t.Fatal(err)
	}
	previous, _ := domain.NewTransaction("транспорт", "2240", "Абонемент", "2026-12-01")
	if _, _, err := a.AddExpense(ctx, owner, previous, "previous"); err != nil {
		t.Fatal(err)
	}
	item, _ := domain.NewTransaction(" ТРАНСПОРТ ", "500", "Билет", "2026-12-02")
	type result struct {
		key string
		row domain.Transaction
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for i, app := range []*service.Service{a, b} {
		key := []string{"attempt-a", "attempt-b"}[i]
		go func() {
			<-start
			row, _, err := app.AddExpense(ctx, owner, item, key)
			results <- result{key, row, err}
		}()
	}
	close(start)
	var accepted result
	var successes, conflicts int
	for range 2 {
		value := <-results
		var conflict *domain.BudgetExceeded
		switch {
		case value.err == nil:
			successes++
			accepted = value
		case errors.As(value.err, &conflict) && conflict.Remaining == 26000:
			conflicts++
		default:
			t.Fatalf("unexpected result: %v", value.err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
	}
	replayed, repeat, err := b.AddExpense(ctx, owner, item, accepted.key)
	if err != nil || !repeat || replayed.ID != accepted.row.ID {
		t.Fatalf("invalid replay: %+v %v %v", replayed, repeat, err)
	}

	// Either the write or the new budget wins the owner lock. Both cannot succeed.
	reduced, _ := domain.NewBudget("транспорт", "2026-12", "2800")
	last, _ := domain.NewTransaction("Транспорт", "100", "Поездка", "2026-12-03")
	errorsOut := make(chan error, 2)
	start = make(chan struct{})
	go func() { <-start; _, err := a.SetBudget(ctx, owner, reduced); errorsOut <- err }()
	go func() { <-start; _, _, err := b.AddExpense(ctx, owner, last, "last"); errorsOut <- err }()
	close(start)
	successes, conflicts = 0, 0
	for range 2 {
		err := <-errorsOut
		var budgetConflict *domain.BudgetExceeded
		var lowerConflict *domain.LimitBelowSpending
		switch {
		case err == nil:
			successes++
		case errors.As(err, &budgetConflict) || errors.As(err, &lowerConflict):
			conflicts++
		default:
			t.Fatalf("unexpected budget race error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("budget race: successes=%d conflicts=%d", successes, conflicts)
	}
}
