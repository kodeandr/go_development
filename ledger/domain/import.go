package domain

const (
	DefaultImportWorkers = 4
	MaxImportWorkers     = 8
)

type ImportError struct {
	Index int
	Err   error
}

type ImportSummary struct {
	Accepted int64
	Rejected int64
	Errors   []ImportError
}

func ValidateImportWorkers(workers int) error {
	if workers < 1 || workers > MaxImportWorkers {
		return invalid("workers must be an integer between 1 and %d", MaxImportWorkers)
	}
	return nil
}
