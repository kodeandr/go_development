package cache

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

const (
	socketTimeout    = 200 * time.Millisecond
	operationTimeout = 250 * time.Millisecond
	reportTTL        = 5 * time.Minute
)

type Redis struct {
	client     *redis.Client
	circuit    breaker
	operations *prometheus.CounterVec
	duration   *prometheus.HistogramVec
}

func NewRedis(addr, password string, registry prometheus.Registerer) *Redis {
	ops := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cashcraft_redis_operations_total",
		Help: "Report cache operations by outcome, including skipped operations.",
	}, []string{"operation", "result"})
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "cashcraft_redis_operation_duration_seconds",
		Help:    "Latency of executed Redis commands, including failed attempts.",
		Buckets: []float64{.001, .005, .01, .025, .05, .1, .2, .25, .5, 1},
	}, []string{"operation"})
	registry.MustRegister(ops, duration)
	for _, op := range []string{"get", "set"} {
		ops.WithLabelValues(op, "error")
		ops.WithLabelValues(op, "bypass")
		duration.WithLabelValues(op)
	}
	ops.WithLabelValues("get", "hit")
	ops.WithLabelValues("get", "miss")
	ops.WithLabelValues("set", "ok")
	client := redis.NewClient(&redis.Options{
		Addr:                  addr,
		Password:              password,
		MaxRetries:            -1,
		ContextTimeoutEnabled: true,
		DialTimeout:           socketTimeout,
		ReadTimeout:           socketTimeout,
		WriteTimeout:          socketTimeout,
		PoolTimeout:           socketTimeout,
	})
	return &Redis{client: client, operations: ops, duration: duration}
}

func (r *Redis) Close() error { return r.client.Close() }

func (r *Redis) execute(ctx context.Context, op string, run func(context.Context) (string, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	generation, allowed := r.circuit.begin(time.Now(), op == "get")
	if !allowed {
		r.operations.WithLabelValues(op, "bypass").Inc()
		return service.ErrCacheBypass
	}
	cmdCtx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	start := time.Now()
	result, err := run(cmdCtx)
	elapsed := time.Since(start)
	r.circuit.finish(generation, time.Now(), err != nil, ctx.Err() != nil)
	r.duration.WithLabelValues(op).Observe(elapsed.Seconds())
	r.operations.WithLabelValues(op, result).Inc()
	return err
}

func (r *Redis) Get(ctx context.Context, key string) (domain.ReportSummary, bool, error) {
	var report domain.ReportSummary
	var hit bool
	err := r.execute(ctx, "get", func(ctx context.Context) (string, error) {
		value, err := r.client.Get(ctx, key).Bytes()
		if errors.Is(err, redis.Nil) {
			return "miss", nil
		}
		if err != nil {
			return "error", err
		}
		// A malformed entry can be replaced without disabling healthy Redis keys.
		if err := json.Unmarshal(value, &report); err != nil || report.Total == "" {
			return "error", nil
		}
		hit = true
		return "hit", nil
	})
	return report, hit, err
}

func (r *Redis) Set(ctx context.Context, key string, report domain.ReportSummary) error {
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return r.execute(ctx, "set", func(ctx context.Context) (string, error) {
		if err := r.client.Set(ctx, key, data, reportTTL).Err(); err != nil {
			return "error", err
		}
		return "ok", nil
	})
}
