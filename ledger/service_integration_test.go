//go:build integration

package ledger

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/cache"
	"github.com/kodeandr/go_development/ledger/internal/repository/pg"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/kodeandr/go_development/ledger/testsupport"
	"github.com/redis/go-redis/v9"
)

type fixture struct {
	*testsupport.Fixture
	cache   *cache.Cache
	service *service.Service
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{Fixture: testsupport.New(t, ".")}
	f.cache = cache.New(f.Redis, f.Prefix)
	f.service = newTestService(f.Database, f.cache, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return f
}

func newTestService(database *sql.DB, reportCache *cache.Cache, logger *slog.Logger) *service.Service {
	store := pg.New(database)
	return service.New(store, store, store, reportCache, logger)
}

func add(t *testing.T, f *fixture, category string, amount domain.Money, date string) domain.Transaction {
	t.Helper()
	expense := domain.Transaction{Category: category, Amount: amount, Date: date, Description: "test purchase"}
	if err := f.service.AddTransaction(context.Background(), &expense); err != nil {
		t.Fatal(err)
	}
	if expense.ID <= 0 {
		t.Fatal("database-generated id was not returned")
	}
	return expense
}

func TestIntegrationBudgetUpsertAndLimits(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, limit := range []domain.Money{5_000, 10_000} {
		if _, err := f.service.SetBudget(ctx, domain.Budget{Category: "food", Limit: limit}); err != nil {
			t.Fatal(err)
		}
	}
	budgets, err := f.service.ListBudgets(ctx)
	if err != nil || len(budgets) != 1 || budgets[0].Limit != 10_000 {
		t.Fatalf("upsert: %+v, %v", budgets, err)
	}
	add(t, f, "food", 6_010, "2026-01-10")
	last := add(t, f, "food", 3_990, "2026-01-10")
	rejected := domain.Transaction{Category: "food", Amount: 1, Date: "2026-01-10"}
	if err := f.service.AddTransaction(ctx, &rejected); !errors.Is(err, domain.ErrBudgetExceeded) || rejected.ID != 0 {
		t.Fatalf("expected a budget conflict without an id; got %v, id=%d", err, rejected.ID)
	}
	transactions, err := f.service.ListTransactions(ctx)
	if err != nil || len(transactions) != 2 || transactions[0].ID != last.ID {
		t.Fatalf("rejected transaction was inserted or ordering is wrong: %+v, %v", transactions, err)
	}
	add(t, f, "without-budget", 50_000, "2026-01-11")
	var spent string
	if err := f.Database.QueryRow(`SELECT SUM(amount)::text FROM expenses WHERE category='food'`).Scan(&spent); err != nil || spent != "100.00" {
		t.Fatalf("spent %s, error %v", spent, err)
	}
}

func TestIntegrationValidationAndConstraints(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.service.SetBudget(ctx, domain.Budget{Category: "food", Limit: 0}); err == nil {
		t.Fatal("zero budget was accepted")
	}
	for _, tx := range []domain.Transaction{
		{Category: "food", Amount: 0, Date: "2026-01-01"},
		{Category: "food", Amount: -100, Date: "2026-01-01"},
		{Category: " ", Amount: 100, Date: "2026-01-01"},
		{Category: "food", Amount: 100, Date: "2026-02-30"},
	} {
		if err := f.service.AddTransaction(ctx, &tx); err == nil {
			t.Fatalf("invalid transaction accepted: %+v", tx)
		}
	}
	transactions, err := f.service.ListTransactions(ctx)
	if err != nil || transactions == nil || len(transactions) != 0 {
		t.Fatalf("invalid rows persisted: %+v, %v", transactions, err)
	}
	for _, query := range []string{
		`INSERT INTO budgets(category, limit_amount) VALUES ('zero', 0)`,
		`INSERT INTO budgets(category, limit_amount) VALUES ('negative', -1)`,
		`INSERT INTO expenses(amount, category, date) VALUES (0, 'food', '2026-01-01')`,
	} {
		if _, err := f.Database.Exec(query); err == nil {
			t.Fatalf("database constraint is missing: %s", query)
		}
	}
}

func TestIntegrationConcurrentSpending(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := f.service.SetBudget(ctx, domain.Budget{Category: "food", Limit: 10_000}); err != nil {
		t.Fatal(err)
	}
	var accepted, conflicts atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			tx := domain.Transaction{Category: "food", Amount: 1_000, Date: "2026-01-01"}
			err := f.service.AddTransaction(ctx, &tx)
			switch {
			case err == nil:
				accepted.Add(1)
			case errors.Is(err, domain.ErrBudgetExceeded):
				conflicts.Add(1)
			default:
				t.Errorf("concurrent request failed: %v", err)
			}
		}()
	}
	group.Wait()
	if accepted.Load() != 10 || conflicts.Load() != 10 {
		t.Fatalf("accepted=%d, conflicts=%d; want 10 and 10", accepted.Load(), conflicts.Load())
	}
	var count int
	var total string
	if err := f.Database.QueryRow(`SELECT COUNT(*), SUM(amount)::text FROM expenses`).Scan(&count, &total); err != nil || count != 10 || total != "100.00" {
		t.Fatalf("rows=%d, total=%s, error=%v", count, total, err)
	}
}

