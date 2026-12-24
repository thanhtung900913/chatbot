package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"go-project/pkg/jwt"
)

type Service struct {
	repo *Repository
	tokens *TokenService
}

func NewService(repo *Repository, tokens *TokenService) *Service {
	return &Service{
		repo: repo,
		tokens: tokens,
	}
}

func (s *Service) Register(
	ctx context.Context,
	input RegisterRequest,
) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	password := input.Password

	if !strings.Contains(email, "@") {
		return nil, ErrInvalidEmail
	}

	if len(password) < 8 || len(password) > 1024 {
		return nil, ErrWeakPassword
	}

	existing, err := s.repo.GetByEmail(ctx, email)
	if err == nil && existing != nil {
		return nil, ErrEmailExists
	}

	if err != nil && !errors.Is(err, ErrUserNotFound) {
		return nil, fmt.Errorf("check existing user: %w", err)
	}

	passwordHash, err := HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	u := &User{
		Email:        email,
		PasswordHash: &passwordHash,
		IsActive:     true,
	}

	if err := s.repo.Create(ctx, u); err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}

	return &AuthResult{
		User: toAuthUser(u),
	}, nil
}

func (s *Service) Login(
	ctx context.Context,
	input LoginRequest,
) (*LoginResponse, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))

	user, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("get user: %w", err)
	}

	if !user.IsActive {
		return nil, ErrInactiveUser
	}

	if user.PasswordHash == nil {
		return nil, ErrInvalidCredentials
	}

	passwordMatches, err := VerifyPassword(input.Password, *user.PasswordHash)
	if err != nil || !passwordMatches {
		return nil, ErrInvalidCredentials
	}

	accessToken, err := s.tokens.GenerateAccessToken(user.ID)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	refreshToken, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}

	refreshTokenHash := s.tokens.HashRefreshToken(refreshToken)
	expiresAt := time.Now().Add(s.tokens.refreshTokenTTL)

	if err := s.repo.CreateRefreshSession(
		ctx,
		user.ID,
		refreshTokenHash,
		expiresAt,
	); err != nil {
		return nil, fmt.Errorf("create refresh session: %w", err)
	}

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.tokens.accessTokenTTL.Seconds()),
	}, nil
}

func toAuthUser(u *User) AuthUser {
	return AuthUser{
		ID:              u.ID,
		Email:           u.Email,
		FullName:        u.FullName,
		EmailVerifiedAt: u.EmailVerifiedAt,
	}
}
