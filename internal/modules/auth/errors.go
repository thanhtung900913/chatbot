package auth

import "errors"

var (
	ErrEmailExists         = errors.New("email already exists")
	ErrUserNotFound        = errors.New("user not found")
	ErrInvalidCredentials  = errors.New("invalid email or password")
	ErrInactiveUser        = errors.New("account is inactive")
	ErrInvalidEmail        = errors.New("invalid email")
	ErrWeakPassword        = errors.New("password must be at least 8 characters")
	ErrInvalidRefreshToken = errors.New("invalid or expired refresh token")
	ErrMissingRefreshToken = errors.New("refresh token is required")
)
