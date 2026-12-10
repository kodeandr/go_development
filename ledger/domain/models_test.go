package domain

import (
	"errors"
	"testing"
)

func TestCheckExpense(t *testing.T) {
	for _, tc := range []struct {
		name          string
		spent, amount Money
		wantConflict  bool
	}{
		{"exact balance", 224000, 76000, false},
		{"one kopeck over", 224000, 76001, true},
		{"budget used", 300000, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckExpense(300000, tc.spent, tc.amount)
			var conflict *BudgetExceeded
			if errors.As(err, &conflict) != tc.wantConflict {
				t.Fatalf("got %v", err)
			}
			if conflict != nil && (conflict.Requested != tc.amount || conflict.Remaining != 300000-tc.spent) {
				t.Fatalf("unexpected conflict: %+v", conflict)
			}
		})
	}
}

func TestNewTransaction(t *testing.T) {
	for _, tc := range []struct {
		name, category, amount, date, field string
	}{
		{"normalize", " Транспорт ", "500.00", "2024-02-29", ""},
		{"zero", "Транспорт", "0", "2026-01-01", "amount"},
		{"negative", "Транспорт", "-1.00", "2026-01-01", "amount"},
		{"precision", "Транспорт", "15.001", "2026-01-01", "amount"},
		{"overflow", "Транспорт", "1000000000000.00", "2026-01-01", "amount"},
		{"invalid date", "Транспорт", "1", "2025-02-29", "date"},
		{"missing category", " ", "1", "2026-01-01", "category"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, err := NewTransaction(tc.category, tc.amount, " автобус ", tc.date)
			if tc.field == "" {
				if err != nil || row.CategoryKey != "транспорт" || row.Category != "Транспорт" || row.Description != "автобус" || row.Amount != 50000 {
					t.Fatalf("got %+v, %v", row, err)
				}
				return
			}
			var invalid *ValidationError
			if !errors.As(err, &invalid) || invalid.Field != tc.field {
				t.Fatalf("got %v, expected field %s", err, tc.field)
			}
		})
	}
}

func TestCheckBudgetAndPeriod(t *testing.T) {
	if CheckBudget(223999, 224000) == nil || CheckBudget(224000, 224000) != nil {
		t.Fatal("budget must cover existing expenses")
	}
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{
		{"2026-12-01", "2026-12-01", true},
		{"2026-12-02", "2026-12-01", false},
		{"", "2026-12-01", false},
		{"2026-12-1", "2026-12-01", false},
		{"0001-01-01", "0001-01-01", true},
	} {
		period, err := ParsePeriod(tc.from, tc.to, false)
		if (err == nil && period.Specified) != tc.ok {
			t.Errorf("%q to %q: %v", tc.from, tc.to, err)
		}
	}
}
