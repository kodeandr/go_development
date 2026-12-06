package pg

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

func (q queries) Insert(ctx context.Context, expense domain.Transaction) (int64, error) {
	var id int64
	err := q.db.QueryRowContext(ctx, `
		INSERT INTO expenses (amount, category, description, date)
		VALUES ($1, $2, $3, $4) RETURNING id`,
		expense.Amount.String(), expense.Category, expense.Description, expense.Date).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert transaction: %w", err)
	}
	return id, nil
}

func (q queries) ListExpenses(ctx context.Context) ([]domain.Transaction, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT id, amount, category, COALESCE(description, ''), date
		FROM expenses ORDER BY date DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()

	expenses := make([]domain.Transaction, 0)
	for rows.Next() {
		var expense domain.Transaction
		var date time.Time
		if err := rows.Scan(&expense.ID, (*moneyValue)(&expense.Amount), &expense.Category, &expense.Description, &date); err != nil {
			return nil, fmt.Errorf("read transaction: %w", err)
		}
		expense.Date = date.Format(time.DateOnly)
		expenses = append(expenses, expense)
	}
	return expenses, rows.Err()
}

func (q queries) SumByCategory(ctx context.Context, category string) (*big.Int, error) {
	// NUMERIC sums can exceed int64, even when each individual expense fits.
	var cents string
	err := q.db.QueryRowContext(ctx, `
		SELECT trunc(COALESCE(SUM(amount), 0) * 100)::text FROM expenses WHERE category = $1`, category).Scan(&cents)
	if err != nil {
		return nil, fmt.Errorf("sum category expenses: %w", err)
	}
	total, ok := new(big.Int).SetString(cents, 10)
	if !ok {
		return nil, fmt.Errorf("invalid category sum %q", cents)
	}
	return total, nil
}

func (q queries) ListCategoriesInPeriod(ctx context.Context, from, to string) ([]string, error) {
	rows, err := q.db.QueryContext(ctx, `
		SELECT DISTINCT category FROM expenses
		WHERE date >= $1 AND date <= $2 ORDER BY category`, from, to)
	if err != nil {
		return nil, fmt.Errorf("list report categories: %w", err)
	}
	defer rows.Close()

	var categories []string
	for rows.Next() {
		var category string
		if err := rows.Scan(&category); err != nil {
			return nil, fmt.Errorf("read report category: %w", err)
		}
		categories = append(categories, category)
	}
	return categories, rows.Err()
}

func (q queries) SumCategoryInPeriod(ctx context.Context, category, from, to string) (domain.Money, error) {
	var total domain.Money
	err := q.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE category = $1 AND date >= $2 AND date <= $3`, category, from, to).
		Scan((*moneyValue)(&total))
	if err != nil {
		return 0, fmt.Errorf("sum report category %q: %w", category, err)
	}
	return total, nil
}
