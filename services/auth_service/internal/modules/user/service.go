package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const MaxFullNameLength = 255

type userRepository interface {
	GetByID(ctx context.Context, userID string) (*User, error)
	UpdateProfile(ctx context.Context, userID string, fullName string) (*User, error)
}

type Service struct {
	repo userRepository
}

func NewService(repo userRepository) *Service {
	return &Service{
		repo: repo,
	}
}

func (s *Service) GetMe(ctx context.Context, userID string) (*UserResponse, error) {
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("get current user: %w", err)
	}

	if !u.IsActive {
		return nil, ErrInactiveUser
	}

	return &UserResponse{
		User: toUserProfile(u),
	}, nil
}

func (s *Service) UpdateProfile(
	ctx context.Context,
	userID string,
	input UpdateProfileRequest,
) (*UserResponse, error) {
	if input.FullName == nil {
		return nil, ErrInvalidFullName
	}

	fullName := strings.TrimSpace(*input.FullName)
	if fullName == "" {
		return nil, ErrInvalidFullName
	}
	if utf8.RuneCountInString(fullName) > MaxFullNameLength {
		return nil, ErrFullNameTooLong
	}

	u, err := s.repo.UpdateProfile(ctx, userID, fullName)
	if err != nil {
		if !errors.Is(err, ErrUserNotFound) {
			return nil, fmt.Errorf("update profile: %w", err)
		}

		// Distinguish inactive accounts from deleted/missing users.
		existing, getErr := s.repo.GetByID(ctx, userID)
		if getErr == nil && existing != nil && !existing.IsActive {
			return nil, ErrInactiveUser
		}
		if getErr != nil && !errors.Is(getErr, ErrUserNotFound) {
			return nil, fmt.Errorf("check user status: %w", getErr)
		}
		return nil, ErrUserNotFound
	}

	return &UserResponse{
		User: toUserProfile(u),
	}, nil
}

func toUserProfile(u *User) UserProfile {
	return UserProfile{
		ID:              u.ID,
		Email:           u.Email,
		FullName:        u.FullName,
		IsActive:        u.IsActive,
		EmailVerifiedAt: u.EmailVerifiedAt,
		CreatedAt:       u.CreatedAt,
		UpdatedAt:       u.UpdatedAt,
	}
}
