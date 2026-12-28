package middleware

import (
	"context"
	"net/http"
	"strings"

	"chat-service/internal/platform/response"
	"chat-service/pkg/jwt"
)

type contextKey string

const userIDKey contextKey = "userID"

type TokenBlacklist interface {
	IsBlacklisted(ctx context.Context, jti string) (bool, error)
}

type AuthMiddleware struct {
	blacklist TokenBlacklist
}

func NewAuthMiddleware(blacklist TokenBlacklist) *AuthMiddleware {
	return &AuthMiddleware{
		blacklist: blacklist,
	}
}

func (m *AuthMiddleware) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := ExtractBearerToken(r.Header.Get("Authorization"))
		if !ok {
			unauthorized(w)
			return
		}

		// Kong has already verified JWT signature, issuer, and exp.
		// Decode payload here only to read sub (user ID) and jti (blacklist check).
		claims, err := jwt.DecodePayload(token)
		if err != nil {
			unauthorized(w)
			return
		}

		// Fail closed if Redis blacklist check fails.
		if m.blacklist != nil && claims.ID != "" {
			revoked, err := m.blacklist.IsBlacklisted(r.Context(), claims.ID)
			if err != nil {
				response.Error(w, http.StatusServiceUnavailable, "authentication service unavailable")
				return
			}
			if revoked {
				unauthorized(w)
				return
			}
		}

		ctx := context.WithValue(r.Context(), userIDKey, claims.Subject)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UserIDFromContext returns the authenticated user ID stored by RequireAuth.
func UserIDFromContext(ctx context.Context) (string, bool) {
	userID, ok := ctx.Value(userIDKey).(string)
	return userID, ok && userID != ""
}

// ExtractBearerToken extracts a Bearer token from an Authorization header value.
func ExtractBearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	response.Error(w, http.StatusUnauthorized, "unauthorized")
}
