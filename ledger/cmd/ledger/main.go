package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/ledger/internal/cache"
	"github.com/kodeandr/go_development/ledger/internal/grpcapi"
	"github.com/kodeandr/go_development/ledger/internal/repository/pg"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/kodeandr/go_development/shared/config"
	"github.com/kodeandr/go_development/shared/database"
	"github.com/kodeandr/go_development/shared/httpserver"
	"github.com/kodeandr/go_development/shared/serve"
	"github.com/kodeandr/go_development/shared/session"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/errgroup"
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
	registry := prometheus.NewRegistry()
	client := connectRedis(ctx, log, registry)
	var backend service.Cache
	if client != nil {
		defer client.Close()
		backend = client
	}
	app := service.New(pg.New(db), backend, log)
	server := grpc.NewServer(grpc.UnaryInterceptor(grpcapi.Authenticate(verifier, log)),
		grpc.MaxRecvMsgSize(serve.MaxMessageBytes), grpc.MaxSendMsgSize(serve.MaxMessageBytes))
	rpc.RegisterLedgerServer(server, grpcapi.New(app))
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		return httpserver.Run(ctx, config.Get("LEDGER_METRICS_ADDR", "127.0.0.1:9091"), mux, log, 5*time.Second)
	})
	group.Go(func() error { return serve.GRPC(ctx, config.Get("LEDGER_ADDR", ":50051"), server, log) })
	return group.Wait()
}

func connectRedis(ctx context.Context, log *slog.Logger, registry prometheus.Registerer) *cache.Redis {
	db, err := strconv.Atoi(config.Get("REDIS_DB", "0"))
	if err != nil || db < 0 {
		log.Warn("invalid REDIS_DB, cache disabled")
		return nil
	}
	client := cache.NewRedis(config.Get("REDIS_ADDR", "localhost:6379"), os.Getenv("REDIS_PASSWORD"), db, registry)
	if err := client.Ping(ctx); err != nil {
		log.Warn("Redis unavailable, using PostgreSQL until retry", "error", err)
	} else {
		log.Info("Redis connected", "db", db)
	}
	return client
}
