package service

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/kodeandr/go_development/ledger/domain"
)

func TestAddTransactionBudgetRule(t *testing.T) {
	t.Parallel()
	readError := errors.New("could not read expenses")
	commitError := errors.New("commit failed")
	hugeTotal := new(big.Int).Lsh(big.NewInt(1), 64)
	for _, tc := range []struct {
		name       string
		hasBudget  bool
		spent      *big.Int
		readErr    error
		commitErr  error
		wantErr    error
		wantInsert bool
	}{
		{name: "category without budget", wantInsert: true},
		{name: "exact limit", hasBudget: true, spent: big.NewInt(650), wantInsert: true},
		{name: "one cent over", hasBudget: true, spent: big.NewInt(651), wantErr: domain.ErrBudgetExceeded},
		{name: "large historical total", hasBudget: true, spent: hugeTotal, wantErr: domain.ErrBudgetExceeded},
		{name: "could not read total", hasBudget: true, readErr: readError, wantErr: readError},
		{name: "commit failed", commitErr: commitError, wantErr: commitError, wantInsert: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ledger := &purchaseFixture{hasBudget: tc.hasBudget, spent: tc.spent, readErr: tc.readErr, commitErr: tc.commitErr}
			app := New(ledger, ledger, ledger, ledger, nil)
			expense := domain.Transaction{Category: "  Книги  ", Date: "2026-02-01", Amount: 350}
			if err := app.AddTransaction(context.Background(), &expense); !errors.Is(err, tc.wantErr) {
				t.Fatalf("AddTransaction() = %v, want %v", err, tc.wantErr)
			}
			if ledger.inserted != tc.wantInsert || ledger.category != "Книги" || ledger.summed != tc.hasBudget {
				t.Fatalf("inserted=%v, category=%q, summed=%v", ledger.inserted, ledger.category, ledger.summed)
			}
			if tc.wantErr == nil {
				if !ledger.invalidated || expense.ID != 42 {
					t.Fatalf("successful purchase: id=%d, cache invalidated=%v", expense.ID, ledger.invalidated)
				}
			} else if ledger.invalidated || expense.ID != 0 {
				t.Fatalf("rejected purchase: id=%d, cache invalidated=%v", expense.ID, ledger.invalidated)
			}
		})
	}
}

type purchaseFixture struct {
	domain.BudgetRepository
	domain.ExpenseRepository
	ReportCache
	category    string
	hasBudget   bool
	spent       *big.Int
	readErr     error
	commitErr   error
	summed      bool
	inserted    bool
	invalidated bool
}

func (f *purchaseFixture) WithinCategory(_ context.Context, category string, work func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
	f.category = category
	if err := work(f, f); err != nil {
		return err
	}
	return f.commitErr
}

func (f *purchaseFixture) FindByCategory(_ context.Context, category string) (domain.Budget, bool, error) {
	return domain.Budget{Category: category, Limit: 1000}, f.hasBudget, nil
}

func (f *purchaseFixture) SumByCategory(context.Context, string) (*big.Int, error) {
	f.summed = true
	return f.spent, f.readErr
}

func (f *purchaseFixture) Insert(context.Context, domain.Transaction) (int64, error) {
	f.inserted = true
	return 42, nil
}

func (f *purchaseFixture) InvalidateReports(context.Context) error {
	f.invalidated = true
	return nil
}
