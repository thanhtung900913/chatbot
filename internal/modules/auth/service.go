
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go-project/internal/modules/user"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInactiveUser       = errors.New("account is inactive")
	ErrWeakPassword       = errors.New("password must be at least 8 characters")
	ErrInvalidEmail       = errors.New("invalid email")
)

type Service struct {
	users *user.Service
}

func NewService(users *user.Service) *Service {
	return &Service{
		users: users,
	}
}

func (s *Service) Register(
	ctx context.Context,
	input RegisterInput,
) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	password := input.Password
	fullName := strings.TrimSpace(input.FullName)

	if !strings.Contains(email, "@") {
		return nil, ErrInvalidEmail
	}

	if len(password) < 8 || len(password) > 1024 {
		return nil, ErrWeakPassword
	}

	existing, err := s.users.GetByEmail(ctx, email)

	if err == nil && existing != nil {
		return nil, user.ErrEmailExists
	}

	if err != nil && !errors.Is(err, user.ErrUserNotFound) {
		return nil, fmt.Errorf("check existing user: %w", err)
	}

	passwordHash, err := HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	u := &user.User{
		Email:        email,
		PasswordHash: &passwordHash,
	}

	if fullName != "" {
		u.FullName = &fullName
	}

	if err := s.users.Create(ctx, u); err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}

	return &AuthResult{
		User: toAuthUser(u),
	}, nil
}

func (s *Service) Login(
	ctx context.Context,
	input LoginInput,
) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))

	if email == "" || input.Password == "" {
		return nil, ErrInvalidCredentials
	}

	u, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			return nil, ErrInvalidCredentials
		}

		return nil, fmt.Errorf("get user: %w", err)
	}

	if !u.IsActive {
		return nil, ErrInactiveUser
	}

	if u.PasswordHash == nil {
		return nil, ErrInvalidCredentials
	}

	match, err := VerifyPassword(input.Password, *u.PasswordHash)
	if err != nil {
		return nil, fmt.Errorf("verify password: %w", err)
	}

	if !match {
		return nil, ErrInvalidCredentials
	}

	return &AuthResult{
		User: toAuthUser(u),
	}, nil
}

func toAuthUser(u *user.User) AuthUser {
	return AuthUser{
		ID:              u.ID,
		Email:           u.Email,
		FullName:        u.FullName,
		EmailVerifiedAt: u.EmailVerifiedAt,
	}
}
