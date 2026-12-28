package user

import "time"

type UpdateProfileRequest struct {
	FullName *string `json:"full_name"`
}

type UserProfile struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	FullName        *string    `json:"full_name"`
	IsActive        bool       `json:"is_active"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type UserResponse struct {
	User UserProfile `json:"user"`
}
