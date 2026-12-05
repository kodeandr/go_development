package cache

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/redis/go-redis/v9"
)

type Redis struct{ Client *redis.Client }

func (r Redis) Get(ctx context.Context, key string) (domain.ReportSummary, bool, error) {
	value, err := r.Client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return domain.ReportSummary{}, false, nil
	}
	if err != nil {
		return domain.ReportSummary{}, false, err
	}
	var report domain.ReportSummary
	err = json.Unmarshal(value, &report)
	return report, err == nil, err
}

func (r Redis) Set(ctx context.Context, key string, report domain.ReportSummary) error {
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return r.Client.Set(ctx, key, data, 5*time.Minute).Err()
}
