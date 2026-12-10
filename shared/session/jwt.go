package session

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/kodeandr/go_development/shared/problem"
	"google.golang.org/grpc/metadata"
)

const (
	Issuer   = "cashcraft-auth"
	Audience = "cashcraft-api"
)

type IssuerKey struct{ private ed25519.PrivateKey }
type Verifier struct {
	public ed25519.PublicKey
	parser *jwt.Parser
}

func NewIssuer(seed string) (*IssuerKey, error) {
	raw, err := base64.StdEncoding.DecodeString(seed)
	if err != nil || len(raw) != ed25519.SeedSize {
		return nil, fmt.Errorf("JWT_PRIVATE_KEY must contain a base64 Ed25519 seed")
	}
	return &IssuerKey{private: ed25519.NewKeyFromSeed(raw)}, nil
}

func NewVerifier(key string) (*Verifier, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("JWT_PUBLIC_KEY must contain a base64 Ed25519 public key")
	}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithExpirationRequired(), jwt.WithIssuer(Issuer), jwt.WithAudience(Audience))
	return &Verifier{public: ed25519.PublicKey(raw), parser: parser}, nil
}

func (i *IssuerKey) Issue(owner string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.RegisteredClaims{
		Subject: owner, Issuer: Issuer, Audience: jwt.ClaimStrings{Audience},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	})
	return token.SignedString(i.private)
}

func (v *Verifier) Subject(header string) (string, error) {
	scheme, raw, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(raw) > 2048 {
		return "", problem.Unauthorized()
	}
	var claims jwt.RegisteredClaims
	token, err := v.parser.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) {
		return v.public, nil
	})
	id, idErr := hex.DecodeString(claims.Subject)
	if err != nil || !token.Valid || idErr != nil || len(id) != 16 || strings.ToLower(claims.Subject) != claims.Subject {
		return "", problem.Unauthorized()
	}
	return claims.Subject, nil
}

type ownerKey struct{}

func WithOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

func Owner(ctx context.Context) string {
	value, _ := ctx.Value(ownerKey{}).(string)
	return value
}

func Authorization(ctx context.Context) string {
	headers := metadata.ValueFromIncomingContext(ctx, "authorization")
	if len(headers) != 1 {
		return ""
	}
	return headers[0]
}
