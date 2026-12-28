package user_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"auth_service/internal/middleware"
	"auth_service/internal/modules/user"
	"auth_service/internal/platform/response"
	"auth_service/pkg/jwt"
)

type fakeUserRepo struct {
	users     map[string]*user.User
	getErr    error
	updateErr error
}

func (f *fakeUserRepo) GetByID(_ context.Context, userID string) (*user.User, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	u, ok := f.users[userID]
	if !ok {
		return nil, user.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (f *fakeUserRepo) UpdateProfile(_ context.Context, userID string, fullName string) (*user.User, error) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	u, ok := f.users[userID]
	if !ok || !u.IsActive {
		return nil, user.ErrUserNotFound
	}
	name := fullName
	u.FullName = &name
	u.UpdatedAt = u.UpdatedAt.Add(time.Minute)
	cp := *u
	return &cp, nil
}

func setupUsersRouter(t *testing.T, repo *fakeUserRepo) (*http.ServeMux, *jwt.TokenService) {
	t.Helper()

	tokenSvc, err := jwt.NewTokenService("0123456789abcdef0123456789abcdef", "test-backend", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewTokenService failed: %v", err)
	}

	authMW := middleware.NewAuthMiddleware(tokenSvc, nil)
	svc := user.NewService(repo)
	handler := user.NewHandler(svc)

	mux := http.NewServeMux()
	user.RegisterRoutes(mux, handler, authMW)

	return mux, tokenSvc
}

func mustToken(t *testing.T, svc *jwt.TokenService, userID string) string {
	t.Helper()
	tok, err := svc.GenerateAccessToken(userID)
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}
	return tok
}

