package pg

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/kodeandr/go_development/ledger/domain"
)

type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type queries struct {
	db queryer
}

type Store struct {
	queries
	db *sql.DB
}

var (
	_ domain.BudgetRepository     = queries{}
	_ domain.ExpenseRepository    = queries{}
	_ domain.CategoryTransactions = (*Store)(nil)
)

func New(db *sql.DB) *Store {
	return &Store{queries: queries{db: db}, db: db}
}

func (s *Store) CheckSchema(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.category, b.limit_amount, e.id, e.amount, e.description, e.date
		FROM budgets b CROSS JOIN expenses e LIMIT 0`)
	if err != nil {
		return fmt.Errorf("database schema is not ready; run goose up before starting Ledger: %w", err)
	}
	return rows.Close()
}

func (s *Store) WithinCategory(ctx context.Context, category string, work func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
	// The first read after taking the lock must see the previous writer's commit.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin category transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "cashcraft:category:"+category); err != nil {
		return fmt.Errorf("lock category: %w", err)
	}
	repositories := queries{db: tx}
	if err := work(repositories, repositories); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit category transaction: %w", err)
	}
	return nil
}
