package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/kodeandr/go_development/ledger/domain"
)

func TestReportUsesFullMonthlyLimits(t *testing.T) {
	period, _ := domain.ParsePeriod("2026-11-25", "2026-12-08", false)
	report, err := buildReport(period, []domain.Budget{
		{CategoryKey: "транспорт", Category: "Транспорт", Month: "2026-11", Limit: 1000000},
		{CategoryKey: "транспорт", Category: "Транспорт", Month: "2026-12", Limit: 2000000},
		{CategoryKey: "книги", Category: "Книги", Month: "2026-12", Limit: 50000},
		{CategoryKey: "еда", Category: "Еда", Month: "2026-11", Limit: 90000},
	}, []domain.MonthlySpending{
		{CategoryKey: "транспорт", Month: "2026-11", Amount: 150000},
		{CategoryKey: "транспорт", Month: "2026-12", Amount: 450000},
		{CategoryKey: "еда", Month: "2026-12", Amount: 20000},
		{CategoryKey: "кофе", Category: "Кофе", Month: "2026-12", Amount: 30000},
	})
	if err != nil || report.Total != "6500.00" || len(report.Months) != 2 || len(report.Categories) != 4 {
		t.Fatalf("unexpected report: %+v, %v", report, err)
	}
	for _, row := range report.Categories {
		switch row.Category {
		case "Транспорт":
			if *row.UsedPercent != 20 || *row.Remaining != "24000.00" {
				t.Fatalf("unexpected ratio: %+v", row)
			}
		case "Книги":
			if *row.UsedPercent != 0 || row.Spent != "0.00" {
				t.Fatalf("budget-only category: %+v", row)
			}
		case "Еда", "Кофе":
			if row.UsedPercent != nil || row.Remaining != nil {
				t.Fatalf("undefined ratio: %+v", row)
			}
		}
	}
	if got := percentage(274000, 300000); got != 91.33 {
		t.Fatalf("ratio = %v", got)
	}
}

func TestCSVParsesBeforeValidatingAndPreservesRows(t *testing.T) {
	const header = "date,category,amount,description\n"
	ctx := context.Background()
	input := header + "2026-12-01,Транспорт,260.00,\"Билет, метро\"\n2026-12-02,Транспорт,15.001,\n"
	rows, err := readCSV(ctx, []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	checked, err := checkRows(ctx, rows)
	if err != nil || len(checked) != 2 || checked[0].expense.Description != "Билет, метро" ||
		checked[0].err != nil || checked[1].index != 1 || checked[1].err == nil {
		t.Fatalf("unexpected rows: %+v, %v", checked, err)
	}
	if _, err := readCSV(ctx, []byte(input+"2026-12-02,Транспорт,15.00,\"unterminated")); err == nil {
		t.Fatal("invalid file structure accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := checkRows(canceled, rows); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

type versionedStore struct{ Store }

func (versionedStore) Version(context.Context, string) (int64, error) { return 4, nil }
func (versionedStore) ReportSnapshot(context.Context, string, domain.Period) (int64, []domain.Budget, []domain.MonthlySpending, error) {
	return 5, nil, nil, nil
}

type failedWrite struct {
	Cache
	readKey, writeKey string
}

func (c *failedWrite) Get(_ context.Context, key string) (domain.ReportSummary, bool, error) {
	c.readKey = key
	return domain.ReportSummary{}, false, nil
}
func (c *failedWrite) Set(_ context.Context, key string, _ domain.ReportSummary) error {
	c.writeKey = key
	return context.DeadlineExceeded
}

func TestReportUsesSnapshotVersionAndToleratesWriteTimeout(t *testing.T) {
	period, _ := domain.ParsePeriod("2026-12-01", "2026-12-31", false)
	cache := &failedWrite{}
	app := New(versionedStore{}, cache, slog.New(slog.NewTextHandler(io.Discard, nil)))
	report, err := app.Report(t.Context(), "owner", period)
	if err != nil || report.Total != "0.00" {
		t.Fatalf("total=%s error=%v", report.Total, err)
	}
	if cache.readKey != "cashcraft:report:v1:owner:2026-12-01:2026-12-31:4" || cache.writeKey != "cashcraft:report:v1:owner:2026-12-01:2026-12-31:5" {
		t.Fatalf("GET %s, SET %s", cache.readKey, cache.writeKey)
	}
}