func TestIntegrationDataSurvivesNewConnection(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.service.SetBudget(ctx, domain.Budget{Category: "food", Limit: 10_000}); err != nil {
		t.Fatal(err)
	}
	expense := add(t, f, "food", 123, "2026-01-01")
	f.Database.Close()
	var err error
	f.Database, err = pg.Connect(ctx, f.DSN)
	if err != nil {
		t.Fatal(err)
	}
	f.service = newTestService(f.Database, f.cache, slog.Default())
	budgets, err := f.service.ListBudgets(ctx)
	if err != nil || len(budgets) != 1 {
		t.Fatalf("budgets after reopening: %+v, %v", budgets, err)
	}
	transactions, err := f.service.ListTransactions(ctx)
	if err != nil || len(transactions) != 1 || transactions[0] != expense {
		t.Fatalf("transactions after reopening: %+v, %v", transactions, err)
	}
}

func TestIntegrationReportCache(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	f.service = newTestService(f.Database, f.cache, logger)
	add(t, f, "food", 1_000, "2026-01-01")
	add(t, f, "food", 100, "2026-01-31")
	add(t, f, "travel", 500, "2026-01-15")
	add(t, f, "outside", 99_900, "2025-12-31")
	add(t, f, "outside", 99_900, "2026-02-01")
	first, err := f.service.GetReportSummary(ctx, "2026-01-01", "2026-01-31")
	if err != nil || first.Total != 1_600 || len(first.ByCategory) != 2 || first.ByCategory[0].Category != "food" {
		t.Fatalf("report: %+v, %v", first, err)
	}
	key, err := f.cache.ReportKey(ctx, first.From, first.To)
	if err != nil {
		t.Fatal(err)
	}
	ttl, err := f.Redis.TTL(ctx, key).Result()
	if err != nil || ttl <= 0 || ttl > cache.ReportTTL {
		t.Fatalf("report TTL: %v, %v", ttl, err)
	}
	// Закрытая БД доказывает, что второй запрос читает Redis, а не пересчитывает отчёт.
	f.Database.Close()
	second, err := f.service.GetReportSummary(ctx, first.From, first.To)
	if err != nil || second.Total != first.Total {
		t.Fatalf("cache hit with closed database: %+v, %v", second, err)
	}
	f.Database, err = pg.Connect(ctx, f.DSN)
	if err != nil {
		t.Fatal(err)
	}
	f.service = newTestService(f.Database, f.cache, logger)
	if !strings.Contains(logs.String(), "cache=hit") || !strings.Contains(logs.String(), "cache=miss") {
		t.Fatalf("cache hit/miss were not logged: %s", logs.String())
	}
	if _, err := f.Database.Exec(`INSERT INTO expenses(amount, category, date) VALUES (2.00, 'food', '2026-01-15')`); err != nil {
		t.Fatal(err)
	}
	if err := f.Redis.PExpire(ctx, key, time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	afterExpiry, err := f.service.GetReportSummary(ctx, first.From, first.To)
	if err != nil || afterExpiry.Total != 1_800 {
		t.Fatalf("report was not recomputed after expiry: %+v, %v", afterExpiry, err)
	}
	add(t, f, "food", 100, "2026-01-15")
	afterWrite, err := f.service.GetReportSummary(ctx, first.From, first.To)
	if err != nil || afterWrite.Total != 1_900 {
		t.Fatalf("report was not invalidated after a transaction: %+v, %v", afterWrite, err)
	}
	newKey, err := f.cache.ReportKey(ctx, first.From, first.To)
	if err != nil || newKey == key {
		t.Fatalf("report key version did not change: %s, %v", newKey, err)
	}
	if err := f.Redis.Set(ctx, newKey, "not JSON", cache.ReportTTL).Err(); err != nil {
		t.Fatal(err)
	}
	recovered, err := f.service.GetReportSummary(ctx, first.From, first.To)
	if err != nil || recovered.Total != 1_900 {
		t.Fatalf("corrupted cache must fall back to PostgreSQL: %+v, %v", recovered, err)
	}
}

func TestIntegrationRedisFailureDoesNotLoseTransactions(t *testing.T) {
	f := setup(t)
	brokenClient := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond,
		ContextTimeoutEnabled: true, MaxRetries: -1,
	})
	defer brokenClient.Close()
	f.service = newTestService(f.Database, cache.New(brokenClient, f.Prefix), slog.Default())
	add(t, f, "food", 250, "2026-01-01")
	report, err := f.service.GetReportSummary(context.Background(), "2026-01-01", "2026-01-01")
	if err != nil || report.Total != 250 {
		t.Fatalf("Redis failure broke the PostgreSQL workflow: %+v, %v", report, err)
	}
}

