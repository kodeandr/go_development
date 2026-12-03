package ledger

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kodeandr/go_development/ledger/internal/cache"
	"github.com/kodeandr/go_development/ledger/internal/config"
	"github.com/kodeandr/go_development/ledger/internal/repository/pg"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/redis/go-redis/v9"
)

type application struct {
	*service.Service
	ping func(context.Context) error
}

func (a *application) Ping(ctx context.Context) error { return a.ping(ctx) }

// Open assembles Ledger using the environment and returns its resource cleanup.
func Open(ctx context.Context, logger *slog.Logger) (Service, func() error, error) {
	if logger == nil {
		logger = slog.Default()
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	database, err := pg.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	logger.Info("connected to PostgreSQL", "max_open_conns", 10, "max_idle_conns", 5)
	reportCache, err := cache.Open(ctx, &redis.Options{
		Addr: cfg.RedisAddr, DB: cfg.RedisDB, Password: cfg.RedisPassword,
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
		ContextTimeoutEnabled: true, MaxRetries: -1,
	}, cfg.RedisKeyPrefix)
	if err != nil {
		return nil, nil, errors.Join(err, database.Close())
	}
	logger.Info("connected to Redis", "addr", cfg.RedisAddr, "db", cfg.RedisDB)
	closeFn := func() error { return errors.Join(reportCache.Close(), database.Close()) }
	store := pg.New(database)
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := store.CheckSchema(checkCtx); err != nil {
		return nil, nil, errors.Join(err, closeFn())
	}
	app := &application{
		Service: service.New(store, store, store, reportCache, logger),
		ping: func(ctx context.Context) error {
			if err := database.PingContext(ctx); err != nil {
				return err
			}
			return reportCache.Ping(ctx)
		},
	}
	return app, closeFn, nil
}
