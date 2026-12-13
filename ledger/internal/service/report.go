package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

var ErrCacheBypass = errors.New("report cache temporarily disabled")

func (s *Service) Report(ctx context.Context, owner string, period domain.Period) (domain.ReportSummary, error) {
	from, to := period.From.Format(time.DateOnly), period.To.Format(time.DateOnly)
	var populate bool
	if s.cache != nil {
		version, err := s.store.Version(ctx, owner)
		if err != nil {
			return domain.ReportSummary{}, err
		}
		cached, hit, err := s.cache.Get(ctx, reportKey(owner, from, to, version))
		if ctx.Err() != nil {
			return domain.ReportSummary{}, ctx.Err()
		}
		switch {
		case errors.Is(err, ErrCacheBypass):
			s.log.Debug("report cache", "cache", "bypass")
		case err != nil:
			s.log.Warn("redis report read", "error", err)
		case hit:
			s.log.Info("report cache", "cache", "hit", "from", from, "to", to, "version", version)
			return cached, nil
		default:
			s.log.Info("report cache", "cache", "miss", "from", from, "to", to, "version", version)
			populate = true
		}
	}

	version, budgets, spending, err := s.store.ReportSnapshot(ctx, owner, period)
	if err != nil {
		return domain.ReportSummary{}, err
	}
	report, err := buildReport(period, budgets, spending)
	if err != nil {
		return domain.ReportSummary{}, err
	}
	if populate && ctx.Err() == nil {
		// A concurrent write may have changed the version since the first lookup.
		err = s.cache.Set(ctx, reportKey(owner, from, to, version), report)
		if err != nil && !errors.Is(err, ErrCacheBypass) {
			s.log.Warn("redis report write", "error", err)
		}
	}
	return report, nil
}

func reportKey(owner, from, to string, version int64) string {
	return fmt.Sprintf("cashcraft:report:v1:%s:%s:%s:%d", owner, from, to, version)
}

type monthCategory struct{ month, category string }
type totals struct {
	label                    string
	limit, spent             domain.Money
	hasBudget, missingBudget bool
}

func buildReport(period domain.Period, budgets []domain.Budget, spending []domain.MonthlySpending) (domain.ReportSummary, error) {
	result := domain.ReportSummary{
		From: period.From.Format(time.DateOnly), To: period.To.Format(time.DateOnly),
		Months: []string{}, Categories: []domain.CategoryTotal{},
	}
	month := time.Date(period.From.Year(), period.From.Month(), 1, 0, 0, 0, 0, time.UTC)
	for !month.After(period.To) {
		result.Months = append(result.Months, month.Format("2006-01"))
		month = month.AddDate(0, 1, 0)
	}
	categories := map[string]*totals{}
	limits := map[monthCategory]bool{}
	for _, budget := range budgets {
		row := categories[budget.CategoryKey]
		if row == nil {
			row = &totals{}
			categories[budget.CategoryKey] = row
		}
		row.label = budget.Category
		row.hasBudget = true
		if err := addMoney(&row.limit, budget.Limit); err != nil {
			return domain.ReportSummary{}, err
		}
		limits[monthCategory{budget.Month, budget.CategoryKey}] = true
	}

	var total domain.Money
	for _, spent := range spending {
		row := categories[spent.CategoryKey]
		if row == nil {
			row = &totals{label: spent.Category}
			categories[spent.CategoryKey] = row
		}
		if !limits[monthCategory{spent.Month, spent.CategoryKey}] {
			row.missingBudget = true
		}
		if err := addMoney(&row.spent, spent.Amount); err != nil {
			return domain.ReportSummary{}, err
		}
		if err := addMoney(&total, spent.Amount); err != nil {
			return domain.ReportSummary{}, err
		}
	}
	result.Total = total.String()
	keys := make([]string, 0, len(categories))
	for key := range categories {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		row := categories[key]
		out := domain.CategoryTotal{Category: row.label, Spent: row.spent.String()}
		if row.hasBudget {
			limit := row.limit.String()
			out.Limit = &limit
		}
		if row.hasBudget && !row.missingBudget {
			remaining := (row.limit - row.spent).String()
			used := percentage(row.spent, row.limit)
			out.Remaining, out.UsedPercent = &remaining, &used
		}
		result.Categories = append(result.Categories, out)
	}
	return result, nil
}

func addMoney(total *domain.Money, amount domain.Money) error {
	if amount > math.MaxInt64-*total {
		return fmt.Errorf("report total exceeds the supported range")
	}
	*total += amount
	return nil
}

func percentage(spent, limit domain.Money) float64 {
	numerator := new(big.Int).Mul(big.NewInt(int64(spent)), big.NewInt(10_000))
	numerator.Add(numerator, big.NewInt(int64(limit)/2))
	numerator.Quo(numerator, big.NewInt(int64(limit)))
	result, _ := new(big.Rat).SetFrac(numerator, big.NewInt(100)).Float64()
	return result
}
