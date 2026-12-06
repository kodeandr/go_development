package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kodeandr/go_development/ledger"
	"github.com/kodeandr/go_development/ledger/internal/grpcapi"
)

func main() {
	budgetsFile := flag.String("budgets", "", "load budgets from a JSON file before starting")
	flag.Parse()
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil)).With("service", "ledger")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger, *budgetsFile); err != nil {
		logger.Error("Ledger stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, budgetsFile string) error {
	service, closeFn, err := ledger.Open(ctx, logger)
	if err != nil {
		return err
	}
	defer closeFn()
	if budgetsFile != "" {
		if err := loadFile(ctx, service, budgetsFile); err != nil {
			return err
		}
		logger.Info("budgets loaded", "file", budgetsFile)
	}
	addr := os.Getenv("LEDGER_LISTEN_ADDR")
	if addr == "" {
		addr = ":50051"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen for Ledger gRPC: %w", err)
	}
	defer listener.Close()

	server := grpcapi.New(service, logger)
	servingDone := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			timer := time.AfterFunc(8*time.Second, server.Stop)
			defer timer.Stop()
			server.GracefulStop()
		case <-servingDone:
		}
	}()
	logger.Info("Ledger gRPC listening", "addr", listener.Addr())
	err = server.Serve(listener)
	close(servingDone)
	<-shutdownDone
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func loadFile(ctx context.Context, service ledger.Service, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open budgets file: %w", err)
	}
	defer file.Close()
	return service.LoadBudgets(ctx, bufio.NewReader(file))
}
