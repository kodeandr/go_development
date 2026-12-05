package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrKeyConflict = errors.New("the operation key was already used for different data")

type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return e.Message }
func invalid(field, message string) *ValidationError {
	return &ValidationError{Field: field, Message: message}
}

type BudgetExceeded struct{ Requested, Remaining Money }

func (*BudgetExceeded) Error() string { return "budget exceeded" }

type LimitBelowSpending struct{ Spent Money }

func (e *LimitBelowSpending) Error() string {
	return fmt.Sprintf("limit cannot be below the amount already spent (%s)", e.Spent)
}

type Budget struct {
	Category, CategoryKey, Month string
	Limit                        Money
}

type Transaction struct {
	ID                                       int64
	Category, CategoryKey, Description, Date string
	Amount                                   Money
}

func category(raw string) (string, string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || !validText(name, 100) {
		return "", "", invalid("category", "category must contain 1 to 100 characters")
	}
	return name, strings.ToLower(name), nil
}

func validText(value string, max int) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= max
}

func positive(field, value string) (Money, error) {
	amount, err := ParseMoney(value)
	if err != nil || amount <= 0 || amount > MaxAmount {
		return 0, invalid(field, fmt.Sprintf("%s must be a positive decimal between 0.01 and %s", field, MaxAmount))
	}
	return amount, nil
}

func ParseDate(field, value string) (time.Time, error) {
	date, err := time.Parse(time.DateOnly, value)
	if err != nil || date.Year() < 1 || date.Format(time.DateOnly) != value {
		return time.Time{}, invalid(field, field+" must be a valid date in YYYY-MM-DD")
	}
	return date, nil
}

func ParseMonth(value string) (time.Time, error) {
	date, err := time.Parse("2006-01", value)
	if err != nil || date.Year() < 1 || date.Format("2006-01") != value {
		return time.Time{}, invalid("month", "month must be in YYYY-MM")
	}
	return date, nil
}

func NewBudget(name, month, amount string) (Budget, error) {
	display, key, err := category(name)
	if err != nil {
		return Budget{}, err
	}
	if _, err := ParseMonth(month); err != nil {
		return Budget{}, err
	}
	limit, err := positive("limit", amount)
	if err != nil {
		return Budget{}, err
	}
	return Budget{Category: display, CategoryKey: key, Month: month, Limit: limit}, nil
}

func NewTransaction(name, amount, description, day string) (Transaction, error) {
	display, key, err := category(name)
	if err != nil {
		return Transaction{}, err
	}
	money, err := positive("amount", amount)
	if err != nil {
		return Transaction{}, err
	}
	if _, err := ParseDate("date", day); err != nil {
		return Transaction{}, err
	}
	description = strings.TrimSpace(description)
	if !validText(description, 500) {
		return Transaction{}, invalid("description", "description must contain at most 500 characters")
	}
	return Transaction{Category: display, CategoryKey: key, Description: description, Date: day, Amount: money}, nil
}

func (t Transaction) SamePurchase(other Transaction) bool {
	return t.CategoryKey == other.CategoryKey && t.Description == other.Description &&
		t.Date == other.Date && t.Amount == other.Amount
}

func CheckExpense(limit, spent, purchase Money) error {
	if purchase > limit-spent {
		return &BudgetExceeded{Requested: purchase, Remaining: max(0, limit-spent)}
	}
	return nil
}

func CheckBudget(limit, spent Money) error {
	if limit < spent {
		return &LimitBelowSpending{Spent: spent}
	}
	return nil
}

func ValidateKey(key string, required bool) error {
	if key == "" && !required {
		return nil
	}
	if len(key) < 1 || len(key) > 128 {
		return invalid("Idempotency-Key", "Idempotency-Key must contain 1 to 128 ASCII letters, digits, dots, underscores or hyphens")
	}
	for _, c := range key {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return invalid("Idempotency-Key", "Idempotency-Key contains unsupported characters")
		}
	}
	return nil
}

type Period struct {
	From, To  time.Time
	Specified bool
}

func ParsePeriod(from, to string, optional bool) (Period, error) {
	if optional && from == "" && to == "" {
		return Period{}, nil
	}
	start, err := ParseDate("from", from)
	if err != nil {
		return Period{}, err
	}
	end, err := ParseDate("to", to)
	if err != nil {
		return Period{}, err
	}
	if end.Before(start) {
		return Period{}, invalid("to", "to must be on or after from")
	}
	return Period{From: start, To: end, Specified: true}, nil
}

type CategoryTotal struct {
	Category    string   `json:"category"`
	Spent       string   `json:"spent"`
	Limit       *string  `json:"limit"`
	Remaining   *string  `json:"remaining"`
	UsedPercent *float64 `json:"used_percent"`
}

type ReportSummary struct {
	From       string          `json:"from"`
	To         string          `json:"to"`
	Months     []string        `json:"months"`
	Total      string          `json:"total"`
	Categories []CategoryTotal `json:"categories"`
}

type MonthlySpending struct {
	CategoryKey, Category, Month string
	Amount                       Money
}
