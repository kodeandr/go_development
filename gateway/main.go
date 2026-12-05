package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/gateway/internal/api"
	"github.com/kodeandr/go_development/shared/config"
	"github.com/kodeandr/go_development/shared/httpserver"
	"github.com/kodeandr/go_development/shared/serve"
	"github.com/kodeandr/go_development/shared/session"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil)).With("service", "gateway")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("Gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	timeout, err := time.ParseDuration(config.Get("GATEWAY_REQUEST_TIMEOUT", "5s"))
	if err != nil || timeout <= 0 || timeout > 60*time.Second {
		return fmt.Errorf("GATEWAY_REQUEST_TIMEOUT must be a positive duration up to 60s")
	}
	verifier, err := session.NewVerifier(os.Getenv("JWT_PUBLIC_KEY"))
	if err != nil {
		return err
	}

	connect := func(addr string) (*grpc.ClientConn, error) {
		return grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithNoProxy(),
			grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(serve.MaxMessageBytes)))
	}
	auth, err := connect(config.Get("AUTH_TARGET", "localhost:50052"))
	if err != nil {
		return err
	}
	defer auth.Close()
	ledger, err := connect(config.Get("LEDGER_TARGET", "localhost:50051"))
	if err != nil {
		return err
	}
	defer ledger.Close()
	handler := api.New(rpc.NewAuthClient(auth), rpc.NewLedgerClient(ledger), verifier, log, timeout)
	return httpserver.Run(ctx, config.Get("GATEWAY_ADDR", ":8080"), handler, log, timeout)
}
