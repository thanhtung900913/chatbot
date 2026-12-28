package google

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/api/idtoken"
)

var (
	ErrEmptyClientID    = errors.New("google client ID is required")
	ErrInvalidIDToken   = errors.New("invalid google id token")
	ErrEmailNotVerified = errors.New("google email is not verified")
)

// Identity represents verified Google account attributes from an ID token.
type Identity struct {
	Subject       string
	Email         string
	EmailVerified bool
	FullName      string
}

type Verifier struct {
	clientID  string
	validator *idtoken.Validator
}

func NewVerifier(ctx context.Context, clientID string) (*Verifier, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return nil, ErrEmptyClientID
	}

	validator, err := idtoken.NewValidator(ctx)
	if err != nil {
		return nil, fmt.Errorf("create google idtoken validator: %w", err)
	}

	return &Verifier{
		clientID:  clientID,
		validator: validator,
	}, nil
}

func (v *Verifier) VerifyIDToken(ctx context.Context, rawToken string) (*Identity, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, ErrInvalidIDToken
	}

	payload, err := v.validator.Validate(ctx, rawToken, v.clientID)
	if err != nil {
		return nil, errors.Join(ErrInvalidIDToken, err)
	}

	if payload.Issuer != "accounts.google.com" && payload.Issuer != "https://accounts.google.com" {
		return nil, ErrInvalidIDToken
	}

	subject := strings.TrimSpace(payload.Subject)
	email, _ := payload.Claims["email"].(string)
	email = strings.ToLower(strings.TrimSpace(email))
	emailVerified, _ := payload.Claims["email_verified"].(bool)
	fullName, _ := payload.Claims["name"].(string)
	fullName = strings.TrimSpace(fullName)

	if subject == "" || email == "" {
		return nil, ErrInvalidIDToken
	}
	if !emailVerified {
		return nil, ErrEmailNotVerified
	}

	return &Identity{
		Subject:       subject,
		Email:         email,
		EmailVerified: emailVerified,
		FullName:      fullName,
	}, nil
}
