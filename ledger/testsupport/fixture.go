//go:build integration

// Package testsupport prepares an isolated PostgreSQL schema and Redis prefix.
package testsupport

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/kodeandr/go_development/ledger/internal/repository/pg"
	"github.com/redis/go-redis/v9"
)

type Fixture struct {
	Database   *sql.DB
	DSN        string
	Redis      *redis.Client
	Prefix     string
	migrations string
	goose      string
}

func New(t *testing.T, ledgerDir string) *Fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set TEST_DATABASE_URL to a PostgreSQL URL; integration tests create and remove isolated schemas")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin, err := pg.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("cashcraft_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := admin.ExecContext(cleanupCtx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Errorf("remove test schema: %v", err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		t.Fatal("TEST_DATABASE_URL must be a postgres:// URL")
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	f := &Fixture{DSN: u.String(), Prefix: schema + ":"}
	f.Database, err = pg.Connect(ctx, f.DSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Database.Close() })
	f.migrations, err = filepath.Abs(filepath.Join(ledgerDir, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	f.goose, err = filepath.Abs(filepath.Join(ledgerDir, "..", ".bin", "goose"))
	if err != nil {
		t.Fatal(err)
	}
	if binary := os.Getenv("GOOSE_BIN"); binary != "" {
		f.goose = binary
	}
	f.Migrate(t, "up")
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	f.Redis = redis.NewClient(&redis.Options{
		Addr: addr, DB: 15, Password: os.Getenv("TEST_REDIS_PASSWORD"),
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
		ContextTimeoutEnabled: true, MaxRetries: -1,
	})
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		var cursor uint64
		for {
			keys, next, err := f.Redis.Scan(cleanupCtx, cursor, f.Prefix+"*", 100).Result()
			if err != nil {
				t.Errorf("scan test cache keys: %v", err)
				break
			}
			if len(keys) != 0 {
				if err := f.Redis.Del(cleanupCtx, keys...).Err(); err != nil {
					t.Errorf("remove test cache keys: %v", err)
				}
			}
			cursor = next
			if cursor == 0 {
				break
			}
		}
		f.Redis.Close()
	})
	if err := f.Redis.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *Fixture) Migrate(t *testing.T, command string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, f.goose, "-dir", f.migrations, "postgres", f.DSN, command).CombinedOutput()
	if err != nil {
		t.Fatalf("goose %s: %v\n%s\nInstall Goose with make tools before integration tests.", command, err, output)
	}
}

func (f *Fixture) Configure(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", f.DSN)
	t.Setenv("REDIS_ADDR", f.Redis.Options().Addr)
	t.Setenv("REDIS_DB", "15")
	t.Setenv("REDIS_PASSWORD", f.Redis.Options().Password)
	t.Setenv("REDIS_KEY_PREFIX", f.Prefix)
}
