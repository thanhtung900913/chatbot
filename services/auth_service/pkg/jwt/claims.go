package jwt

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const tokenTypeAccess = "access"

// AccessClaims defines the JWT claims carried by access tokens.
type AccessClaims struct {
	Type string `json:"type"`
	jwt.RegisteredClaims
}

// RefreshClaims defines the JWT claims carried by refresh tokens.
type RefreshClaims struct {
	Type string `json:"type"`
	jwt.RegisteredClaims
}

func NewAccessClaims(issuer string, audience []string, subject string, duration time.Duration) *AccessClaims {
	now := time.Now()
	return &AccessClaims{
		Type: tokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Audience:  jwt.ClaimStrings(audience),
			Subject:   subject,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(duration)),
		},
	}
}