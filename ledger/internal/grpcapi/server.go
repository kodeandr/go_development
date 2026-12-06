package grpcapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/kodeandr/go_development/ledger"
	"github.com/kodeandr/go_development/ledger/domain"
	pb "github.com/kodeandr/go_development/ledger/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type server struct {
	pb.UnimplementedLedgerServiceServer
	healthpb.UnimplementedHealthServer
	service ledger.Service
	logger  *slog.Logger
}

func New(service ledger.Service, logger *slog.Logger) *grpc.Server {
	rpc := grpc.NewServer()
	handler := &server{service: service, logger: logger}
	pb.RegisterLedgerServiceServer(rpc, handler)
	healthpb.RegisterHealthServer(rpc, handler)
	return rpc
}

func (s *server) AddTransaction(ctx context.Context, input *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	tx := transaction(input)
	if err := s.service.AddTransaction(ctx, &tx); err != nil {
		return nil, rpcError(ctx, s.logger, err)
	}
	return transactionMessage(tx), nil
}

func (s *server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	transactions, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(ctx, s.logger, err)
	}
	out := &pb.ListTransactionsResponse{Transactions: make([]*pb.Transaction, 0, len(transactions))}
	for _, tx := range transactions {
		out.Transactions = append(out.Transactions, transactionMessage(tx))
	}
	return out, nil
}

func (s *server) SetBudget(ctx context.Context, input *pb.CreateBudgetRequest) (*pb.Budget, error) {
	budget, err := s.service.SetBudget(ctx, domain.Budget{
		Category: input.GetCategory(), Limit: domain.Money(input.GetLimitCents()),
	})
	if err != nil {
		return nil, rpcError(ctx, s.logger, err)
	}
	return budgetMessage(budget), nil
}

func (s *server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(ctx, s.logger, err)
	}
	out := &pb.ListBudgetsResponse{Budgets: make([]*pb.Budget, 0, len(budgets))}
	for _, budget := range budgets {
		out.Budgets = append(out.Budgets, budgetMessage(budget))
	}
	return out, nil
}

func (s *server) GetReportSummary(ctx context.Context, input *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	report, err := s.service.GetReportSummary(ctx, input.GetFrom(), input.GetTo())
	if err != nil {
		return nil, rpcError(ctx, s.logger, err)
	}
	out := &pb.ReportSummaryResponse{
		From: report.From, To: report.To, TotalCents: int64(report.Total),
		ByCategory: make([]*pb.CategoryTotal, 0, len(report.ByCategory)),
	}
	for _, row := range report.ByCategory {
		out.ByCategory = append(out.ByCategory, &pb.CategoryTotal{Category: row.Category, AmountCents: int64(row.Amount)})
	}
	return out, nil
}

func (s *server) ImportTransactions(ctx context.Context, input *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error) {
	items := make([]domain.Transaction, 0, len(input.GetTransactions()))
	for _, tx := range input.GetTransactions() {
		items = append(items, transaction(tx))
	}
	summary, err := s.service.ImportTransactions(ctx, items, int(input.GetWorkers()))
	if err != nil {
		if ctx.Err() != nil {
			s.logger.InfoContext(ctx, "bulk import canceled", "accepted", summary.Accepted, "rejected", summary.Rejected)
		}
		return nil, rpcError(ctx, s.logger, err)
	}
	out := &pb.ImportTransactionsResponse{
		Accepted: summary.Accepted, Rejected: summary.Rejected,
		Errors: make([]*pb.ImportRowError, 0, len(summary.Errors)),
	}
	for _, row := range summary.Errors {
		failure := status.Convert(rpcError(ctx, s.logger.With("row_index", row.Index), row.Err))
		kind := pb.ImportRowError_KIND_INTERNAL
		switch failure.Code() {
		case codes.InvalidArgument:
			kind = pb.ImportRowError_KIND_INVALID_TRANSACTION
		case codes.FailedPrecondition:
			kind = pb.ImportRowError_KIND_BUDGET_EXCEEDED
		}
		out.Errors = append(out.Errors, &pb.ImportRowError{
			Index: int32(row.Index), Error: failure.Message(), Kind: kind,
		})
	}
	return out, nil
}

func (s *server) Check(ctx context.Context, input *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	if service := input.GetService(); service != "" && service != pb.LedgerService_ServiceDesc.ServiceName {
		return nil, status.Error(codes.NotFound, "unknown service")
	}
	if err := s.service.Ping(ctx); err != nil {
		s.logger.WarnContext(ctx, "readiness check failed", "error", err)
		return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_NOT_SERVING}, nil
	}
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

func transaction(input *pb.CreateTransactionRequest) domain.Transaction {
	return domain.Transaction{
		Amount: domain.Money(input.GetAmountCents()), Category: input.GetCategory(),
		Description: input.GetDescription(), Date: input.GetDate(),
	}
}

func transactionMessage(tx domain.Transaction) *pb.Transaction {
	return &pb.Transaction{
		Id: tx.ID, AmountCents: int64(tx.Amount), Category: tx.Category,
		Description: tx.Description, Date: tx.Date,
	}
}

func budgetMessage(b domain.Budget) *pb.Budget {
	return &pb.Budget{Category: b.Category, LimitCents: int64(b.Limit)}
}

func rpcError(ctx context.Context, logger *slog.Logger, err error) error {
	var validation *domain.ValidationError
	switch {
	case ctx.Err() != nil:
		return status.FromContextError(ctx.Err()).Err()
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.FromContextError(err).Err()
	case errors.As(err, &validation):
		return status.Error(codes.InvalidArgument, validation.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, domain.ErrBudgetExceeded.Error())
	default:
		logger.ErrorContext(ctx, "Ledger operation failed", "error", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
