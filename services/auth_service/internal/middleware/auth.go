package middleware

import (
	"context"
	"net/http"
	"strings"

	"auth_service/internal/platform/response"
	"auth_service/pkg/jwt"
)

type contextKey string

const userIDKey contextKey = "userID"

type TokenBlacklist interface {
	IsBlacklisted(ctx context.Context, jti string) (bool, error)
}

type AuthMiddleware struct {
	tokenService *jwt.TokenService
	blacklist    TokenBlacklist
}

func NewAuthMiddleware(
	tokenService *jwt.TokenService,
	blacklist TokenBlacklist,
) *AuthMiddleware {
	return &AuthMiddleware{
		tokenService: tokenService,
		blacklist:    blacklist,
	}
}

func (m *AuthMiddleware) RequireAuth(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		// 1. Get Bearer token
		token, ok := ExtractBearerToken(r.Header.Get("Authorization"))
		if !ok {
			unauthorized(w)
			return
		}

		// 2. Validate token through TokenService
		claims, err := m.tokenService.ValidateAccessTokenClaims(token)
		if err != nil {
			unauthorized(w)
			return
		}

		// 3. Reject blacklisted access tokens (fail closed if Redis is unavailable)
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

		// 4. Store user ID in request context
		ctx := context.WithValue(r.Context(), userIDKey, claims.Subject)

		// 5. Call next handler
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UserIDFromContext trả về user ID do RequireAuth lưu vào context.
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
