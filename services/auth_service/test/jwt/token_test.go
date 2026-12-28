package jwt_test

import (
	"errors"
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"

	"auth_service/pkg/jwt"
)

const (
	testSecret = "0123456789abcdef0123456789abcdef"
	testIssuer = "test-backend"
)

func newTestTokenService(t *testing.T) *jwt.TokenService {
	t.Helper()

	svc, err := jwt.NewTokenService(testSecret, testIssuer, 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewTokenService returned unexpected error: %v", err)
	}
	return svc
}

func signCustomToken(t *testing.T, claims jwtlib.Claims, method jwtlib.SigningMethod, key any) string {
	t.Helper()

	token := jwtlib.NewWithClaims(method, claims)
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("SignedString failed: %v", err)
	}
	return signed
}

func TestNewTokenServiceValidation(t *testing.T) {
	tests := []struct {
		name       string
		secret     string
		issuer     string
		accessTTL  time.Duration
		refreshTTL time.Duration
		wantErr    error
	}{
		{
			name:       "valid",
			secret:     testSecret,
			issuer:     testIssuer,
			accessTTL:  time.Minute,
			refreshTTL: time.Hour,
			wantErr:    nil,
		},
		{
			name:       "short secret",
			secret:     "too-short",
			issuer:     testIssuer,
			accessTTL:  time.Minute,
			refreshTTL: time.Hour,
			wantErr:    jwt.ErrWeakSecret,
		},
		{
			name:       "empty issuer",
			secret:     testSecret,
			issuer:     "   ",
			accessTTL:  time.Minute,
			refreshTTL: time.Hour,
			wantErr:    jwt.ErrEmptyIssuer,
		},
		{
			name:       "zero access TTL",
			secret:     testSecret,
			issuer:     testIssuer,
			accessTTL:  0,
			refreshTTL: time.Hour,
			wantErr:    jwt.ErrInvalidTTL,
		},
		{
			name:       "negative refresh TTL",
			secret:     testSecret,
			issuer:     testIssuer,
			accessTTL:  time.Minute,
			refreshTTL: -time.Second,
			wantErr:    jwt.ErrInvalidTTL,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, err := jwt.NewTokenService(tc.secret, tc.issuer, tc.accessTTL, tc.refreshTTL)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got err %v, want %v", err, tc.wantErr)
				}
				if svc != nil {
					t.Fatalf("expected nil service on error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if svc == nil {
				t.Fatalf("expected non-nil service")
			}
		})
	}
}

func TestGenerateAndValidateAccessToken(t *testing.T) {
	svc := newTestTokenService(t)

	tokenStr, err := svc.GenerateAccessToken("user-123")
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}

	userID, err := svc.ValidateAccessToken(tokenStr)
	if err != nil {
		t.Fatalf("ValidateAccessToken failed: %v", err)
	}
	if userID != "user-123" {
		t.Fatalf("got userID %q, want %q", userID, "user-123")
	}

	// Verify expected claims are present.
	parsed := &jwt.AccessClaims{}
	if _, err := jwtlib.ParseWithClaims(tokenStr, parsed, func(*jwtlib.Token) (any, error) {
		return []byte(testSecret), nil
	}); err != nil {
		t.Fatalf("parse claims failed: %v", err)
	}
	if parsed.Issuer != testIssuer {
		t.Fatalf("got iss %q, want %q", parsed.Issuer, testIssuer)
	}
	if parsed.Type != "access" {
		t.Fatalf("got type %q, want %q", parsed.Type, "access")
	}
	if parsed.ID == "" {
		t.Fatalf("expected non-empty jti")
	}
	if parsed.NotBefore == nil || parsed.IssuedAt == nil || parsed.ExpiresAt == nil {
		t.Fatalf("expected nbf, iat, and exp to be set")
	}
}

func TestGenerateAccessTokenEmptyUserID(t *testing.T) {
	svc := newTestTokenService(t)

	if _, err := svc.GenerateAccessToken("   "); !errors.Is(err, jwt.ErrEmptySubject) {
		t.Fatalf("got err %v, want %v", err, jwt.ErrEmptySubject)
	}
}

func TestGenerateAccessTokenUniqueJTI(t *testing.T) {
	svc := newTestTokenService(t)

	t1, err := svc.GenerateAccessToken("user-123")
	if err != nil {
		t.Fatalf("first GenerateAccessToken failed: %v", err)
	}
	t2, err := svc.GenerateAccessToken("user-123")
	if err != nil {
		t.Fatalf("second GenerateAccessToken failed: %v", err)
	}
	if t1 == t2 {
		t.Fatalf("expected distinct tokens with unique jti")
	}
}

