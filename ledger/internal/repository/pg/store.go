package pg

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/service"
)

type Store struct{ db *sql.DB }

func New(db *sql.DB) *Store { return &Store{db: db} }

type ownerTx struct {
	tx    *sql.Tx
	owner string
}

func (s *Store) WithOwner(ctx context.Context, owner string, apply func(service.OwnerTx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO ledger.owners (id) VALUES ($1) ON CONFLICT DO NOTHING", owner); err != nil {
		return err
	}
	// Run the reads as separate statements after acquiring the owner's lock.
	var version int64
	if err := tx.QueryRowContext(ctx, "SELECT version FROM ledger.owners WHERE id = $1 FOR UPDATE", owner).Scan(&version); err != nil {
		return err
	}
	if err := apply(ownerTx{tx: tx, owner: owner}); err != nil {
		return err
	}
	return tx.Commit()
}

type scanner interface{ Scan(...any) error }

func scanExpense(row scanner) (domain.Transaction, error) {
	var expense domain.Transaction
	var date time.Time
	err := row.Scan(&expense.ID, &expense.CategoryKey, &expense.Category, &expense.Amount, &expense.Description, &date)
	expense.Date = date.Format(time.DateOnly)
	return expense, err
}

func (o ownerTx) FindExpense(ctx context.Context, key string) (domain.Transaction, bool, error) {
	row := o.tx.QueryRowContext(ctx, `
		SELECT id, category_key, category, cents, description, spent_on
		FROM ledger.expenses WHERE owner_id=$1 AND operation_key=$2`, o.owner, key)
	expense, err := scanExpense(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transaction{}, false, nil
	}
	return expense, err == nil, err
}

func (o ownerTx) FindBudget(ctx context.Context, category, month string) (domain.Budget, bool, error) {
	budget := domain.Budget{CategoryKey: category, Month: month}
	err := o.tx.QueryRowContext(ctx, `
		SELECT category, limit_cents FROM ledger.budgets
		WHERE owner_id=$1 AND category_key=$2 AND month=$3::date`,
		o.owner, category, month+"-01").Scan(&budget.Category, &budget.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Budget{}, false, nil
	}
	return budget, err == nil, err
}

func (o ownerTx) Spent(ctx context.Context, category, month string) (domain.Money, error) {
	var result domain.Money
	err := o.tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(cents), 0)::bigint FROM ledger.expenses
		WHERE owner_id=$1 AND category_key=$2 AND spent_on >= $3::date
		AND spent_on < $3::date + interval '1 month'`, o.owner, category, month+"-01").Scan(&result)
	return result, err
}

func (o ownerTx) PutBudget(ctx context.Context, budget domain.Budget) error {
	_, err := o.tx.ExecContext(ctx, `
		INSERT INTO ledger.budgets (owner_id, category_key, category, month, limit_cents)
		VALUES ($1,$2,$3,$4::date,$5)
		ON CONFLICT (owner_id,category_key,month)
		DO UPDATE SET category=excluded.category, limit_cents=excluded.limit_cents`,
		o.owner, budget.CategoryKey, budget.Category, budget.Month+"-01", budget.Limit)
	return err
}

func (o ownerTx) InsertExpense(ctx context.Context, expense domain.Transaction, key string) (int64, error) {
	var id int64
	err := o.tx.QueryRowContext(ctx, `
		INSERT INTO ledger.expenses (owner_id,category_key,category,cents,description,spent_on,operation_key)
		VALUES ($1,$2,$3,$4,$5,$6::date,NULLIF($7,'')) RETURNING id`,
		o.owner, expense.CategoryKey, expense.Category, expense.Amount, expense.Description, expense.Date, key).Scan(&id)
	return id, err
}

func (o ownerTx) AdvanceVersion(ctx context.Context) error {
	_, err := o.tx.ExecContext(ctx, "UPDATE ledger.owners SET version=version+1 WHERE id=$1", o.owner)
	return err
}

func (o ownerTx) BindImport(ctx context.Context, key string, digest []byte) error {
	var stored []byte
	err := o.tx.QueryRowContext(ctx, "SELECT digest FROM ledger.imports WHERE owner_id=$1 AND import_key=$2",
		o.owner, key).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = o.tx.ExecContext(ctx, "INSERT INTO ledger.imports (owner_id,import_key,digest) VALUES ($1,$2,$3)", o.owner, key, digest)
		return err
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(digest, stored) {
		return domain.ErrKeyConflict
	}
	return nil
}
