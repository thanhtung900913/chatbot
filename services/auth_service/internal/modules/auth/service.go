package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"auth_service/internal/platform/google"
	"auth_service/internal/platform/password"
	"auth_service/pkg/jwt"
)

type authRepository interface {
	GetByEmail(ctx context.Context, email string) (*User, error)
	Create(ctx context.Context, u *User) error
	CreateRefreshSession(ctx context.Context, userID string, tokenHash string, expiresAt time.Time) error
	RotateRefreshSession(ctx context.Context, oldTokenHash string, newTokenHash string, newExpiresAt time.Time) (string, error)
	RevokeRefreshSession(ctx context.Context, tokenHash string) error
	FindOrCreateGoogleUser(ctx context.Context, providerUserID string, email string, fullName string) (*User, error)
}

type tokenBlacklist interface {
	Blacklist(ctx context.Context, jti string, ttl time.Duration) error
}

type googleVerifier interface {
	VerifyIDToken(ctx context.Context, rawToken string) (*google.Identity, error)
}

type Service struct {
	repo      authRepository
	tokens    *jwt.TokenService
	blacklist tokenBlacklist
	google    googleVerifier
}

func NewService(
	repo authRepository,
	tokens *jwt.TokenService,
	blacklist tokenBlacklist,
	googleVerifier googleVerifier,
) *Service {
	return &Service{
		repo:      repo,
		tokens:    tokens,
		blacklist: blacklist,
		google:    googleVerifier,
	}
}

func (s *Service) Register(
	ctx context.Context,
	input RegisterRequest,
) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	rawPassword := input.Password

	if !strings.Contains(email, "@") {
		return nil, ErrInvalidEmail
	}

	if len(rawPassword) < 8 || len(rawPassword) > password.MaxPasswordLength {
		return nil, ErrWeakPassword
	}

	existing, err := s.repo.GetByEmail(ctx, email)
	if err == nil && existing != nil {
		return nil, ErrEmailExists
	}

	if err != nil && !errors.Is(err, ErrUserNotFound) {
		return nil, fmt.Errorf("check existing user: %w", err)
	}

	passwordHash, err := password.HashPassword(rawPassword)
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

	passwordMatches, err := password.VerifyPassword(input.Password, *user.PasswordHash)
	if err != nil || !passwordMatches {
		return nil, ErrInvalidCredentials
	}

	return s.issueTokenPair(ctx, user.ID)
}

func (s *Service) GoogleLogin(
	ctx context.Context,
	input GoogleLoginRequest,
) (*LoginResponse, error) {
	if strings.TrimSpace(input.IDToken) == "" {
		return nil, ErrMissingGoogleToken
	}

	if s.google == nil {
		return nil, fmt.Errorf("google verifier is not configured")
	}

	identity, err := s.google.VerifyIDToken(ctx, input.IDToken)
	if err != nil {
		switch {
		case errors.Is(err, google.ErrEmailNotVerified):
			return nil, ErrGoogleEmailNotVerified
		case errors.Is(err, google.ErrInvalidIDToken):
			return nil, ErrInvalidGoogleToken
		default:
			return nil, fmt.Errorf("verify google id token: %w", err)
		}
	}

	user, err := s.repo.FindOrCreateGoogleUser(
		ctx,
		identity.Subject,
		identity.Email,
		identity.FullName,
	)
	if err != nil {
		switch {
		case errors.Is(err, ErrInactiveUser),
			errors.Is(err, ErrGoogleIdentityConflict),
			errors.Is(err, ErrEmailExists):
			return nil, err
		default:
			return nil, fmt.Errorf("find or create google user: %w", err)
		}
	}

	if !user.IsActive {
		return nil, ErrInactiveUser
	}

	return s.issueTokenPair(ctx, user.ID)
}

func (s *Service) issueTokenPair(ctx context.Context, userID string) (*LoginResponse, error) {
	accessToken, err := s.tokens.GenerateAccessToken(userID)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	refreshToken, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}

	refreshTokenHash := s.tokens.HashRefreshToken(refreshToken)
	expiresAt := time.Now().UTC().Add(s.tokens.RefreshTokenTTL())

	if err := s.repo.CreateRefreshSession(
		ctx,
		userID,
		refreshTokenHash,
		expiresAt,
	); err != nil {
		return nil, fmt.Errorf("create refresh session: %w", err)
	}

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.tokens.AccessTokenTTL().Seconds()),
	}, nil
}

func (s *Service) Refresh(
	ctx context.Context,
	input RefreshTokenRequest,
) (*LoginResponse, error) {
	if strings.TrimSpace(input.RefreshToken) == "" {
		return nil, ErrMissingRefreshToken
	}

	oldTokenHash := s.tokens.HashRefreshToken(input.RefreshToken)

	newRefreshToken, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}

	newRefreshHash := s.tokens.HashRefreshToken(newRefreshToken)
	newExpiresAt := time.Now().UTC().Add(s.tokens.RefreshTokenTTL())

	userID, err := s.repo.RotateRefreshSession(ctx, oldTokenHash, newRefreshHash, newExpiresAt)
	if err != nil {
		if errors.Is(err, ErrInvalidRefreshToken) || errors.Is(err, ErrInactiveUser) {
			return nil, err
		}
		return nil, fmt.Errorf("rotate refresh session: %w", err)
	}

	accessToken, err := s.tokens.GenerateAccessToken(userID)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.tokens.AccessTokenTTL().Seconds()),
	}, nil
}

func (s *Service) Logout(
	ctx context.Context,
	input LogoutRequest,
	accessToken string,
) error {
	if strings.TrimSpace(input.RefreshToken) == "" {
		return ErrMissingRefreshToken
	}

	tokenHash := s.tokens.HashRefreshToken(input.RefreshToken)
	if err := s.repo.RevokeRefreshSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("logout: %w", err)
	}

	if accessToken != "" && s.blacklist != nil {
		claims, err := s.tokens.ValidateAccessTokenClaims(accessToken)
		if err == nil && claims.ID != "" && claims.ExpiresAt != nil {
			ttl := time.Until(claims.ExpiresAt.Time)
			if ttl > 0 {
				if err := s.blacklist.Blacklist(ctx, claims.ID, ttl); err != nil {
					return fmt.Errorf("blacklist access token: %w", err)
				}
			}
		}
	}

	return nil
}

func toAuthUser(u *User) AuthUser {
	return AuthUser{
		ID:              u.ID,
		Email:           u.Email,
		FullName:        u.FullName,
		EmailVerifiedAt: u.EmailVerifiedAt,
	}
}
