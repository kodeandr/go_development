package domain

import (
	"context"
	"math/big"
)

type BudgetRepository interface {
	Upsert(ctx context.Context, budget Budget) error
	FindByCategory(ctx context.Context, category string) (Budget, bool, error)
	ListBudgets(ctx context.Context) ([]Budget, error)
}

type ExpenseRepository interface {
	Insert(ctx context.Context, expense Transaction) (int64, error)
	ListExpenses(ctx context.Context) ([]Transaction, error)
	// SumByCategory returns the total in cents across all dates.
	SumByCategory(ctx context.Context, category string) (*big.Int, error)
	ListCategoriesInPeriod(ctx context.Context, from, to string) ([]string, error)
	SumCategoryInPeriod(ctx context.Context, category, from, to string) (Money, error)
}

// CategoryTransactions serializes writes to a category. The repositories passed
// to work are valid until it returns. A work error rolls back all its writes.
type CategoryTransactions interface {
	WithinCategory(ctx context.Context, category string, work func(BudgetRepository, ExpenseRepository) error) error
}
