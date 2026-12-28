package user

import "errors"

var (
	ErrUserNotFound    = errors.New("user not found")
	ErrInactiveUser    = errors.New("account is inactive")
	ErrInvalidFullName = errors.New("full name is required")
	ErrFullNameTooLong = errors.New("full name must not exceed 255 characters")
)
