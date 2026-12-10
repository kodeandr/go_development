package pgusers

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kodeandr/go_development/auth/internal/accounts"
)

type Store struct{ db *sql.DB }

func New(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) Create(ctx context.Context, id, email string, hash, salt []byte) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO auth.users (id,email,password_hash,salt) VALUES ($1,$2,$3,$4)",
		id, email, hash, salt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "users_email_key" {
		return accounts.ErrRegistered
	}
	return err
}

func (s *Store) Find(ctx context.Context, email string) (accounts.Record, bool, error) {
	var record accounts.Record
	err := s.db.QueryRowContext(ctx, "SELECT id,password_hash,salt FROM auth.users WHERE email=$1",
		email).Scan(&record.ID, &record.Hash, &record.Salt)
	if errors.Is(err, sql.ErrNoRows) {
		return accounts.Record{}, false, nil
	}
	return record, err == nil, err
}
