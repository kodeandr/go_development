package session

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerifierChecksAlgorithmAndClaims(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewVerifier(base64.StdEncoding.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	const owner = "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name, iss, aud, sub string
		ttl                 time.Duration
		method              jwt.SigningMethod
		key                 any
		want                bool
	}{
		{"correct", Issuer, Audience, owner, time.Minute, jwt.SigningMethodEdDSA, priv, true},
		{"expired", Issuer, Audience, owner, -time.Minute, jwt.SigningMethodEdDSA, priv, false},
		{"wrong issuer", "another", Audience, owner, time.Minute, jwt.SigningMethodEdDSA, priv, false},
		{"wrong audience", Issuer, "another", owner, time.Minute, jwt.SigningMethodEdDSA, priv, false},
		{"bad subject", Issuer, Audience, "1", time.Minute, jwt.SigningMethodEdDSA, priv, false},
		{"different algorithm", Issuer, Audience, owner, time.Minute, jwt.SigningMethodHS256, []byte(pub), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := jwt.NewWithClaims(tc.method, jwt.RegisteredClaims{Subject: tc.sub, Issuer: tc.iss,
				Audience: jwt.ClaimStrings{tc.aud}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(tc.ttl))}).SignedString(tc.key)
			if err != nil {
				t.Fatal(err)
			}
			subject, err := verifier.Subject("Bearer " + raw)
			if (err == nil && subject == owner) != tc.want {
				t.Fatalf("subject = %q, %v", subject, err)
			}
		})
	}
}
