package domain

import (
	"encoding/json"
	"testing"
)

func TestMoney(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input string
		cents Money
		want  string
	}{
		{"0", 0, "0.00"},
		{"0.1", 10, "0.10"},
		{"0.20", 20, "0.20"},
		{"-0.01", -1, "-0.01"},
		{"12345.67", 1_234_567, "12345.67"},
		{"999999999999.99", MaxAmount, "999999999999.99"},
		{"-92233720368547758.08", Money(-1 << 63), "-92233720368547758.08"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			var amount Money
			if err := json.Unmarshal([]byte(tc.input), &amount); err != nil {
				t.Fatal(err)
			}
			if amount != tc.cents {
				t.Fatalf("got %d cents, want %d", amount, tc.cents)
			}
			encoded, err := json.Marshal(amount)
			if err != nil || string(encoded) != tc.want {
				t.Fatalf("encoded %s, error %v; want %s", encoded, err, tc.want)
			}
		})
	}
	if Money(10)+Money(20) != Money(30) {
		t.Fatal("0.10 + 0.20 must equal 0.30")
	}
}

func TestMoneyRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"", "null", `"12.50"`, "1.001", "1e2", "+1", "-", "1.", ".50", "NaN", "92233720368547758.08"} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseMoney(input); err == nil {
				t.Fatalf("accepted invalid amount %q", input)
			}
		})
	}
}
