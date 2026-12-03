package service

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

func (s *Service) GetReportSummary(ctx context.Context, from, to string) (domain.ReportSummary, error) {
	if err := domain.ValidatePeriod(from, to); err != nil {
		return domain.ReportSummary{}, err
	}
	cacheCtx, cancel := context.WithTimeout(ctx, time.Second)
	key, keyErr := s.cache.ReportKey(cacheCtx, from, to)
	if keyErr == nil {
		var summary domain.ReportSummary
		hit, err := s.cache.Get(cacheCtx, key, &summary)
		if err == nil && hit {
			cancel()
			if err := ctx.Err(); err != nil {
				return domain.ReportSummary{}, err
			}
			s.log.Info("report summary", "cache", "hit", "from", from, "to", to)
			return summary, nil
		}
		if err != nil {
			s.log.Warn("report cache read failed; using PostgreSQL", "error", err)
		}
	} else {
		s.log.Warn("report cache unavailable; using PostgreSQL", "error", keyErr)
	}
	cancel()
	if err := ctx.Err(); err != nil {
		return domain.ReportSummary{}, err
	}
	s.log.Info("report summary", "cache", "miss", "from", from, "to", to)
	totals, err := s.calculateCategoryTotals(ctx, from, to)
	if err != nil {
		return domain.ReportSummary{}, err
	}
	summary := domain.ReportSummary{From: from, To: to, ByCategory: totals}
	for _, item := range totals {
		if (item.Amount > 0 && summary.Total > domain.Money(math.MaxInt64)-item.Amount) ||
			(item.Amount < 0 && summary.Total < domain.Money(math.MinInt64)-item.Amount) {
			return domain.ReportSummary{}, fmt.Errorf("report total is out of range")
		}
		summary.Total += item.Amount
	}
	if err := ctx.Err(); err != nil {
		return domain.ReportSummary{}, err
	}
	if keyErr == nil {
		writeCtx, writeCancel := context.WithTimeout(ctx, time.Second)
		defer writeCancel()
		if err := s.cache.Set(writeCtx, key, summary); err != nil {
			s.log.Warn("report cache write failed", "error", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return domain.ReportSummary{}, err
	}
	return summary, nil
}

func (s *Service) calculateCategoryTotals(ctx context.Context, from, to string) (_ []domain.CategoryTotal, err error) {
	calcCtx, cancel := context.WithCancelCause(ctx)
	heartbeatDone := make(chan struct{})
	go s.reportHeartbeat(calcCtx, heartbeatDone)
	defer func() {
		cancel(nil)
		<-heartbeatDone
		s.log.Info("report calculation stopped", "error", err)
	}()

	categories, err := s.expenses.ListCategoriesInPeriod(calcCtx, from, to)
	if calcCtx.Err() != nil {
		return nil, calcCtx.Err()
	}
	if err != nil {
		return nil, err
	}

	totals := make([]domain.CategoryTotal, len(categories))
	var workers sync.WaitGroup
	for i, category := range categories {
		if calcCtx.Err() != nil {
			break
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			if calcCtx.Err() != nil {
				return
			}
			amount, err := s.expenses.SumCategoryInPeriod(calcCtx, category, from, to)
			if err != nil {
				cancel(err)
				return
			}
			totals[i] = domain.CategoryTotal{Category: category, Amount: amount}
		}()
	}
	workers.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := context.Cause(calcCtx); err != nil {
		return nil, err
	}
	return totals, nil
}

func (s *Service) reportHeartbeat(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			s.log.Info("calculating report")
		}
	}
}
