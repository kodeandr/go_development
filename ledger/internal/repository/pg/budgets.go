package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/kodeandr/go_development/ledger/domain"
)

func (q queries) Upsert(ctx context.Context, budget domain.Budget) error {
	_, err := q.db.ExecContext(ctx, `
		INSERT INTO budgets (category, limit_amount) VALUES ($1, $2)
		ON CONFLICT (category) DO UPDATE SET limit_amount = EXCLUDED.limit_amount`,
		budget.Category, budget.Limit.String())
	if err != nil {
		return fmt.Errorf("save budget: %w", err)
	}
	return nil
}

func (q queries) FindByCategory(ctx context.Context, category string) (domain.Budget, bool, error) {
	budget := domain.Budget{Category: category}
	err := q.db.QueryRowContext(ctx, `SELECT limit_amount FROM budgets WHERE category = $1`, category).
		Scan((*moneyValue)(&budget.Limit))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Budget{}, false, nil
	}
	if err != nil {
		return domain.Budget{}, false, fmt.Errorf("read category budget: %w", err)
	}
	return budget, true, nil
}

func (q queries) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT category, limit_amount FROM budgets ORDER BY category`)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()

	budgets := make([]domain.Budget, 0)
	for rows.Next() {
		var budget domain.Budget
		if err := rows.Scan(&budget.Category, (*moneyValue)(&budget.Limit)); err != nil {
			return nil, fmt.Errorf("read budget: %w", err)
		}
		budgets = append(budgets, budget)
	}
	return budgets, rows.Err()
}
