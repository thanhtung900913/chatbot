package conversation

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

func (r *Repository) Create(ctx context.Context, userID string, title string) (*Conversation, error) {
	query := `
		INSERT INTO conversations (user_id, title)
		VALUES ($1, $2)
		RETURNING
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
	`

	var c Conversation
	err := scanConversation(r.db.QueryRow(ctx, query, userID, title), &c)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("create conversation: %w", err)
	}

	return &c, nil
}

func (r *Repository) List(
	ctx context.Context,
	userID string,
	params ListConversationsParams,
) ([]Conversation, int64, error) {
	var total int64
	if err := r.db.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM conversations
		WHERE user_id = $1
			AND deleted_at IS NULL
			AND is_archived = $2
	`, userID, params.Archived).Scan(&total); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return []Conversation{}, 0, nil
		}
		return nil, 0, fmt.Errorf("count conversations: %w", err)
	}

	if total == 0 {
		return []Conversation{}, 0, nil
	}

	orderClause := "is_pinned DESC, pinned_at DESC NULLS LAST, updated_at DESC, id DESC"
	if params.Archived {
		orderClause = "archived_at DESC NULLS LAST, updated_at DESC, id DESC"
	}

	offset := (params.Page - 1) * params.PageSize
	query := fmt.Sprintf(`
		SELECT
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
		FROM conversations
		WHERE user_id = $1
			AND deleted_at IS NULL
			AND is_archived = $2
		ORDER BY %s
		LIMIT $3 OFFSET $4
	`, orderClause)

	rows, err := r.db.Query(ctx, query, userID, params.Archived, params.PageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	items := make([]Conversation, 0, params.PageSize)
	for rows.Next() {
		var c Conversation
		if err := scanConversation(rows, &c); err != nil {
			return nil, 0, fmt.Errorf("scan conversation: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate conversations: %w", err)
	}

	return items, total, nil
}

func (r *Repository) GetByID(ctx context.Context, userID string, id string) (*Conversation, error) {
	query := `
		SELECT
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
		FROM conversations
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
		LIMIT 1
	`

	var c Conversation
	err := scanConversation(r.db.QueryRow(ctx, query, id, userID), &c)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get conversation by id: %w", err)
	}

	return &c, nil
}

func (r *Repository) Rename(ctx context.Context, userID string, id string, title string) (*Conversation, error) {
	query := `
		UPDATE conversations
		SET title = $3,
			updated_at = NOW()
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
		RETURNING
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
	`

	var c Conversation
	err := scanConversation(r.db.QueryRow(ctx, query, id, userID, title), &c)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("rename conversation: %w", err)
	}

	return &c, nil
}

func (r *Repository) Archive(ctx context.Context, userID string, id string) (*Conversation, error) {
	query := `
		UPDATE conversations
		SET is_archived = TRUE,
			archived_at = COALESCE(archived_at, NOW()),
			is_pinned = FALSE,
			pinned_at = NULL,
			updated_at = NOW()
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
		RETURNING
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
	`

	var c Conversation
	err := scanConversation(r.db.QueryRow(ctx, query, id, userID), &c)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("archive conversation: %w", err)
	}

	return &c, nil
}

func (r *Repository) Unarchive(ctx context.Context, userID string, id string) (*Conversation, error) {
	query := `
		UPDATE conversations
		SET is_archived = FALSE,
			archived_at = NULL,
			updated_at = NOW()
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
		RETURNING
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
	`

	var c Conversation
	err := scanConversation(r.db.QueryRow(ctx, query, id, userID), &c)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("unarchive conversation: %w", err)
	}

	return &c, nil
}

func (r *Repository) SetPinned(ctx context.Context, userID string, id string, pinned bool) (*Conversation, error) {
	query := `
		UPDATE conversations
		SET is_pinned = $3,
			pinned_at = CASE WHEN $3 THEN COALESCE(pinned_at, NOW()) ELSE NULL END,
			updated_at = NOW()
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
			AND ($3 = FALSE OR is_archived = FALSE)
		RETURNING
			id,
			user_id,
			title,
			is_pinned,
			pinned_at,
			is_archived,
			archived_at,
			created_at,
			updated_at
	`

	var c Conversation
	err := scanConversation(r.db.QueryRow(ctx, query, id, userID, pinned), &c)
	if err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("set conversation pinned: %w", err)
	}

	return &c, nil
}

func (r *Repository) Delete(ctx context.Context, userID string, id string) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE conversations
		SET deleted_at = NOW(),
			updated_at = NOW()
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
	`, id, userID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return ErrNotFound
		}
		return fmt.Errorf("delete conversation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanConversation(row rowScanner, c *Conversation) error {
	return row.Scan(
		&c.ID,
		&c.UserID,
		&c.Title,
		&c.IsPinned,
		&c.PinnedAt,
		&c.IsArchived,
		&c.ArchivedAt,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
}

func isNotFoundOrInvalidUUID(err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
