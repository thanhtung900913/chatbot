package jwt

import "github.com/golang-jwt/jwt/v5"

const tokenTypeAccess = "access"

// AccessClaims defines the JWT claims carried by access tokens.
type AccessClaims struct {
	Type string `json:"type"`
	jwt.RegisteredClaims
}
