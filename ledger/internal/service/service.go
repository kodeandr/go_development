package service

import (
	"context"
	"log/slog"

	"github.com/kodeandr/go_development/ledger/domain"
)

type OwnerTx interface {
	FindExpense(ctx context.Context, key string) (domain.Transaction, bool, error)
	FindBudget(ctx context.Context, category, month string) (domain.Budget, bool, error)
	Spent(ctx context.Context, category, month string) (domain.Money, error)
	PutBudget(ctx context.Context, budget domain.Budget) error
	InsertExpense(ctx context.Context, expense domain.Transaction, key string) (int64, error)
	AdvanceVersion(ctx context.Context) error
	BindImport(ctx context.Context, key string, digest []byte) error
}

type Store interface {
	WithOwner(ctx context.Context, owner string, apply func(OwnerTx) error) error
	Budgets(ctx context.Context, owner, month string) ([]domain.Budget, error)
	Expenses(ctx context.Context, owner string, period domain.Period) ([]domain.Transaction, error)
	Version(ctx context.Context, owner string) (int64, error)
	ReportSnapshot(ctx context.Context, owner string, period domain.Period) (int64, []domain.Budget, []domain.MonthlySpending, error)
}

type ReportCache interface {
	Get(ctx context.Context, key string) (domain.ReportSummary, bool, error)
	Set(ctx context.Context, key string, value domain.ReportSummary) error
}

type Service struct {
	store Store
	cache ReportCache
	log   *slog.Logger
}

func New(store Store, cache ReportCache, log *slog.Logger) *Service {
	return &Service{store: store, cache: cache, log: log}
}

func (s *Service) SetBudget(ctx context.Context, owner string, budget domain.Budget) (bool, error) {
	var created bool
	err := s.store.WithOwner(ctx, owner, func(tx OwnerTx) error {
		_, exists, err := tx.FindBudget(ctx, budget.CategoryKey, budget.Month)
		if err != nil {
			return err
		}
		spent, err := tx.Spent(ctx, budget.CategoryKey, budget.Month)
		if err != nil {
			return err
		}
		if err := domain.CheckBudget(budget.Limit, spent); err != nil {
			return err
		}
		if err := tx.PutBudget(ctx, budget); err != nil {
			return err
		}
		created = !exists
		return tx.AdvanceVersion(ctx)
	})
	return created, err
}

func (s *Service) AddExpense(ctx context.Context, owner string, expense domain.Transaction, key string) (domain.Transaction, bool, error) {
	if err := domain.ValidateKey(key, false); err != nil {
		return domain.Transaction{}, false, err
	}
	if key != "" {
		key = "expense:" + key
	}
	return s.addExpense(ctx, owner, expense, key)
}

func (s *Service) addExpense(ctx context.Context, owner string, expense domain.Transaction, operationKey string) (domain.Transaction, bool, error) {
	var replayed bool
	err := s.store.WithOwner(ctx, owner, func(tx OwnerTx) error {
		if operationKey != "" {
			record, found, err := tx.FindExpense(ctx, operationKey)
			if err != nil {
				return err
			}
			if found {
				if !record.SamePurchase(expense) {
					return domain.ErrKeyConflict
				}
				expense, replayed = record, true
				return nil
			}
		}
		month := expense.Date[:7]
		budget, hasBudget, err := tx.FindBudget(ctx, expense.CategoryKey, month)
		if err != nil {
			return err
		}
		if hasBudget {
			spent, err := tx.Spent(ctx, expense.CategoryKey, month)
			if err != nil {
				return err
			}
			if err := domain.CheckExpense(budget.Limit, spent, expense.Amount); err != nil {
				return err
			}
		}
		expense.ID, err = tx.InsertExpense(ctx, expense, operationKey)
		if err != nil {
			return err
		}
		return tx.AdvanceVersion(ctx)
	})
	return expense, replayed, err
}

func (s *Service) Budgets(ctx context.Context, owner, month string) ([]domain.Budget, error) {
	if month != "" {
		if _, err := domain.ParseMonth(month); err != nil {
			return nil, err
		}
	}
	return s.store.Budgets(ctx, owner, month)
}

func (s *Service) Expenses(ctx context.Context, owner string, period domain.Period) ([]domain.Transaction, error) {
	return s.store.Expenses(ctx, owner, period)
}
