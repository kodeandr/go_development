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
	"github.com/kodeandr/go_development/auth/internal/accounts"
	"github.com/kodeandr/go_development/auth/internal/pgusers"
	"github.com/kodeandr/go_development/shared/config"
	"github.com/kodeandr/go_development/shared/database"
	"github.com/kodeandr/go_development/shared/serve"
	"github.com/kodeandr/go_development/shared/session"
	"google.golang.org/grpc"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil)).With("service", "auth")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("Auth stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	key, err := session.NewIssuer(os.Getenv("JWT_PRIVATE_KEY"))
	if err != nil {
		return err
	}
	ttl, err := time.ParseDuration(config.Get("JWT_TTL", "30m"))
	if err != nil || ttl < time.Second || ttl > 24*time.Hour {
		return fmt.Errorf("JWT_TTL must be a duration from 1s to 24h")
	}
	db, err := database.Connect(ctx, config.Database("cashcraft_auth"))
	if err != nil {
		return err
	}
	defer db.Close()
	server := grpc.NewServer()
	rpc.RegisterAuthServer(server, accounts.New(pgusers.New(db), key, ttl, log))
	return serve.GRPC(ctx, config.Get("AUTH_ADDR", ":50052"), server, log)
}
