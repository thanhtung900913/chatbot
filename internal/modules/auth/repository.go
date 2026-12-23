package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)


type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{
		db: db,
	}
}

func (r *Repository) GetByEmail(
	ctx context.Context,
	email string,
) (*User, error) {
	query := `
		SELECT
			id,
			email,
			password_hash,
			full_name,
			is_active,
			email_verified_at,
			created_at,
			updated_at
		FROM users
		WHERE LOWER(email) = LOWER($1)
			AND deleted_at IS NULL
		LIMIT 1
	`

	var u User

	err := r.db.QueryRow(ctx, query, email).Scan(
		&u.ID,
		&u.Email,
		&u.PasswordHash,
		&u.FullName,
		&u.IsActive,
		&u.EmailVerifiedAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("get user by email: %w", err)
	}

	return &u, nil
}

func (r *Repository) Create(
	ctx context.Context,
	u *User,
) error {
	query := `
		INSERT INTO users (
			email,
			password_hash,
			is_active
		)
		VALUES ($1, $2, $3)
		RETURNING
			id,
			created_at,
			updated_at
	`

	err := r.db.QueryRow(
		ctx,
		query,
		u.Email,
		u.PasswordHash,
		u.IsActive,
	).Scan(
		&u.ID,
		&u.CreatedAt,
		&u.UpdatedAt,
	)

	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrEmailExists
		}
		return fmt.Errorf("create user: %w", err)
	}

	return nil
}

func (r *Repository) CreateRefreshSession(
	ctx context.Context,
	userID string,
	tokenHash string,
	expiresAt time.Time,
) error {
	query := `
		INSERT INTO refresh_sessions (
			user_id,
			token_hash,
			expires_at
		)
		VALUES ($1, $2, $3)
	`

	if _, err := r.db.Exec(ctx, query, userID, tokenHash, expiresAt); err != nil {
		return fmt.Errorf("create refresh session: %w", err)
	}

	return nil
}
