package service

import (
	"context"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/kodeandr/go_development/ledger/domain"
)

type ReportCache interface {
	ReportKey(ctx context.Context, from, to string) (string, error)
	Get(ctx context.Context, key string, report *domain.ReportSummary) (bool, error)
	Set(ctx context.Context, key string, report domain.ReportSummary) error
	InvalidateReports(ctx context.Context) error
}

type Service struct {
	budgets      domain.BudgetRepository
	expenses     domain.ExpenseRepository
	transactions domain.CategoryTransactions
	cache        ReportCache
	log          *slog.Logger
}

func New(budgets domain.BudgetRepository, expenses domain.ExpenseRepository, transactions domain.CategoryTransactions, cache ReportCache, log *slog.Logger) *Service {
	return &Service{budgets: budgets, expenses: expenses, transactions: transactions, cache: cache, log: log}
}

func (s *Service) SetBudget(ctx context.Context, budget domain.Budget) (domain.Budget, error) {
	budget.Category = strings.TrimSpace(budget.Category)
	if err := budget.Validate(); err != nil {
		return domain.Budget{}, err
	}
	err := s.transactions.WithinCategory(ctx, budget.Category, func(budgets domain.BudgetRepository, _ domain.ExpenseRepository) error {
		return budgets.Upsert(ctx, budget)
	})
	if err != nil {
		return domain.Budget{}, err
	}
	return budget, nil
}

func (s *Service) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	return s.budgets.ListBudgets(ctx)
}

func (s *Service) AddTransaction(ctx context.Context, expense *domain.Transaction) error {
	if expense == nil {
		return &domain.ValidationError{Message: "transaction is required"}
	}
	expense.Category = strings.TrimSpace(expense.Category)
	if err := expense.Validate(); err != nil {
		return err
	}

	var id int64
	err := s.transactions.WithinCategory(ctx, expense.Category, func(budgets domain.BudgetRepository, expenses domain.ExpenseRepository) error {
		budget, found, err := budgets.FindByCategory(ctx, expense.Category)
		if err != nil {
			return err
		}
		if found {
			spent, err := expenses.SumByCategory(ctx, expense.Category)
			if err != nil {
				return err
			}
			allowedBeforePurchase := big.NewInt(int64(budget.Limit - expense.Amount))
			if spent.Cmp(allowedBeforePurchase) > 0 {
				return domain.ErrBudgetExceeded
			}
		}
		id, err = expenses.Insert(ctx, *expense)
		return err
	})
	if err != nil {
		return err
	}

	expense.ID = id
	cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := s.cache.InvalidateReports(cacheCtx); err != nil {
		s.log.Warn("could not invalidate report cache; old entries expire in 30s", "error", err)
	}
	return nil
}

func (s *Service) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	return s.expenses.ListExpenses(ctx)
}
