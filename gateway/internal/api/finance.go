package api

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/shared/problem"
)

func (h *handler) register(w http.ResponseWriter, r *http.Request) {
	credentials, err := readJSON[rpc.Credentials](w, r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	user, err := h.auth.Register(r.Context(), credentials)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	credentials, err := readJSON[rpc.Credentials](w, r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	token, err := h.auth.Login(r.Context(), credentials)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}{token.GetAccessToken(), "Bearer", token.GetExpiresIn()})
}

func (h *handler) putBudget(w http.ResponseWriter, r *http.Request) {
	budget, err := readJSON[rpc.Budget](w, r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	result, err := h.ledger.PutBudget(r.Context(), budget)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	code := http.StatusOK
	if result.GetCreated() {
		code = http.StatusCreated
	}
	writeJSON(w, code, result.GetBudget())
}

func (h *handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		h.fail(r.Context(), w, problem.Invalid("month", "invalid query"))
		return
	}
	out, err := h.ledger.ListBudgets(r.Context(), &rpc.BudgetFilter{Month: query.Get("month")})
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	items := out.GetItems()
	if items == nil {
		items = []*rpc.Budget{}
	}
	writeJSON(w, http.StatusOK, items)
}

type expenseInput struct {
	Date        string `json:"date"`
	Category    string `json:"category"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
}

type expenseOutput struct {
	ID string `json:"id"`
	expenseInput
}

func expense(e *rpc.Expense) expenseOutput {
	return expenseOutput{ID: strconv.FormatInt(e.GetId(), 10),
		expenseInput: expenseInput{Date: e.GetDate(), Category: e.GetCategory(), Amount: e.GetAmount(), Description: e.GetDescription()}}
}

func operationKey(r *http.Request) (string, error) {
	values := r.Header.Values("Idempotency-Key")
	if len(values) > 1 {
		return "", problem.Invalid("Idempotency-Key", "provide one Idempotency-Key")
	}
	return r.Header.Get("Idempotency-Key"), nil
}

func (h *handler) addExpense(w http.ResponseWriter, r *http.Request) {
	key, err := operationKey(r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	input, err := readJSON[expenseInput](w, r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.ledger.AddExpense(r.Context(), &rpc.AddExpenseRequest{Key: key, Expense: &rpc.Expense{
		Date: input.Date, Category: input.Category, Amount: input.Amount, Description: input.Description}})
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	code := http.StatusCreated
	if out.GetReplayed() {
		code = http.StatusOK
	}
	writeJSON(w, code, expense(out.GetExpense()))
}

func requestPeriod(r *http.Request) (*rpc.Period, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, problem.Invalid("from", "invalid date query")
	}
	return &rpc.Period{From: q.Get("from"), To: q.Get("to")}, nil
}

func (h *handler) listExpenses(w http.ResponseWriter, r *http.Request) {
	period, err := requestPeriod(r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.ledger.ListExpenses(r.Context(), period)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	items := make([]expenseOutput, 0, len(out.GetItems()))
	for _, row := range out.GetItems() {
		items = append(items, expense(row))
	}
	writeJSON(w, http.StatusOK, items)
}

type categoryOutput struct {
	Category    string   `json:"category"`
	Spent       string   `json:"spent"`
	Limit       *string  `json:"limit"`
	Remaining   *string  `json:"remaining"`
	UsedPercent *float64 `json:"used_percent"`
}

func (h *handler) report(w http.ResponseWriter, r *http.Request) {
	period, err := requestPeriod(r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.ledger.Report(r.Context(), period)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	categories := make([]categoryOutput, 0, len(out.GetCategories()))
	for _, row := range out.GetCategories() {
		categories = append(categories, categoryOutput{row.GetCategory(), row.GetSpent(), row.Limit, row.Remaining, row.UsedPercent})
	}
	writeJSON(w, http.StatusOK, struct {
		From       string           `json:"from"`
		To         string           `json:"to"`
		Months     []string         `json:"months"`
		Total      string           `json:"total"`
		Categories []categoryOutput `json:"categories"`
	}{out.GetFrom(), out.GetTo(), out.GetMonths(), out.GetTotal(), categories})
}

func (h *handler) importCSV(w http.ResponseWriter, r *http.Request) {
	if err := ensureMedia(r, "text/csv"); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	key, err := operationKey(r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			err = jsonError(err)
		} else {
			err = problem.Invalid("csv", "failed to read CSV")
		}
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.ledger.ImportCSV(r.Context(), &rpc.ImportRequest{Csv: data, Key: key})
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	rows := out.GetErrors()
	if rows == nil {
		rows = []*rpc.RowError{}
	}
	writeJSON(w, http.StatusOK, struct {
		Read     int32           `json:"read"`
		Added    int32           `json:"added"`
		Replayed int32           `json:"replayed"`
		Rejected int32           `json:"rejected"`
		Errors   []*rpc.RowError `json:"errors"`
	}{out.GetRead(), out.GetAdded(), out.GetReplayed(), out.GetRejected(), rows})
}

func (h *handler) exportCSV(w http.ResponseWriter, r *http.Request) {
	period, err := requestPeriod(r)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.ledger.ExportCSV(r.Context(), period)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	_, _ = w.Write(out.GetData())
}
