package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/prometheus/client_golang/prometheus"
)

func TestRedisConfig(t *testing.T) {
	server := miniredis.RunT(t)
	server.RequireAuth("test-password")
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_PASSWORD", "test-password")
	for _, tc := range []struct {
		db    string
		index int
	}{{"", 0}, {"3", 3}} {
		t.Setenv("REDIS_DB", tc.db)
		var logs bytes.Buffer
		r := connectRedis(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), prometheus.NewRegistry())
		if r == nil || !strings.Contains(logs.String(), "Redis connected") || strings.Contains(logs.String(), "test-password") {
			t.Fatalf("unexpected connection log: %s", logs.String())
		}
		if err := r.SetBudgets(t.Context(), "budgets", []domain.Budget{}); err != nil {
			t.Fatal(err)
		}
		r.Close()
		if !server.DB(tc.index).Exists("budgets") {
			t.Fatalf("missing key in db %d", tc.index)
		}
		server.FlushAll()
	}
	for _, value := range []string{"-1", "invalid"} {
		t.Setenv("REDIS_DB", value)
		if r := connectRedis(t.Context(), slog.Default(), prometheus.NewRegistry()); r != nil {
			r.Close()
			t.Fatal("invalid REDIS_DB must not select another database")
		}
	}
}
