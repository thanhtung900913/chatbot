package middleware

import (
	"context"
	"net/http"
	"strings"

	"go-project/pkg/jwt"
)

type contextKey string

const userIDKey contextKey = "userID"

type AuthMiddleware struct {
	tokenService *jwt.TokenService
}

func NewAuthMiddleware(
	tokenService *jwt.TokenService,
) *AuthMiddleware {
	return &AuthMiddleware{
		tokenService: tokenService,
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
		scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
		token = strings.TrimSpace(token)
		if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
			unauthorized(w)
			return
		}

		// 2. Validate token through TokenService
		// 3. Extract user ID
		userID, err := m.tokenService.ValidateAccessToken(token)
		if err != nil {
			unauthorized(w)
			return
		}

		// 4. Store user ID in request context
		ctx := context.WithValue(r.Context(), userIDKey, userID)

		// 5. Call next handler
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UserIDFromContext trả về user ID do RequireAuth lưu vào context.
func UserIDFromContext(ctx context.Context) (string, bool) {
	userID, ok := ctx.Value(userIDKey).(string)
	return userID, ok
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}