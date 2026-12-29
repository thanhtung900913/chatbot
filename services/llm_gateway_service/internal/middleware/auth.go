package middleware

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
)

// InternalAuth protects /internal/* routes using a shared service-to-service API key.
// If expectedKey is empty, requests are allowed (for isolated local development).
func InternalAuth(expectedKey string) func(http.Handler) http.Handler {
	expected := []byte(strings.TrimSpace(expectedKey))

	return func(next http.Handler) http.Handler {
		if len(expected) == 0 {
			return next
		}

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			provided := extractKey(r)
			if subtle.ConstantTimeCompare([]byte(provided), expected) != 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]string{
						"code":    "UNAUTHORIZED",
						"message": "invalid internal service credentials",
					},
				})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func extractKey(r *http.Request) string {
	if key := strings.TrimSpace(r.Header.Get("X-Internal-API-Key")); key != "" {
		return key
	}
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if found && strings.EqualFold(scheme, "Bearer") {
		return strings.TrimSpace(token)
	}
	return ""
}
