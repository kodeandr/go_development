package pg

import (
	"context"
	"database/sql"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) Budgets(ctx context.Context, owner, month string) ([]domain.Budget, error) {
	var date any
	if month != "" {
		date = month + "-01"
	}
	return readBudgets(ctx, s.db, owner, date, date)
}

func readBudgets(ctx context.Context, db reader, owner string, from, to any) ([]domain.Budget, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT category_key, category, month, limit_cents
		FROM ledger.budgets WHERE owner_id=$1
		AND ($2::date IS NULL OR month >= $2::date) AND ($3::date IS NULL OR month <= $3::date)
		ORDER BY month, category_key`, owner, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Budget{}
	for rows.Next() {
		var budget domain.Budget
		var month time.Time
		if err := rows.Scan(&budget.CategoryKey, &budget.Category, &month, &budget.Limit); err != nil {
			return nil, err
		}
		budget.Month = month.Format("2006-01")
		result = append(result, budget)
	}
	return result, rows.Err()
}

func (s *Store) Expenses(ctx context.Context, owner string, period domain.Period) ([]domain.Transaction, error) {
	var from, to any
	if period.Specified {
		from, to = period.From.Format(time.DateOnly), period.To.Format(time.DateOnly)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, category_key, category, cents, description, spent_on
		FROM ledger.expenses WHERE owner_id=$1
		AND ($2::date IS NULL OR spent_on >= $2::date) AND ($3::date IS NULL OR spent_on <= $3::date)
		ORDER BY spent_on DESC, id DESC`, owner, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.Transaction{}
	for rows.Next() {
		expense, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, expense)
	}
	return result, rows.Err()
}

func (s *Store) Version(ctx context.Context, owner string) (int64, error) {
	return version(ctx, s.db, owner)
}

func version(ctx context.Context, db reader, owner string) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, "SELECT COALESCE((SELECT version FROM ledger.owners WHERE id=$1),0)",
		owner).Scan(&n)
	return n, err
}

func (s *Store) ReportSnapshot(ctx context.Context, owner string, period domain.Period) (int64, []domain.Budget, []domain.MonthlySpending, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return 0, nil, nil, err
	}
	defer tx.Rollback()
	n, err := version(ctx, tx, owner)
	if err != nil {
		return 0, nil, nil, err
	}
	budgets, err := readBudgets(ctx, tx, owner, period.From.Format("2006-01")+"-01", period.To.Format("2006-01")+"-01")
	if err != nil {
		return 0, nil, nil, err
	}
	spending, err := readSpending(ctx, tx, owner, period)
	if err != nil {
		return 0, nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, nil, err
	}
	return n, budgets, spending, nil
}

func readSpending(ctx context.Context, tx *sql.Tx, owner string, period domain.Period) ([]domain.MonthlySpending, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT category_key, MIN(category), date_trunc('month', spent_on::timestamp)::date AS month, SUM(cents)::bigint
		FROM ledger.expenses WHERE owner_id=$1 AND spent_on BETWEEN $2::date AND $3::date
		GROUP BY category_key, month ORDER BY month, category_key`, owner,
		period.From.Format(time.DateOnly), period.To.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.MonthlySpending
	for rows.Next() {
		var spent domain.MonthlySpending
		var month time.Time
		if err := rows.Scan(&spent.CategoryKey, &spent.Category, &month, &spent.Amount); err != nil {
			return nil, err
		}
		spent.Month = month.Format("2006-01")
		result = append(result, spent)
	}
	return result, rows.Err()
}
