package ledger

import (
	"context"
	"io"

	"github.com/kodeandr/go_development/ledger/domain"
)

type Service interface {
	SetBudget(context.Context, domain.Budget) (domain.Budget, error)
	ListBudgets(context.Context) ([]domain.Budget, error)
	AddTransaction(context.Context, *domain.Transaction) error
	ImportTransactions(context.Context, []domain.Transaction, int) (domain.ImportSummary, error)
	ListTransactions(context.Context) ([]domain.Transaction, error)
	GetReportSummary(context.Context, string, string) (domain.ReportSummary, error)
	LoadBudgets(context.Context, io.Reader) error
	Ping(context.Context) error
}
