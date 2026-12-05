package accounts

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/kodeandr/go_development/api/rpc"
	"github.com/kodeandr/go_development/shared/problem"
	"github.com/kodeandr/go_development/shared/session"
	"golang.org/x/crypto/argon2"
	"google.golang.org/grpc/codes"
)

var ErrRegistered = errors.New("email is already registered")

type Record struct {
	ID         string
	Hash, Salt []byte
}

type Store interface {
	Create(context.Context, string, string, []byte, []byte) error
	Find(context.Context, string) (Record, bool, error)
}

type Server struct {
	rpc.UnimplementedAuthServer
	store     Store
	issuer    *session.IssuerKey
	ttl       time.Duration
	hashSlots chan struct{}
	log       *slog.Logger
}

func New(store Store, issuer *session.IssuerKey, ttl time.Duration, log *slog.Logger) *Server {
	return &Server{store: store, issuer: issuer, ttl: ttl, hashSlots: make(chan struct{}, 4), log: log}
}

func (s *Server) Register(ctx context.Context, request *rpc.Credentials) (*rpc.User, error) {
	email := strings.ToLower(strings.TrimSpace(request.GetEmail()))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return nil, problem.RPC(problem.Invalid("email", "email must be a valid address"))
	}
	password := request.GetPassword()
	if len(password) < 12 || len(password) > 128 {
		return nil, problem.RPC(problem.Invalid("password", "password must contain 12 to 128 bytes"))
	}
	salt, id := make([]byte, 16), make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, s.internal(ctx, err)
	}
	if _, err := rand.Read(id); err != nil {
		return nil, s.internal(ctx, err)
	}
	hash, err := s.hash(ctx, password, salt)
	if err != nil {
		return nil, s.internal(ctx, err)
	}
	owner := hex.EncodeToString(id)
	err = s.store.Create(ctx, owner, email, hash, salt)
	if errors.Is(err, ErrRegistered) {
		return nil, problem.RPC(&problem.Error{Status: codes.AlreadyExists, Code: "ACCOUNT_EXISTS", Message: ErrRegistered.Error()})
	}
	if err != nil {
		return nil, s.internal(ctx, err)
	}
	return &rpc.User{Id: owner, Email: email}, nil
}

func (s *Server) Login(ctx context.Context, request *rpc.Credentials) (*rpc.Token, error) {
	email := strings.ToLower(strings.TrimSpace(request.GetEmail()))
	password := request.GetPassword()
	if len(password) < 12 || len(password) > 128 || len(email) > 254 {
		return nil, problem.RPC(problem.Unauthorized())
	}
	record, found, err := s.store.Find(ctx, email)
	if err != nil {
		return nil, s.internal(ctx, err)
	}
	if !found {
		record.Salt, record.Hash = make([]byte, 16), make([]byte, 32)
	}
	actual, err := s.hash(ctx, password, record.Salt)
	if err != nil {
		return nil, s.internal(ctx, err)
	}
	if subtle.ConstantTimeCompare(actual, record.Hash) != 1 || !found {
		return nil, problem.RPC(problem.Unauthorized())
	}
	token, err := s.issuer.Issue(record.ID, s.ttl)
	if err != nil {
		return nil, s.internal(ctx, err)
	}
	return &rpc.Token{AccessToken: token, ExpiresIn: int64(s.ttl / time.Second)}, nil
}

func (s *Server) hash(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, 32)
	return result, ctx.Err()
}

func (s *Server) internal(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return problem.RPC(ctx.Err())
	}
	s.log.Error("account operation failed", "error", err)
	return problem.RPC(err)
}
