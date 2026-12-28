package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"auth_service/internal/modules/auth"
	"auth_service/internal/platform/google"
	"auth_service/internal/platform/response"
	"auth_service/pkg/jwt"
)

type fakeSession struct {
	userID    string
	expiresAt time.Time
	revoked   bool
}

type fakeAuthRepo struct {
	users      map[string]*auth.User
	identities map[string]string // google sub -> userID
	sessions   map[string]*fakeSession

	rotateErr error
	revokeErr error
	googleErr error
}

func newFakeAuthRepo() *fakeAuthRepo {
	return &fakeAuthRepo{
		users:      make(map[string]*auth.User),
		identities: make(map[string]string),
		sessions:   make(map[string]*fakeSession),
	}
}

func (f *fakeAuthRepo) GetByEmail(_ context.Context, _ string) (*auth.User, error) {
	return nil, auth.ErrUserNotFound
}

func (f *fakeAuthRepo) Create(_ context.Context, _ *auth.User) error {
	return nil
}

func (f *fakeAuthRepo) CreateRefreshSession(_ context.Context, userID string, tokenHash string, expiresAt time.Time) error {
	f.sessions[tokenHash] = &fakeSession{
		userID:    userID,
		expiresAt: expiresAt,
	}
	return nil
}

func (f *fakeAuthRepo) RotateRefreshSession(_ context.Context, oldTokenHash string, newTokenHash string, newExpiresAt time.Time) (string, error) {
	if f.rotateErr != nil {
		return "", f.rotateErr
	}
	s, ok := f.sessions[oldTokenHash]
	if !ok || s.revoked || !s.expiresAt.After(time.Now().UTC()) {
		return "", auth.ErrInvalidRefreshToken
	}
	u, ok := f.users[s.userID]
	if !ok {
		return "", auth.ErrInvalidRefreshToken
	}
	if !u.IsActive {
		s.revoked = true
		return "", auth.ErrInactiveUser
	}
	s.revoked = true
	f.sessions[newTokenHash] = &fakeSession{
		userID:    s.userID,
		expiresAt: newExpiresAt,
	}
	return s.userID, nil
}

func (f *fakeAuthRepo) RevokeRefreshSession(_ context.Context, tokenHash string) error {
	if f.revokeErr != nil {
		return f.revokeErr
	}
	if s, ok := f.sessions[tokenHash]; ok {
		s.revoked = true
	}
	return nil
}

func (f *fakeAuthRepo) FindOrCreateGoogleUser(_ context.Context, providerUserID string, email string, fullName string) (*auth.User, error) {
	if f.googleErr != nil {
		return nil, f.googleErr
	}
	if userID, ok := f.identities[providerUserID]; ok {
		u := f.users[userID]
		cp := *u
		return &cp, nil
	}
	for _, u := range f.users {
		if u.Email == email {
			if !u.IsActive {
				return nil, auth.ErrInactiveUser
			}
			now := time.Now().UTC()
			if u.EmailVerifiedAt == nil {
				u.EmailVerifiedAt = &now
			}
			if u.FullName == nil && fullName != "" {
				name := fullName
				u.FullName = &name
			}
			f.identities[providerUserID] = u.ID
			cp := *u
			return &cp, nil
		}
	}
	now := time.Now().UTC()
	var namePtr *string
	if fullName != "" {
		name := fullName
		namePtr = &name
	}
	u := &auth.User{
		ID:              "google-user-" + providerUserID,
		Email:           email,
		FullName:        namePtr,
		IsActive:        true,
		EmailVerifiedAt: &now,
	}
	f.users[u.ID] = u
	f.identities[providerUserID] = u.ID
	cp := *u
	return &cp, nil
}

type fakeGoogleVerifier struct {
	identities map[string]*google.Identity
	err        error
}

func (f *fakeGoogleVerifier) VerifyIDToken(_ context.Context, rawToken string) (*google.Identity, error) {
	if f.err != nil {
		return nil, f.err
	}
	id, ok := f.identities[rawToken]
	if !ok {
		return nil, google.ErrInvalidIDToken
	}
	return id, nil
}

type fakeBlacklist struct {
	entries map[string]time.Duration
	err     error
}

func newFakeBlacklist() *fakeBlacklist {
	return &fakeBlacklist{
		entries: make(map[string]time.Duration),
	}
}

func (f *fakeBlacklist) Blacklist(_ context.Context, jti string, ttl time.Duration) error {
	if f.err != nil {
		return f.err
	}
	f.entries[jti] = ttl
	return nil
}

func setupAuthRouter(t *testing.T, repo *fakeAuthRepo, blacklist ...*fakeBlacklist) (*http.ServeMux, *jwt.TokenService) {
	t.Helper()

	var bl *fakeBlacklist
	if len(blacklist) > 0 {
		bl = blacklist[0]
	}
	return setupAuthRouterWithGoogle(t, repo, bl, nil)
}

