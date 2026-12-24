package jwt

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const MinSecretLength = 32

var (
	ErrInvalidToken = errors.New("invalid access token")
	ErrWeakSecret   = errors.New("jwt secret must be at least 32 characters")
	ErrEmptyIssuer  = errors.New("jwt issuer is required")
	ErrInvalidTTL   = errors.New("token TTL must be greater than zero")
	ErrEmptySubject = errors.New("user ID is required")
)

type TokenService struct {
	secret          []byte
	issuer          string
	accessTokenTTL  time.Duration
	refreshTokenTTL time.Duration
}

func NewTokenService(
	secret string,
	issuer string,
	accessTTL time.Duration,
	refreshTTL time.Duration,
) (*TokenService, error) {
	issuer = strings.TrimSpace(issuer)

	if len(secret) < MinSecretLength {
		return nil, ErrWeakSecret
	}
	if issuer == "" {
		return nil, ErrEmptyIssuer
	}
	if accessTTL <= 0 || refreshTTL <= 0 {
		return nil, ErrInvalidTTL
	}

	return &TokenService{
		secret:          []byte(secret),
		issuer:          issuer,
		accessTokenTTL:  accessTTL,
		refreshTokenTTL: refreshTTL,
	}, nil
}

func (s *TokenService) GenerateAccessToken(userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", ErrEmptySubject
	}

	jtiBytes := make([]byte, 16)
	if _, err := rand.Read(jtiBytes); err != nil {
		return "", err
	}

	now := time.Now().UTC()

	claims := AccessClaims{
		Type: tokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Subject:   userID,
			ID:        hex.EncodeToString(jtiBytes),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.accessTokenTTL)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	return token.SignedString(s.secret)
}

// ValidateAccessTokenClaims kiểm tra chữ ký, issuer, hạn dùng, loại token và trả về AccessClaims.
func (s *TokenService) ValidateAccessTokenClaims(tokenString string) (*AccessClaims, error) {
	claims := &AccessClaims{}

	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(s.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !token.Valid {
		return nil, errors.Join(ErrInvalidToken, err)
	}

	if claims.Type != tokenTypeAccess {
		return nil, ErrInvalidToken
	}

	if claims.Subject == "" {
		return nil, ErrInvalidToken
	}

	return claims, nil
}

// ValidateAccessToken kiểm tra chữ ký, issuer, hạn dùng, loại token và trả về user ID.
func (s *TokenService) ValidateAccessToken(tokenString string) (string, error) {
	claims, err := s.ValidateAccessTokenClaims(tokenString)
	if err != nil {
		return "", err
	}

	return claims.Subject, nil
}

func (s *TokenService) GenerateRefreshToken() (string, error) {
	randomBytes := make([]byte, 32)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(randomBytes), nil
}

func (s *TokenService) HashRefreshToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func (s *TokenService) AccessTokenTTL() time.Duration {
	return s.accessTokenTTL
}

func (s *TokenService) RefreshTokenTTL() time.Duration {
	return s.refreshTokenTTL
}