func TestGetMe(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	name := "Nguyen Van A"
	repo := &fakeUserRepo{
		users: map[string]*user.User{
			"user-1": {
				ID:        "user-1",
				Email:     "a@example.com",
				FullName:  &name,
				IsActive:  true,
				CreatedAt: now,
				UpdatedAt: now,
			},
			"user-inactive": {
				ID:        "user-inactive",
				Email:     "b@example.com",
				IsActive:  false,
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
	}

	mux, tokenSvc := setupUsersRouter(t, repo)

	tests := []struct {
		name       string
		token      string
		wantStatus int
		wantError  string
		wantEmail  string
	}{
		{
			name:       "unauthorized without token",
			token:      "",
			wantStatus: http.StatusUnauthorized,
			wantError:  "unauthorized",
		},
		{
			name:       "success",
			token:      mustToken(t, tokenSvc, "user-1"),
			wantStatus: http.StatusOK,
			wantEmail:  "a@example.com",
		},
		{
			name:       "not found",
			token:      mustToken(t, tokenSvc, "missing"),
			wantStatus: http.StatusNotFound,
			wantError:  user.ErrUserNotFound.Error(),
		},
		{
			name:       "inactive user forbidden",
			token:      mustToken(t, tokenSvc, "user-inactive"),
			wantStatus: http.StatusForbidden,
			wantError:  user.ErrInactiveUser.Error(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if tc.wantError != "" {
				var body response.Response
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode error body failed: %v", err)
				}
				if body.Success || body.Message != tc.wantError || body.Data != nil {
					t.Fatalf("got envelope %+v, want success=false message=%q data=nil", body, tc.wantError)
				}
				return
			}

			var envelope struct {
				Success bool              `json:"success"`
				Message string            `json:"message"`
				Data    user.UserResponse `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode user response failed: %v", err)
			}
			if !envelope.Success {
				t.Fatalf("expected success=true, got %+v", envelope)
			}
			resp := envelope.Data
			if resp.User.Email != tc.wantEmail {
				t.Fatalf("got email %q, want %q", resp.User.Email, tc.wantEmail)
			}
			if resp.User.FullName == nil || *resp.User.FullName != name {
				t.Fatalf("got full_name %v, want %q", resp.User.FullName, name)
			}
		})
	}
}

func TestUpdateProfile(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	repo := &fakeUserRepo{
		users: map[string]*user.User{
			"user-1": {
				ID:        "user-1",
				Email:     "a@example.com",
				IsActive:  true,
				CreatedAt: now,
				UpdatedAt: now,
			},
			"user-inactive": {
				ID:        "user-inactive",
				Email:     "b@example.com",
				IsActive:  false,
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
	}

	mux, tokenSvc := setupUsersRouter(t, repo)

	validToken := mustToken(t, tokenSvc, "user-1")
	tooLongName := strings.Repeat("ă", user.MaxFullNameLength+1)
	maxLengthName := strings.Repeat("ă", user.MaxFullNameLength)

	tests := []struct {
		name         string
		token        string
		body         string
		wantStatus   int
		wantError    string
		wantFullName string
	}{
		{
			name:       "unauthorized",
			token:      "",
			body:       `{"full_name":"Alice"}`,
			wantStatus: http.StatusUnauthorized,
			wantError:  "unauthorized",
		},
		{
			name:         "success trims spaces",
			token:        validToken,
			body:         `{"full_name":"  Trần Thị B  "}`,
			wantStatus:   http.StatusOK,
			wantFullName: "Trần Thị B",
		},
		{
			name:         "success max unicode length",
			token:        validToken,
			body:         `{"full_name":"` + maxLengthName + `"}`,
			wantStatus:   http.StatusOK,
			wantFullName: maxLengthName,
		},
		{
			name:       "missing full_name",
			token:      validToken,
			body:       `{}`,
			wantStatus: http.StatusBadRequest,
			wantError:  user.ErrInvalidFullName.Error(),
		},
		{
			name:       "blank full_name",
			token:      validToken,
			body:       `{"full_name":"   "}`,
			wantStatus: http.StatusBadRequest,
			wantError:  user.ErrInvalidFullName.Error(),
		},
		{
			name:       "full_name too long",
			token:      validToken,
			body:       `{"full_name":"` + tooLongName + `"}`,
			wantStatus: http.StatusBadRequest,
			wantError:  user.ErrFullNameTooLong.Error(),
		},
		{
			name:       "unknown field rejected",
			token:      validToken,
			body:       `{"full_name":"Alice","is_active":false}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid request body",
		},
		{
			name:       "malformed json",
			token:      validToken,
			body:       `{"full_name":`,
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid request body",
		},
		{
			name:       "trailing json rejected",
			token:      validToken,
			body:       `{"full_name":"Alice"}{}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid request body",
		},
		{
			name:       "not found user",
			token:      mustToken(t, tokenSvc, "missing"),
			body:       `{"full_name":"Alice"}`,
			wantStatus: http.StatusNotFound,
			wantError:  user.ErrUserNotFound.Error(),
		},
		{
			name:       "inactive user forbidden",
			token:      mustToken(t, tokenSvc, "user-inactive"),
			body:       `{"full_name":"Alice"}`,
			wantStatus: http.StatusForbidden,
			wantError:  user.ErrInactiveUser.Error(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPatch, "/api/v1/users/profile", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if tc.wantError != "" {
				var body response.Response
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode error body failed: %v", err)
				}
				if body.Success || body.Message != tc.wantError || body.Data != nil {
					t.Fatalf("got envelope %+v, want success=false message=%q data=nil", body, tc.wantError)
				}
				return
			}

			var envelope struct {
				Success bool              `json:"success"`
				Message string            `json:"message"`
				Data    user.UserResponse `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode user response failed: %v", err)
			}
			if !envelope.Success {
				t.Fatalf("expected success=true, got %+v", envelope)
			}
			resp := envelope.Data
			if resp.User.FullName == nil || *resp.User.FullName != tc.wantFullName {
				t.Fatalf("got full_name %v, want %q", resp.User.FullName, tc.wantFullName)
			}
		})
	}
}

func TestUpdateProfileInternalError(t *testing.T) {
	repo := &fakeUserRepo{
		updateErr: errors.New("db down"),
	}
	mux, tokenSvc := setupUsersRouter(t, repo)

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/users/profile", bytes.NewBufferString(`{"full_name":"Alice"}`))
	req.Header.Set("Authorization", "Bearer "+mustToken(t, tokenSvc, "user-1"))
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d, want 500", rec.Code)
	}
}