func TestIntegrationMigrationsUpAndDown(t *testing.T) {
	f := setup(t)
	f.Migrate(t, "up")
	for i := 0; i < 2; i++ {
		f.Migrate(t, "down")
	}
	var budgets, expenses sql.NullString
	if err := f.Database.QueryRow(`SELECT to_regclass('budgets')::text, to_regclass('expenses')::text`).Scan(&budgets, &expenses); err != nil || budgets.Valid || expenses.Valid {
		t.Fatalf("down did not remove tables: %v, %v, %v", budgets, expenses, err)
	}
	f.Migrate(t, "up")
}

func TestIntegrationLoadBudgets(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	input := `[{"category":"food","limit":100},{"category":"travel","limit":50},{"category":"food","limit":200}]`
	if err := f.service.LoadBudgets(ctx, strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	budgets, err := f.service.ListBudgets(ctx)
	if err != nil || len(budgets) != 2 || budgets[0].Category != "food" || budgets[0].Limit != 20_000 {
		t.Fatalf("imported budgets: %+v, %v", budgets, err)
	}
	if err := f.service.LoadBudgets(ctx, strings.NewReader(`[{"category":"new","limit":5},{"category":"invalid","limit":0}]`)); err == nil {
		t.Fatal("invalid batch was accepted")
	}
	budgets, err = f.service.ListBudgets(ctx)
	if err != nil || len(budgets) != 2 {
		t.Fatalf("invalid batch partially persisted: %+v, %v", budgets, err)
	}
}

func TestIntegrationOpenAndPool(t *testing.T) {
	f := setup(t)
	f.Configure(t)
	if got := f.Database.Stats().MaxOpenConnections; got != 10 {
		t.Fatalf("max open connections = %d, want 10", got)
	}

	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := Open(canceled, logger); !errors.Is(err, context.Canceled) {
		t.Fatalf("Open should honor context cancellation, got %v", err)
	}
	app, closeFn, err := Open(ctx, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Ping(ctx); err != nil {
		closeFn()
		t.Fatal(err)
	}
	if err := closeFn(); err != nil {
		t.Fatal(err)
	}
	if err := app.Ping(ctx); err == nil {
		t.Fatal("application still uses the database after cleanup")
	}
}
