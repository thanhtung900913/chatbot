package auth

import "time"

type User struct {
	ID              string
	Email           string
	PasswordHash    *string
	FullName        *string
	IsActive        bool
	EmailVerifiedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}