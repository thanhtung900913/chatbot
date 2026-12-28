package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"auth_service/internal/middleware"
	"auth_service/internal/platform/response"
	"auth_service/pkg/jwt"
)

type fakeBlacklist struct {
	blocked map[string]bool
	err     error
}

func (f *fakeBlacklist) IsBlacklisted(_ context.Context, jti string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.blocked[jti], nil
}

func newTestMiddleware(t *testing.T) (*middleware.AuthMiddleware, *jwt.TokenService) {
	t.Helper()

	svc, err := jwt.NewTokenService("0123456789abcdef0123456789abcdef", "test-backend", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewTokenService failed: %v", err)
	}
	return middleware.NewAuthMiddleware(svc, nil), svc
}

func TestRequireAuthValidToken(t *testing.T) {
	mw, svc := newTestMiddleware(t)

	token, err := svc.GenerateAccessToken("user-42")
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}

	for _, header := range []string{"Bearer " + token, "bearer " + token} {
		t.Run(header[:6], func(t *testing.T) {
			var gotUserID string
			var called bool

			handler := mw.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				id, ok := middleware.UserIDFromContext(r.Context())
				if !ok {
					t.Fatalf("expected user ID in context")
				}
				gotUserID = id
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			req.Header.Set("Authorization", header)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if !called {
				t.Fatalf("expected next handler to be called")
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("got status %d, want 200", rec.Code)
			}
			if gotUserID != "user-42" {
				t.Fatalf("got userID %q, want %q", gotUserID, "user-42")
			}
		})
	}
}

func TestRequireAuthRejectsInvalidHeaders(t *testing.T) {
	mw, svc := newTestMiddleware(t)

	validToken, err := svc.GenerateAccessToken("user-42")
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}

	tests := []struct {
		name   string
		header string
	}{
		{name: "missing header", header: ""},
		{name: "wrong scheme", header: "Basic " + validToken},
		{name: "missing token", header: "Bearer   "},
		{name: "extra part", header: "Bearer " + validToken + " extra"},
		{name: "invalid token", header: "Bearer invalid.jwt.token"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			handler := mw.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if called {
				t.Fatalf("expected next handler not to be called")
			}
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("got status %d, want 401", rec.Code)
			}
			if rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("expected WWW-Authenticate: Bearer header")
			}
			if rec.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("got Content-Type %q, want application/json", rec.Header().Get("Content-Type"))
			}

			var body response.Response
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("expected JSON error body, got %q: %v", rec.Body.String(), err)
			}
			if body.Success || body.Message != "unauthorized" || body.Data != nil {
				t.Fatalf("got envelope %+v, want success=false message=%q data=nil", body, "unauthorized")
			}
		})
	}
}

func TestUserIDFromContextMissingOrCollidingKey(t *testing.T) {
	if _, ok := middleware.UserIDFromContext(context.Background()); ok {
		t.Fatalf("expected false for missing user ID")
	}

	// Plain string key must not collide with the unexported contextKey.
	type plainKey string
	for _, ctx := range []context.Context{
		context.WithValue(context.Background(), "userID", "spoofed"),
		context.WithValue(context.Background(), plainKey("userID"), "spoofed"),
	} {
		if _, ok := middleware.UserIDFromContext(ctx); ok {
			t.Fatalf("expected false for non-package context key")
		}
	}
}

func TestRequireAuthBlacklist(t *testing.T) {
	svc, err := jwt.NewTokenService("0123456789abcdef0123456789abcdef", "test-backend", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewTokenService failed: %v", err)
	}

	token, err := svc.GenerateAccessToken("user-42")
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}
	claims, err := svc.ValidateAccessTokenClaims(token)
	if err != nil {
		t.Fatalf("ValidateAccessTokenClaims failed: %v", err)
	}

	t.Run("rejects blacklisted token", func(t *testing.T) {
		bl := &fakeBlacklist{blocked: map[string]bool{claims.ID: true}}
		mw := middleware.NewAuthMiddleware(svc, bl)

		called := false
		handler := mw.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if called || rec.Code != http.StatusUnauthorized {
			t.Fatalf("got called=%v status=%d, want false and 401", called, rec.Code)
		}
	})

	t.Run("fails closed on blacklist error", func(t *testing.T) {
		bl := &fakeBlacklist{err: errors.New("redis down")}
		mw := middleware.NewAuthMiddleware(svc, bl)

		called := false
		handler := mw.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if called || rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("got called=%v status=%d, want false and 503", called, rec.Code)
		}
	})
}
