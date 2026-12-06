package ledgerclient

import (
	"context"
	"errors"

	pb "github.com/kodeandr/go_development/gateway/ledger/v1"
	"github.com/kodeandr/go_development/ledger/domain"
	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Client struct {
	rpc    pb.LedgerServiceClient
	health healthpb.HealthClient
}

func New(conn grpc.ClientConnInterface) *Client {
	return &Client{rpc: pb.NewLedgerServiceClient(conn), health: healthpb.NewHealthClient(conn)}
}

func (c *Client) Ping(ctx context.Context) error {
	result, err := c.health.Check(ctx, &healthpb.HealthCheckRequest{Service: pb.LedgerService_ServiceDesc.ServiceName})
	if err != nil {
		return err
	}
	if result.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return errors.New("Ledger is not ready")
	}
	return nil
}

func (c *Client) SetBudget(ctx context.Context, b domain.Budget) (domain.Budget, error) {
	out, err := c.rpc.SetBudget(ctx, &pb.CreateBudgetRequest{Category: b.Category, LimitCents: int64(b.Limit)})
	if err != nil {
		return domain.Budget{}, err
	}
	return budget(out), nil
}

func (c *Client) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	out, err := c.rpc.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, err
	}
	rows := make([]domain.Budget, 0, len(out.GetBudgets()))
	for _, row := range out.GetBudgets() {
		rows = append(rows, budget(row))
	}
	return rows, nil
}

func (c *Client) AddTransaction(ctx context.Context, tx *domain.Transaction) error {
	out, err := c.rpc.AddTransaction(ctx, transactionRequest(*tx))
	if err != nil {
		return err
	}
	*tx = transaction(out)
	return nil
}

func (c *Client) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	out, err := c.rpc.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, err
	}
	rows := make([]domain.Transaction, 0, len(out.GetTransactions()))
	for _, row := range out.GetTransactions() {
		rows = append(rows, transaction(row))
	}
	return rows, nil
}

func (c *Client) GetReportSummary(ctx context.Context, from, to string) (domain.ReportSummary, error) {
	out, err := c.rpc.GetReportSummary(ctx, &pb.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		return domain.ReportSummary{}, err
	}
	report := domain.ReportSummary{
		From: out.GetFrom(), To: out.GetTo(), Total: domain.Money(out.GetTotalCents()),
		ByCategory: make([]domain.CategoryTotal, 0, len(out.GetByCategory())),
	}
	for _, row := range out.GetByCategory() {
		report.ByCategory = append(report.ByCategory, domain.CategoryTotal{
			Category: row.GetCategory(), Amount: domain.Money(row.GetAmountCents()),
		})
	}
	return report, nil
}

func (c *Client) ImportTransactions(ctx context.Context, items []domain.Transaction, workers int) (domain.ImportSummary, error) {
	in := &pb.ImportTransactionsRequest{
		Transactions: make([]*pb.CreateTransactionRequest, 0, len(items)), Workers: int32(workers),
	}
	for _, tx := range items {
		in.Transactions = append(in.Transactions, transactionRequest(tx))
	}
	result, err := c.rpc.ImportTransactions(ctx, in)
	if err != nil {
		return domain.ImportSummary{}, err
	}
	summary := domain.ImportSummary{
		Accepted: result.GetAccepted(), Rejected: result.GetRejected(),
		Errors: make([]domain.ImportError, 0, len(result.GetErrors())),
	}
	for _, row := range result.GetErrors() {
		var rowErr error
		switch row.GetKind() {
		case pb.ImportRowError_KIND_INVALID_TRANSACTION:
			rowErr = &domain.ValidationError{Message: row.GetError()}
		case pb.ImportRowError_KIND_BUDGET_EXCEEDED:
			rowErr = domain.ErrBudgetExceeded
		default:
			rowErr = errors.New("Ledger failed to import transaction")
		}
		summary.Errors = append(summary.Errors, domain.ImportError{Index: int(row.GetIndex()), Err: rowErr})
	}
	return summary, nil
}

func transactionRequest(tx domain.Transaction) *pb.CreateTransactionRequest {
	return &pb.CreateTransactionRequest{
		AmountCents: int64(tx.Amount), Category: tx.Category, Description: tx.Description, Date: tx.Date,
	}
}

func transaction(tx *pb.Transaction) domain.Transaction {
	return domain.Transaction{
		ID: tx.GetId(), Amount: domain.Money(tx.GetAmountCents()), Category: tx.GetCategory(),
		Description: tx.GetDescription(), Date: tx.GetDate(),
	}
}

func budget(b *pb.Budget) domain.Budget {
	return domain.Budget{Category: b.GetCategory(), Limit: domain.Money(b.GetLimitCents())}
}
