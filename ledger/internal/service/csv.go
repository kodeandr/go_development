package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"unicode/utf8"

	"github.com/kodeandr/go_development/ledger/domain"
)

const MaxCSVBytes = 1 << 20
const maxCSVRows = 1000

var csvHeader = []string{"date", "category", "amount", "description"}

type RowError struct {
	Row int
	Err error
}
type ImportResult struct {
	Read, Added, Replayed, Rejected int
	Errors                          []RowError
}

func readCSV(ctx context.Context, data []byte) ([][]string, error) {
	if len(data) > MaxCSVBytes || !utf8.Valid(data) {
		return nil, &domain.ValidationError{Field: "csv", Message: "CSV must be UTF-8 and at most 1 MiB"}
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	reader.FieldsPerRecord = len(csvHeader)
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, csvHeader) {
		return nil, &domain.ValidationError{Field: "csv", Message: "CSV header must be date,category,amount,description"}
	}
	var rows [][]string
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, &domain.ValidationError{Field: "csv", Message: fmt.Sprintf("invalid CSV structure at data row %d", len(rows)+1)}
		}
		if len(rows) == maxCSVRows {
			return nil, &domain.ValidationError{Field: "csv", Message: "CSV may contain at most 1000 data rows"}
		}
		rows = append(rows, row)
	}
}

type checkedRow struct {
	index   int
	expense domain.Transaction
	err     error
}

func checkRows(ctx context.Context, rows [][]string) ([]checkedRow, error) {
	jobs := make(chan int)
	results := make(chan checkedRow)
	var workers sync.WaitGroup
	workers.Add(min(4, len(rows)))
	for range min(4, len(rows)) {
		go func() {
			defer workers.Done()
			for index := range jobs {
				if ctx.Err() != nil {
					return
				}
				row := rows[index]
				expense, err := domain.NewTransaction(row[1], row[2], row[3], row[0])
				select {
				case results <- checkedRow{index: index, expense: expense, err: err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for index := range rows {
			select {
			case jobs <- index:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		workers.Wait()
		close(results)
	}()
	ordered := make([]checkedRow, len(rows))
	for row := range results {
		ordered[row.index] = row
	}
	return ordered, ctx.Err()
}

func (s *Service) ImportCSV(ctx context.Context, owner, key string, data []byte) (ImportResult, error) {
	result := ImportResult{Errors: []RowError{}}
	if err := domain.ValidateKey(key, true); err != nil {
		return result, err
	}
	rows, err := readCSV(ctx, data)
	if err != nil {
		return result, err
	}
	result.Read = len(rows)
	ordered, err := checkRows(ctx, rows)
	if err != nil {
		return result, err
	}

	digest := sha256.Sum256(data)
	err = s.store.WithOwner(ctx, owner, func(tx OwnerTx) error { return tx.BindImport(ctx, key, digest[:]) })
	if err != nil {
		return result, err
	}

	for _, row := range ordered {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		number := row.index + 1
		if row.err != nil {
			result.Rejected++
			result.Errors = append(result.Errors, RowError{number, row.err})
			continue
		}
		_, replayed, err := s.addExpense(ctx, owner, row.expense, fmt.Sprintf("csv:%s:%d", key, number))
		var exceeded *domain.BudgetExceeded
		switch {
		case errors.As(err, &exceeded):
			result.Rejected++
			result.Errors = append(result.Errors, RowError{number, err})
		case err != nil:
			return result, err
		case replayed:
			result.Replayed++
		default:
			result.Added++
		}
	}
	return result, nil
}

func (s *Service) ExportCSV(ctx context.Context, owner string, period domain.Period) ([]byte, error) {
	expenses, err := s.store.Expenses(ctx, owner, period)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	writer := csv.NewWriter(&out)
	if err := writer.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, expense := range expenses {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := writer.Write([]string{expense.Date, expense.Category, expense.Amount.String(), expense.Description})
		if err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return out.Bytes(), writer.Error()
}
