package user

import "time"

type User struct {
	ID              string
	Email           string
	FullName        *string
	IsActive        bool
	EmailVerifiedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}
