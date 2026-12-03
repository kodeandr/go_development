package service

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/kodeandr/go_development/ledger/domain"
)

type importJob struct {
	index       int
	transaction domain.Transaction
}

type importResult struct {
	index int
	err   error
}

func (s *Service) ImportTransactions(ctx context.Context, items []domain.Transaction, workers int) (domain.ImportSummary, error) {
	empty := domain.ImportSummary{Errors: []domain.ImportError{}}
	if err := domain.ValidateImportWorkers(workers); err != nil {
		return empty, err
	}
	if ctx.Err() != nil || len(items) == 0 {
		return empty, ctx.Err()
	}

	workers = min(workers, len(items))
	jobs := make(chan importJob)
	results := make(chan importResult, workers)
	collected := make(chan domain.ImportSummary, 1)
	go func() {
		collected <- collectImportResults(results)
	}()

	var pool sync.WaitGroup
	pool.Add(workers)
	for range workers {
		go func() {
			defer pool.Done()
			s.importWorker(ctx, jobs, results)
		}()
	}

	sendImportJobs(ctx, jobs, items)
	pool.Wait()
	close(results)
	summary := <-collected
	return summary, ctx.Err()
}

func sendImportJobs(ctx context.Context, jobs chan<- importJob, items []domain.Transaction) {
	defer close(jobs)
	for index, transaction := range items {
		select {
		case <-ctx.Done():
			return
		case jobs <- importJob{index: index, transaction: transaction}:
		}
	}
}

func (s *Service) importWorker(ctx context.Context, jobs <-chan importJob, results chan<- importResult) {
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-jobs:
			if !ok || ctx.Err() != nil {
				return
			}
			err := s.AddTransaction(ctx, &job.transaction)
			// A successful commit still counts if the request was canceled after it.
			// The collector drains results until all workers have returned.
			results <- importResult{index: job.index, err: err}
		}
	}
}

func collectImportResults(results <-chan importResult) domain.ImportSummary {
	var accepted, rejected atomic.Int64
	rowErrors := make([]domain.ImportError, 0)
	for result := range results {
		if result.err == nil {
			accepted.Add(1)
			continue
		}
		rejected.Add(1)
		rowErrors = append(rowErrors, domain.ImportError{Index: result.index, Err: result.err})
	}
	sort.Slice(rowErrors, func(i, j int) bool { return rowErrors[i].Index < rowErrors[j].Index })
	return domain.ImportSummary{Accepted: accepted.Load(), Rejected: rejected.Load(), Errors: rowErrors}
}
