package grpcapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/ledger/domain"
	"github.com/kodeandr/go_development/ledger/internal/service"
	"github.com/kodeandr/go_development/shared/problem"
	"github.com/kodeandr/go_development/shared/session"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type Server struct {
	rpc.UnimplementedLedgerServer
	app *service.Service
}

func New(app *service.Service) *Server { return &Server{app: app} }

func Authenticate(verifier *session.Verifier, log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		owner, err := verifier.Subject(session.Authorization(ctx))
		if err != nil {
			return nil, problem.RPC(err)
		}
		result, err := next(session.WithOwner(ctx, owner), req)
		rpcErr := problem.RPC(translate(err))
		if err != nil {
			level := slog.LevelInfo
			if status.Code(rpcErr) == codes.Internal {
				level = slog.LevelError
			}
			id := metadata.ValueFromIncomingContext(ctx, "x-request-id")
			log.Log(ctx, level, "ledger request failed", "method", info.FullMethod, "request_id", id, "code", status.Code(rpcErr), "error", err)
		}
		return result, rpcErr
	}
}

func translate(err error) error {
	var validation *domain.ValidationError
	var exceeded *domain.BudgetExceeded
	var lowLimit *domain.LimitBelowSpending
	switch {
	case errors.As(err, &validation):
		return problem.Invalid(validation.Field, validation.Message)
	case errors.As(err, &exceeded):
		return &problem.Error{Status: codes.FailedPrecondition, Code: "BUDGET_EXCEEDED", Message: err.Error(),
			Requested: exceeded.Requested.String(), Remaining: exceeded.Remaining.String()}
	case errors.As(err, &lowLimit):
		return &problem.Error{Status: codes.FailedPrecondition, Code: "BUDGET_BELOW_SPENT", Message: err.Error(), Field: "limit"}
	case errors.Is(err, domain.ErrKeyConflict):
		return &problem.Error{Status: codes.AlreadyExists, Code: "IDEMPOTENCY_CONFLICT", Message: err.Error()}
	default:
		return err
	}
}

func (s *Server) PutBudget(ctx context.Context, input *rpc.Budget) (*rpc.BudgetResult, error) {
	budget, err := domain.NewBudget(input.GetCategory(), input.GetMonth(), input.GetLimit())
	if err != nil {
		return nil, err
	}
	created, err := s.app.SetBudget(ctx, session.Owner(ctx), budget)
	if err != nil {
		return nil, err
	}
	return &rpc.BudgetResult{Budget: budgetMessage(budget), Created: created}, nil
}

func (s *Server) ListBudgets(ctx context.Context, input *rpc.BudgetFilter) (*rpc.Budgets, error) {
	budgets, err := s.app.Budgets(ctx, session.Owner(ctx), input.GetMonth())
	if err != nil {
		return nil, err
	}
	out := &rpc.Budgets{}
	for _, budget := range budgets {
		out.Items = append(out.Items, budgetMessage(budget))
	}
	return out, nil
}

func budgetMessage(b domain.Budget) *rpc.Budget {
	return &rpc.Budget{Category: b.Category, Month: b.Month, Limit: b.Limit.String()}
}

func (s *Server) AddExpense(ctx context.Context, input *rpc.AddExpenseRequest) (*rpc.ExpenseResult, error) {
	row := input.GetExpense()
	expense, err := domain.NewTransaction(row.GetCategory(), row.GetAmount(), row.GetDescription(), row.GetDate())
	if err != nil {
		return nil, err
	}
	stored, replayed, err := s.app.AddExpense(ctx, session.Owner(ctx), expense, input.GetKey())
	if err != nil {
		return nil, err
	}
	return &rpc.ExpenseResult{Expense: expenseMessage(stored), Replayed: replayed}, nil
}

func expenseMessage(e domain.Transaction) *rpc.Expense {
	return &rpc.Expense{Id: e.ID, Category: e.Category, Date: e.Date, Amount: e.Amount.String(), Description: e.Description}
}

func (s *Server) ListExpenses(ctx context.Context, input *rpc.Period) (*rpc.Expenses, error) {
	period, err := domain.ParsePeriod(input.GetFrom(), input.GetTo(), true)
	if err != nil {
		return nil, err
	}
	expenses, err := s.app.Expenses(ctx, session.Owner(ctx), period)
	if err != nil {
		return nil, err
	}
	out := &rpc.Expenses{}
	for _, expense := range expenses {
		out.Items = append(out.Items, expenseMessage(expense))
	}
	return out, nil
}

func (s *Server) Report(ctx context.Context, input *rpc.Period) (*rpc.Summary, error) {
	period, err := domain.ParsePeriod(input.GetFrom(), input.GetTo(), false)
	if err != nil {
		return nil, err
	}
	report, err := s.app.Report(ctx, session.Owner(ctx), period)
	if err != nil {
		return nil, err
	}
	out := &rpc.Summary{From: report.From, To: report.To, Months: report.Months, Total: report.Total}
	for _, category := range report.Categories {
		out.Categories = append(out.Categories, &rpc.CategoryTotal{Category: category.Category, Spent: category.Spent,
			Limit: category.Limit, Remaining: category.Remaining, UsedPercent: category.UsedPercent})
	}
	return out, nil
}

func (s *Server) ImportCSV(ctx context.Context, input *rpc.ImportRequest) (*rpc.ImportResult, error) {
	result, err := s.app.ImportCSV(ctx, session.Owner(ctx), input.GetKey(), input.GetCsv())
	if err != nil {
		return nil, err
	}
	out := &rpc.ImportResult{Read: int32(result.Read), Added: int32(result.Added),
		Replayed: int32(result.Replayed), Rejected: int32(result.Rejected)}
	for _, row := range result.Errors {
		if p, ok := problem.From(translate(row.Err)); ok {
			out.Errors = append(out.Errors, &rpc.RowError{Row: int32(row.Row), Error: p.Detail()})
		}
	}
	return out, nil
}

func (s *Server) ExportCSV(ctx context.Context, input *rpc.Period) (*rpc.CSV, error) {
	period, err := domain.ParsePeriod(input.GetFrom(), input.GetTo(), true)
	if err != nil {
		return nil, err
	}
	data, err := s.app.ExportCSV(ctx, session.Owner(ctx), period)
	if err != nil {
		return nil, err
	}
	return &rpc.CSV{Data: data}, nil
}
