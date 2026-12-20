
package auth

import "time"

type RegisterInput struct {
    Email    string `json:"email"`
    Password string `json:"password"`
    FullName string `json:"full_name"`
}

type LoginInput struct {
    Email    string `json:"email"`
    Password string `json:"password"`
}

type AuthUser struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	FullName        *string    `json:"full_name"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
}

type AuthResult struct {
	User AuthUser `json:"user"`
}
