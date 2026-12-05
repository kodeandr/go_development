package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/shared/problem"
	"github.com/kodeandr/go_development/shared/session"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type ledgerStub struct {
	rpc.LedgerClient
	err error
}

func (s ledgerStub) AddExpense(ctx context.Context, req *rpc.AddExpenseRequest, _ ...grpc.CallOption) (*rpc.ExpenseResult, error) {
	headers, ok := metadata.FromOutgoingContext(ctx)
	if !ok || len(headers.Get("authorization")) != 1 || len(headers.Get("x-request-id")) != 1 {
		return nil, status.Error(codes.Unauthenticated, "authorization metadata missing")
	}
	if s.err != nil {
		return nil, s.err
	}
	return &rpc.ExpenseResult{Expense: &rpc.Expense{Id: 23, Amount: req.GetExpense().GetAmount()}}, nil
}

func TestHTTPContract(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := session.NewVerifier(base64.StdEncoding.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := session.NewIssuer(base64.StdEncoding.EncodeToString(priv.Seed()))
	if err != nil {
		t.Fatal(err)
	}
	token, _ := issuer.Issue("0123456789abcdef0123456789abcdef", time.Minute)
	expired, _ := issuer.Issue("0123456789abcdef0123456789abcdef", -time.Minute)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conflict := problem.RPC(&problem.Error{Status: codes.FailedPrecondition, Code: "BUDGET_EXCEEDED",
		Message: "budget exceeded", Requested: "500.00", Remaining: "260.00"})
	for _, tc := range []struct {
		name, path, method, token, body string
		err                             error
		code                            int
		contains                        string
	}{
		{"ping", "/ping", "GET", "", "", nil, 200, "pong"},
		{"unauthorized", "/api/transactions", "POST", "", "", nil, 401, "UNAUTHENTICATED"},
		{"expired", "/api/transactions", "POST", expired, "", nil, 401, "UNAUTHENTICATED"},
		{"success", "/api/transactions", "POST", token, `{"amount":"500.00"}`, nil, 201, `"id":"23"`},
		{"unknown owner field", "/api/transactions", "POST", token, `{"owner_id":"wrong"}`, nil, 400, "INVALID_ARGUMENT"},
		{"reject number amount", "/api/transactions", "POST", token, `{"amount":500}`, nil, 400, "INVALID_ARGUMENT"},
		{"null", "/api/transactions", "POST", token, "null", nil, 400, "INVALID_ARGUMENT"},
		{"budget", "/api/transactions", "POST", token, "{}", conflict, 409, `"remaining":"260.00"`},
		{"forbidden", "/api/transactions", "POST", token, "{}", status.Error(codes.PermissionDenied, "private data"), 403, "FORBIDDEN"},
		{"offline", "/api/transactions", "POST", token, "{}", status.Error(codes.Unavailable, "private data"), 503, "UNAVAILABLE"},
		{"timeout", "/api/transactions", "POST", token, "{}", status.Error(codes.DeadlineExceeded, "private data"), 504, "TIMEOUT"},
		{"internal", "/api/transactions", "POST", token, "{}", status.Error(codes.Internal, "private data"), 500, "INTERNAL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := New(nil, ledgerStub{err: tc.err}, verifier, log, time.Second)
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.contains) || strings.Contains(w.Body.String(), "private data") {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if w.Code >= 400 {
				var body struct {
					RequestID string `json:"request_id"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.RequestID == "" ||
					body.RequestID != w.Header().Get("X-Request-ID") {
					t.Fatalf("bad request id: %s, %v", w.Body, err)
				}
			}
		})
	}
}