func TestValidateAccessTokenRejectsInvalidTokens(t *testing.T) {
	svc := newTestTokenService(t)
	now := time.Now().UTC()

	validBase := func() jwt.AccessClaims {
		return jwt.AccessClaims{
			Type: "access",
			RegisteredClaims: jwtlib.RegisteredClaims{
				Issuer:    testIssuer,
				Subject:   "user-123",
				IssuedAt:  jwtlib.NewNumericDate(now),
				NotBefore: jwtlib.NewNumericDate(now),
				ExpiresAt: jwtlib.NewNumericDate(now.Add(15 * time.Minute)),
			},
		}
	}

	expired := validBase()
	expired.IssuedAt = jwtlib.NewNumericDate(now.Add(-2 * time.Hour))
	expired.NotBefore = jwtlib.NewNumericDate(now.Add(-2 * time.Hour))
	expired.ExpiresAt = jwtlib.NewNumericDate(now.Add(-time.Hour))

	wrongIssuer := validBase()
	wrongIssuer.Issuer = "other-service"

	wrongType := validBase()
	wrongType.Type = "refresh"

	missingSubject := validBase()
	missingSubject.Subject = ""

	missingExp := validBase()
	missingExp.ExpiresAt = nil

	futureIAT := validBase()
	futureIAT.IssuedAt = jwtlib.NewNumericDate(now.Add(10 * time.Minute))

	notYetValid := validBase()
	notYetValid.NotBefore = jwtlib.NewNumericDate(now.Add(10 * time.Minute))

	tests := []struct {
		name  string
		token string
	}{
		{name: "empty", token: ""},
		{name: "malformed", token: "not-a-jwt"},
		{name: "wrong secret", token: signCustomToken(t, validBase(), jwtlib.SigningMethodHS256, []byte("abcdef0123456789abcdef0123456789"))},
		{name: "wrong method hs384", token: signCustomToken(t, validBase(), jwtlib.SigningMethodHS384, []byte(testSecret))},
		{name: "alg none", token: signCustomToken(t, validBase(), jwtlib.SigningMethodNone, jwtlib.UnsafeAllowNoneSignatureType)},
		{name: "expired", token: signCustomToken(t, expired, jwtlib.SigningMethodHS256, []byte(testSecret))},
		{name: "wrong issuer", token: signCustomToken(t, wrongIssuer, jwtlib.SigningMethodHS256, []byte(testSecret))},
		{name: "wrong type", token: signCustomToken(t, wrongType, jwtlib.SigningMethodHS256, []byte(testSecret))},
		{name: "missing subject", token: signCustomToken(t, missingSubject, jwtlib.SigningMethodHS256, []byte(testSecret))},
		{name: "missing exp", token: signCustomToken(t, missingExp, jwtlib.SigningMethodHS256, []byte(testSecret))},
		{name: "future iat", token: signCustomToken(t, futureIAT, jwtlib.SigningMethodHS256, []byte(testSecret))},
		{name: "future nbf", token: signCustomToken(t, notYetValid, jwtlib.SigningMethodHS256, []byte(testSecret))},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.ValidateAccessToken(tc.token); !errors.Is(err, jwt.ErrInvalidToken) {
				t.Fatalf("got err %v, want errors.Is(ErrInvalidToken)", err)
			}
		})
	}
}

func TestRefreshTokenGenerationAndHashing(t *testing.T) {
	svc := newTestTokenService(t)

	tok1, err := svc.GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken failed: %v", err)
	}
	tok2, err := svc.GenerateRefreshToken()
	if err != nil {
		t.Fatalf("second GenerateRefreshToken failed: %v", err)
	}
	if tok1 == "" || tok1 == tok2 {
		t.Fatalf("expected non-empty unique refresh tokens")
	}

	h1 := svc.HashRefreshToken(tok1)
	h2 := svc.HashRefreshToken(tok1)
	if len(h1) != 64 || h1 != h2 {
		t.Fatalf("expected deterministic 64-char sha256 hex hash, got %q", h1)
	}
	if h1 == svc.HashRefreshToken(tok2) {
		t.Fatalf("expected distinct hashes for distinct tokens")
	}
}
