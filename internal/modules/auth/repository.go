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

// RotateRefreshSession atomically validates and revokes the old session,
// checks that the owning user is active and not deleted, and creates a new session.
func (r *Repository) RotateRefreshSession(
	ctx context.Context,
	oldTokenHash string,
	newTokenHash string,
	newExpiresAt time.Time,
) (string, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin rotate refresh session tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		sessionID string
		userID    string
		expiresAt time.Time
		revokedAt *time.Time
	)

	err = tx.QueryRow(ctx, `
		SELECT id, user_id, expires_at, revoked_at
		FROM refresh_sessions
		WHERE token_hash = $1
		FOR UPDATE
	`, oldTokenHash).Scan(&sessionID, &userID, &expiresAt, &revokedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrInvalidRefreshToken
		}
		return "", fmt.Errorf("get refresh session: %w", err)
	}

	if revokedAt != nil || !expiresAt.After(time.Now().UTC()) {
		return "", ErrInvalidRefreshToken
	}

	var isActive bool
	err = tx.QueryRow(ctx, `
		SELECT is_active
		FROM users
		WHERE id = $1
			AND deleted_at IS NULL
		LIMIT 1
	`, userID).Scan(&isActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrInvalidRefreshToken
		}
		return "", fmt.Errorf("get session user: %w", err)
	}

	if !isActive {
		if _, err := tx.Exec(ctx, `
			UPDATE refresh_sessions
			SET revoked_at = NOW(),
				last_used_at = NOW()
			WHERE id = $1
				AND revoked_at IS NULL
		`, sessionID); err != nil {
			return "", fmt.Errorf("revoke inactive user refresh session: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return "", fmt.Errorf("commit inactive user revoke tx: %w", err)
		}
		return "", ErrInactiveUser
	}

	tag, err := tx.Exec(ctx, `
		UPDATE refresh_sessions
		SET revoked_at = NOW(),
			last_used_at = NOW()
		WHERE id = $1
			AND revoked_at IS NULL
	`, sessionID)
	if err != nil {
		return "", fmt.Errorf("revoke old refresh session: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return "", ErrInvalidRefreshToken
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO refresh_sessions (
			user_id,
			token_hash,
			expires_at
		)
		VALUES ($1, $2, $3)
	`, userID, newTokenHash, newExpiresAt); err != nil {
		return "", fmt.Errorf("create rotated refresh session: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit rotate refresh session tx: %w", err)
	}

	return userID, nil
}

// RevokeRefreshSession marks an active refresh session as revoked.
// It is idempotent and returns nil if no active session matches tokenHash.
func (r *Repository) RevokeRefreshSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE refresh_sessions
		SET revoked_at = NOW(),
			last_used_at = NOW()
		WHERE token_hash = $1
			AND revoked_at IS NULL
	`, tokenHash)
	if err != nil {
		return fmt.Errorf("revoke refresh session: %w", err)
	}

	return nil
}
