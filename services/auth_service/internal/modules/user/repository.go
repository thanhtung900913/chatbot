package user

import (
	"context"
	"errors"
	"fmt"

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

func (r *Repository) GetByID(ctx context.Context, userID string) (*User, error) {
	query := `
		SELECT
			id,
			email,
			full_name,
			is_active,
			email_verified_at,
			created_at,
			updated_at
		FROM users
		WHERE id = $1
			AND deleted_at IS NULL
		LIMIT 1
	`

	var u User
	err := r.db.QueryRow(ctx, query, userID).Scan(
		&u.ID,
		&u.Email,
		&u.FullName,
		&u.IsActive,
		&u.EmailVerifiedAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("get user by id: %w", err)
	}

	return &u, nil
}

func (r *Repository) UpdateProfile(ctx context.Context, userID string, fullName string) (*User, error) {
	query := `
		UPDATE users
		SET
			full_name = $2,
			updated_at = NOW()
		WHERE id = $1
			AND deleted_at IS NULL
			AND is_active = TRUE
		RETURNING
			id,
			email,
			full_name,
			is_active,
			email_verified_at,
			created_at,
			updated_at
	`

	var u User
	err := r.db.QueryRow(ctx, query, userID, fullName).Scan(
		&u.ID,
		&u.Email,
		&u.FullName,
		&u.IsActive,
		&u.EmailVerifiedAt,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("update user profile: %w", err)
	}

	return &u, nil
}

func isNotFoundOrInvalidUUID(err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
