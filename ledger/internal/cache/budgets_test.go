package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/service"
)

func (s *reportStore) Budgets(_ context.Context, owner, month string) ([]domain.Budget, error) {
	s.budgetReads++
	if month != "" && month != "2026-12" {
		return []domain.Budget{}, nil
	}
	return []domain.Budget{{Category: owner, CategoryKey: owner, Month: "2026-12", Limit: domain.Money(100*s.version + 37)}}, nil
}

func checkBudget(t *testing.T, app *service.Service, owner, month, want string) {
	t.Helper()
	rows, err := app.Budgets(t.Context(), owner, month)
	if err != nil {
		t.Fatal(err)
	}
	if want == "" && rows != nil && len(rows) == 0 {
		return
	}
	if len(rows) != 1 || rows[0].Category != owner || rows[0].Limit.String() != want {
		t.Fatalf("owner=%s month=%s rows=%+v want=%s", owner, month, rows, want)
	}
}

func TestBudgetCacheScopesAndExpiry(t *testing.T) {
	server := miniredis.RunT(t)
	r, store, app := newApp(t, server.Addr())
	for range 2 {
		checkBudget(t, app, "one", "", "1.37")
		checkBudget(t, app, "two", "", "1.37")
		checkBudget(t, app, "one", "2026-12", "1.37")
		checkBudget(t, app, "one", "2026-11", "")
	}
	if store.budgetReads != 4 {
		t.Fatalf("budget queries=%d, want 4", store.budgetReads)
	}
	checkCount(t, r, "get", "miss", 4)
	checkCount(t, r, "get", "hit", 4)
	if _, err := app.Budgets(t.Context(), "one", "all"); err == nil {
		t.Fatal("invalid month accepted as an unfiltered query")
	}
	server.FastForward(19 * time.Second)
	checkBudget(t, app, "one", "", "1.37")
	server.FastForward(time.Second)
	checkBudget(t, app, "one", "", "1.37")
	checkCount(t, r, "get", "miss", 5)
	checkCount(t, r, "get", "hit", 5)
	store.version++
	checkBudget(t, app, "one", "", "2.37")
	checkCount(t, r, "get", "miss", 6)
}

func TestBudgetCacheUnavailable(t *testing.T) {
	server := miniredis.RunT(t)
	r, store, app := newApp(t, server.Addr())
	server.Close()
	checkBudget(t, app, "one", "", "1.37")
	store.version++
	checkBudget(t, app, "one", "", "2.37")
	checkCount(t, r, "get", "error", 1)
	checkCount(t, r, "get", "bypass", 1)
	checkCount(t, r, "set", "error", 0)
}
