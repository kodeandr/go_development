package service

import (
	"context"
	"fmt"
	"math"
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
	s.log.Info("report summary", "cache", "miss", "from", from, "to", to)
	totals, err := s.expenses.SummarizeByCategory(ctx, from, to)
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
	if keyErr == nil {
		writeCtx, writeCancel := context.WithTimeout(ctx, time.Second)
		defer writeCancel()
		if err := s.cache.Set(writeCtx, key, summary); err != nil {
			s.log.Warn("report cache write failed", "error", err)
		}
	}
	return summary, nil
}
