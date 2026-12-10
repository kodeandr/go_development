package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

type cancelStore struct {
	Store
	calls   int
	waiting chan struct{}
}
type cancelTx struct{ OwnerTx }

func (cancelTx) BindImport(context.Context, string, []byte) error { return nil }
func (cancelTx) FindExpense(context.Context, string) (domain.Transaction, bool, error) {
	return domain.Transaction{}, false, nil
}
func (cancelTx) FindBudget(context.Context, string, string) (domain.Budget, bool, error) {
	return domain.Budget{}, false, nil
}
func (cancelTx) InsertExpense(context.Context, domain.Transaction, string) (int64, error) {
	return 1, nil
}
func (cancelTx) AdvanceVersion(context.Context) error { return nil }
func (s *cancelStore) WithOwner(ctx context.Context, _ string, fn func(OwnerTx) error) error {
	s.calls++
	if s.calls == 3 {
		close(s.waiting)
		<-ctx.Done()
		return ctx.Err()
	}
	return fn(cancelTx{})
}

func TestCancelImportKeepsCommittedRows(t *testing.T) {
	guard, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(guard)
	defer cancel()
	store := &cancelStore{waiting: make(chan struct{})}
	app := New(store, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan struct{})
	var result ImportResult
	var err error
	go func() {
		defer close(done)
		result, err = app.ImportCSV(ctx, "owner", "import-1", []byte(
			"date,category,amount,description\n2026-12-01,Книги,50,\n2026-12-02,Книги,60,\n2026-12-03,Книги,70,\n"))
	}()
	select {
	case <-store.waiting:
		cancel()
	case <-guard.Done():
		t.Fatal("second row never reached storage")
	}
	select {
	case <-done:
	case <-guard.Done():
		t.Fatal("import did not stop")
	}
	if !errors.Is(err, context.Canceled) || result.Read != 3 || result.Added != 1 || store.calls != 3 {
		t.Fatalf("unexpected canceled import: %+v / %v, calls %d", result, err, store.calls)
	}
}
