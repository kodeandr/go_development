package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/kodeandr/go_development/ledger/domain"
)

func (s *Service) Budgets(ctx context.Context, owner, month string) ([]domain.Budget, error) {
	scope := "all"
	if month != "" {
		if _, err := domain.ParseMonth(month); err != nil {
			return nil, err
		}
		scope = month
	}
	if s.cache == nil {
		return s.store.Budgets(ctx, owner, month)
	}

	version, err := s.store.Version(ctx, owner)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("cashcraft:budgets:v1:%s:%s:%d", owner, scope, version)
	rows, hit, err := s.cache.GetBudgets(ctx, key)
	if err != nil {
		if !errors.Is(err, ErrCacheBypass) {
			s.log.Warn("redis budgets read", "error", err)
		}
		return s.store.Budgets(ctx, owner, month)
	}
	if hit {
		s.log.Info("budgets cache", "cache", "hit", "month", scope, "version", version)
		return rows, nil
	}
	s.log.Info("budgets cache", "cache", "miss", "month", scope, "version", version)
	rows, err = s.store.Budgets(ctx, owner, month)
	if err != nil {
		return nil, err
	}
	// A concurrent commit makes this key obsolete, even if SET finishes later.
	if ctx.Err() == nil {
		if err := s.cache.SetBudgets(ctx, key, rows); err != nil && !errors.Is(err, ErrCacheBypass) {
			s.log.Warn("redis budgets write", "error", err)
		}
	}
	return rows, nil
}