func setupAuthRouterWithGoogle(
	t *testing.T,
	repo *fakeAuthRepo,
	bl *fakeBlacklist,
	gv *fakeGoogleVerifier,
) (*http.ServeMux, *jwt.TokenService) {
	t.Helper()

	tokenSvc, err := jwt.NewTokenService("0123456789abcdef0123456789abcdef", "test-backend", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewTokenService failed: %v", err)
	}

	var svc *auth.Service
	switch {
	case bl != nil && gv != nil:
		svc = auth.NewService(repo, tokenSvc, bl, gv)
	case bl != nil:
		svc = auth.NewService(repo, tokenSvc, bl, nil)
	case gv != nil:
		svc = auth.NewService(repo, tokenSvc, nil, gv)
	default:
		svc = auth.NewService(repo, tokenSvc, nil, nil)
	}
	handler := auth.NewHandler(svc)

	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, handler)

	return mux, tokenSvc
}

func postJSON(mux *http.ServeMux, path string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestRefreshRotatesTokenAndRejectsReuse(t *testing.T) {
	repo := newFakeAuthRepo()
	repo.users["user-1"] = &auth.User{ID: "user-1", Email: "a@example.com", IsActive: true}

	mux, tokenSvc := setupAuthRouter(t, repo)

	oldRefresh, err := tokenSvc.GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken failed: %v", err)
	}
	repo.sessions[tokenSvc.HashRefreshToken(oldRefresh)] = &fakeSession{
		userID:    "user-1",
		expiresAt: time.Now().UTC().Add(time.Hour),
	}

	rec := postJSON(mux, "/api/v1/auth/refresh", `{"refresh_token":"`+oldRefresh+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Success bool               `json:"success"`
		Message string             `json:"message"`
		Data    auth.LoginResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	if !envelope.Success || envelope.Message != "token refreshed" {
		t.Fatalf("unexpected envelope: %+v", envelope)
	}
	resp := envelope.Data
	if resp.TokenType != "Bearer" || resp.ExpiresIn != 900 {
		t.Fatalf("unexpected token metadata: %+v", resp)
	}
	if resp.RefreshToken == "" || resp.RefreshToken == oldRefresh {
		t.Fatalf("expected rotated refresh token")
	}

	userID, err := tokenSvc.ValidateAccessToken(resp.AccessToken)
	if err != nil || userID != "user-1" {
		t.Fatalf("ValidateAccessToken got (%q, %v), want (user-1, nil)", userID, err)
	}

	// Reusing the old refresh token must fail.
	reuseRec := postJSON(mux, "/api/v1/auth/refresh", `{"refresh_token":"`+oldRefresh+`"}`)
	if reuseRec.Code != http.StatusUnauthorized {
		t.Fatalf("reuse got status %d, want 401", reuseRec.Code)
	}
}

func TestRefreshErrorCases(t *testing.T) {
	repo := newFakeAuthRepo()
	repo.users["user-inactive"] = &auth.User{ID: "user-inactive", Email: "b@example.com", IsActive: false}

	mux, tokenSvc := setupAuthRouter(t, repo)

	inactiveRefresh := "inactive-token"
	repo.sessions[tokenSvc.HashRefreshToken(inactiveRefresh)] = &fakeSession{
		userID:    "user-inactive",
		expiresAt: time.Now().UTC().Add(time.Hour),
	}

	expiredRefresh := "expired-token"
	repo.sessions[tokenSvc.HashRefreshToken(expiredRefresh)] = &fakeSession{
		userID:    "user-inactive",
		expiresAt: time.Now().UTC().Add(-time.Minute),
	}

	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{name: "missing field", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "blank token", body: `{"refresh_token":"   "}`, wantStatus: http.StatusBadRequest},
		{name: "unknown field", body: `{"refresh_token":"abc","extra":1}`, wantStatus: http.StatusBadRequest},
		{name: "malformed json", body: `{"refresh_token":`, wantStatus: http.StatusBadRequest},
		{name: "trailing json", body: `{"refresh_token":"abc"}{}`, wantStatus: http.StatusBadRequest},
		{name: "unknown token", body: `{"refresh_token":"does-not-exist"}`, wantStatus: http.StatusUnauthorized},
		{name: "expired token", body: `{"refresh_token":"` + expiredRefresh + `"}`, wantStatus: http.StatusUnauthorized},
		{name: "inactive user", body: `{"refresh_token":"` + inactiveRefresh + `"}`, wantStatus: http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := postJSON(mux, "/api/v1/auth/refresh", tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	if !repo.sessions[tokenSvc.HashRefreshToken(inactiveRefresh)].revoked {
		t.Fatalf("expected inactive user session to be revoked")
	}
}

func TestLogoutRevokesAndIsIdempotent(t *testing.T) {
	repo := newFakeAuthRepo()
	repo.users["user-1"] = &auth.User{ID: "user-1", Email: "a@example.com", IsActive: true}

	mux, tokenSvc := setupAuthRouter(t, repo)

	refreshToken := "valid-refresh-token"
	repo.sessions[tokenSvc.HashRefreshToken(refreshToken)] = &fakeSession{
		userID:    "user-1",
		expiresAt: time.Now().UTC().Add(time.Hour),
	}

	// First logout revokes the session.
	rec := postJSON(mux, "/api/v1/auth/logout", `{"refresh_token":"`+refreshToken+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var logoutResp response.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &logoutResp); err != nil {
		t.Fatalf("decode logout response failed: %v", err)
	}
	if !logoutResp.Success || logoutResp.Message != "logged out" || logoutResp.Data != nil {
		t.Fatalf("unexpected logout response: %+v", logoutResp)
	}
	if !repo.sessions[tokenSvc.HashRefreshToken(refreshToken)].revoked {
		t.Fatalf("expected session to be revoked")
	}

	// Refreshing after logout must fail.
	refreshRec := postJSON(mux, "/api/v1/auth/refresh", `{"refresh_token":"`+refreshToken+`"}`)
	if refreshRec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout got status %d, want 401", refreshRec.Code)
	}

	// Second logout (and unknown token) stays 200 OK (idempotent).
	for _, tok := range []string{refreshToken, "unknown-token"} {
		againRec := postJSON(mux, "/api/v1/auth/logout", `{"refresh_token":"`+tok+`"}`)
		if againRec.Code != http.StatusOK {
			t.Fatalf("idempotent logout for %q got status %d, want 200", tok, againRec.Code)
		}
	}

	// Validation errors.
	for _, body := range []string{`{}`, `{"refresh_token":"  "}`, `{"refresh_token":"x","extra":true}`, `{`} {
		badRec := postJSON(mux, "/api/v1/auth/logout", body)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("logout body %s got status %d, want 400", body, badRec.Code)
		}
	}
}

func TestRefreshAndLogoutInternalErrors(t *testing.T) {
	repo := newFakeAuthRepo()
	repo.rotateErr = errors.New("db down")
	repo.revokeErr = errors.New("db down")
	mux, _ := setupAuthRouter(t, repo)

	if rec := postJSON(mux, "/api/v1/auth/refresh", `{"refresh_token":"abc"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("refresh got %d, want 500", rec.Code)
	}
	if rec := postJSON(mux, "/api/v1/auth/logout", `{"refresh_token":"abc"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("logout got %d, want 500", rec.Code)
	}
}

func TestLogoutBlacklistsAccessTokenWithRemainingTTL(t *testing.T) {
	repo := newFakeAuthRepo()
	repo.users["user-1"] = &auth.User{ID: "user-1", Email: "a@example.com", IsActive: true}
	bl := newFakeBlacklist()

	mux, tokenSvc := setupAuthRouter(t, repo, bl)

	accessToken, err := tokenSvc.GenerateAccessToken("user-1")
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}
	claims, err := tokenSvc.ValidateAccessTokenClaims(accessToken)
	if err != nil {
		t.Fatalf("ValidateAccessTokenClaims failed: %v", err)
	}

	refreshToken := "valid-refresh-token"
	repo.sessions[tokenSvc.HashRefreshToken(refreshToken)] = &fakeSession{
		userID:    "user-1",
		expiresAt: time.Now().UTC().Add(time.Hour),
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", bytes.NewBufferString(`{"refresh_token":"`+refreshToken+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	ttl, ok := bl.entries[claims.ID]
	if !ok {
		t.Fatalf("expected access token jti %q to be blacklisted", claims.ID)
	}
	if ttl <= 0 || ttl > 15*time.Minute {
		t.Fatalf("got blacklist TTL %v, want (0, 15m]", ttl)
	}

	// Invalid/expired access token should not fail logout or pollute the blacklist.
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", bytes.NewBufferString(`{"refresh_token":"other"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer invalid.jwt.token")
	recBad := httptest.NewRecorder()
	mux.ServeHTTP(recBad, reqBad)

	if recBad.Code != http.StatusOK {
		t.Fatalf("logout with invalid access token got %d, want 200", recBad.Code)
	}
	if len(bl.entries) != 1 {
		t.Fatalf("expected 1 blacklist entry, got %d", len(bl.entries))
	}

	// Redis write error must surface as 500.
	bl.err = errors.New("redis down")
	reqErr := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", bytes.NewBufferString(`{"refresh_token":"other"}`))
	reqErr.Header.Set("Content-Type", "application/json")
	reqErr.Header.Set("Authorization", "Bearer "+accessToken)
	recErr := httptest.NewRecorder()
	mux.ServeHTTP(recErr, reqErr)

	if recErr.Code != http.StatusInternalServerError {
		t.Fatalf("logout with redis error got %d, want 500", recErr.Code)
	}
}

func TestGoogleLoginCreatesAndLinksUsers(t *testing.T) {
	repo := newFakeAuthRepo()
	repo.users["existing-1"] = &auth.User{
		ID:       "existing-1",
		Email:    "existing@example.com",
		IsActive: true,
	}
	repo.users["inactive-1"] = &auth.User{
		ID:       "inactive-1",
		Email:    "inactive@example.com",
		IsActive: false,
	}

	gv := &fakeGoogleVerifier{
		identities: map[string]*google.Identity{
			"new-user-token": {
				Subject:       "sub-new",
				Email:         "new@example.com",
				EmailVerified: true,
				FullName:      "New User",
			},
			"link-user-token": {
				Subject:       "sub-link",
				Email:         "existing@example.com",
				EmailVerified: true,
				FullName:      "Existing User",
			},
			"inactive-user-token": {
				Subject:       "sub-inactive",
				Email:         "inactive@example.com",
				EmailVerified: true,
			},
		},
	}

	mux, tokenSvc := setupAuthRouterWithGoogle(t, repo, nil, gv)

	// 1. New user creates user + identity + refresh session and returns LoginResponse envelope.
	rec := postJSON(mux, "/api/v1/auth/google", `{"id_token":"new-user-token"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("new user got status %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Success bool               `json:"success"`
		Message string             `json:"message"`
		Data    auth.LoginResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	if !envelope.Success || envelope.Message != "login successful" {
		t.Fatalf("unexpected envelope: %+v", envelope)
	}
	if envelope.Data.TokenType != "Bearer" || envelope.Data.RefreshToken == "" {
		t.Fatalf("unexpected token payload: %+v", envelope.Data)
	}
	gotUserID, err := tokenSvc.ValidateAccessToken(envelope.Data.AccessToken)
	if err != nil || gotUserID != "google-user-sub-new" {
		t.Fatalf("ValidateAccessToken got (%q, %v), want (google-user-sub-new, nil)", gotUserID, err)
	}

	// 2. Existing user with same verified email gets auto-linked.
	linkRec := postJSON(mux, "/api/v1/auth/google", `{"id_token":"link-user-token"}`)
	if linkRec.Code != http.StatusOK {
		t.Fatalf("auto-link got status %d, want 200 (body: %s)", linkRec.Code, linkRec.Body.String())
	}
	if repo.identities["sub-link"] != "existing-1" {
		t.Fatalf("expected google sub-link to link to existing-1, got %q", repo.identities["sub-link"])
	}
	if repo.users["existing-1"].EmailVerifiedAt == nil {
		t.Fatalf("expected existing user email_verified_at to be set")
	}

	// 3. Inactive existing user is rejected with 403 and not linked.
	inactiveRec := postJSON(mux, "/api/v1/auth/google", `{"id_token":"inactive-user-token"}`)
	if inactiveRec.Code != http.StatusForbidden {
		t.Fatalf("inactive user got status %d, want 403", inactiveRec.Code)
	}
	if _, linked := repo.identities["sub-inactive"]; linked {
		t.Fatalf("expected inactive user not to be linked")
	}
}

func TestGoogleLoginErrorCases(t *testing.T) {
	repo := newFakeAuthRepo()
	gv := &fakeGoogleVerifier{identities: map[string]*google.Identity{}}
	mux, _ := setupAuthRouterWithGoogle(t, repo, nil, gv)

	tests := []struct {
		name       string
		body       string
		verifyErr  error
		googleErr  error
		wantStatus int
	}{
		{name: "missing field", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "blank token", body: `{"id_token":"  "}`, wantStatus: http.StatusBadRequest},
		{name: "unknown field", body: `{"id_token":"x","extra":1}`, wantStatus: http.StatusBadRequest},
		{name: "invalid google token", body: `{"id_token":"bad"}`, wantStatus: http.StatusUnauthorized},
		{name: "unverified email", body: `{"id_token":"unverified"}`, verifyErr: google.ErrEmailNotVerified, wantStatus: http.StatusForbidden},
		{name: "identity conflict", body: `{"id_token":"valid"}`, googleErr: auth.ErrGoogleIdentityConflict, wantStatus: http.StatusConflict},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gv.err = tc.verifyErr
			repo.googleErr = tc.googleErr
			if tc.googleErr != nil {
				gv.identities["valid"] = &google.Identity{
					Subject:       "sub-conflict",
					Email:         "c@example.com",
					EmailVerified: true,
				}
			}

			rec := postJSON(mux, "/api/v1/auth/google", tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
