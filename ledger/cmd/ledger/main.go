package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/ledger/internal/cache"
	"github.com/kodeandr/go_development/ledger/internal/grpcapi"
	"github.com/kodeandr/go_development/ledger/internal/repository/pg"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/kodeandr/go_development/shared/config"
	"github.com/kodeandr/go_development/shared/database"
	"github.com/kodeandr/go_development/shared/serve"
	"github.com/kodeandr/go_development/shared/session"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil)).With("service", "ledger")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("Ledger stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	verifier, err := session.NewVerifier(os.Getenv("JWT_PUBLIC_KEY"))
	if err != nil {
		return err
	}
	db, err := database.Connect(ctx, config.Database("cashcraft_ledger"))
	if err != nil {
		return err
	}
	defer db.Close()
	client := redis.NewClient(&redis.Options{Addr: config.Get("REDIS_ADDR", "localhost:6379"),
		Password: os.Getenv("REDIS_PASSWORD"), MaxRetries: -1, ContextTimeoutEnabled: true,
		DialTimeout: 200 * time.Millisecond, ReadTimeout: 200 * time.Millisecond, WriteTimeout: 200 * time.Millisecond})
	defer client.Close()
	app := service.New(pg.New(db), cache.Redis{Client: client}, log)
	server := grpc.NewServer(grpc.UnaryInterceptor(grpcapi.Authenticate(verifier, log)),
		grpc.MaxRecvMsgSize(serve.MaxMessageBytes), grpc.MaxSendMsgSize(serve.MaxMessageBytes))
	rpc.RegisterLedgerServer(server, grpcapi.New(app))
	return serve.GRPC(ctx, config.Get("LEDGER_ADDR", ":50051"), server, log)
}
