package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kodeandr/go_development/gateway/internal/api"
	"github.com/kodeandr/go_development/ledger"
	"github.com/kodeandr/go_development/ledger/httpserver"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil)).With("service", "gateway")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("Gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	timeout, err := requestTimeout(os.Getenv("GATEWAY_REQUEST_TIMEOUT"))
	if err != nil {
		return err
	}
	service, closeFn, err := ledger.Open(ctx, logger)
	if err != nil {
		return err
	}
	defer closeFn()
	addr := os.Getenv("GATEWAY_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	return httpserver.Run(ctx, addr, api.New(service, service.Ping, logger, timeout), logger)
}

func requestTimeout(value string) (time.Duration, error) {
	if value == "" {
		return 2 * time.Second, nil
	}
	timeout, err := time.ParseDuration(value)
	if err != nil || timeout <= 0 {
		return 0, fmt.Errorf("GATEWAY_REQUEST_TIMEOUT must be a positive Go duration, got %q", value)
	}
	return timeout, nil
}
