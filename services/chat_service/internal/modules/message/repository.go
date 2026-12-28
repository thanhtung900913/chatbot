package message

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

func (r *Repository) ListByConversation(
	ctx context.Context,
	userID string,
	conversationID string,
	params ListMessagesParams,
) ([]Message, error) {
	var exists int
	if err := r.db.QueryRow(ctx, `
		SELECT 1
		FROM conversations
		WHERE id = $1
			AND user_id = $2
			AND deleted_at IS NULL
		LIMIT 1
	`, conversationID, userID).Scan(&exists); err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrConversationNotFound
		}
		return nil, fmt.Errorf("check conversation ownership: %w", err)
	}

	fetchLimit := params.Limit + 1
	var (
		rows pgx.Rows
		err  error
	)

	if params.Cursor != nil {
		rows, err = r.db.Query(ctx, `
			SELECT
				m.id,
				m.conversation_id,
				m.role,
				m.content,
				m.feedback,
				m.feedback_at,
				m.created_at,
				m.updated_at
			FROM messages m
			WHERE m.conversation_id = $1
				AND m.deleted_at IS NULL
				AND (m.created_at, m.id) < ($2, $3)
			ORDER BY m.created_at DESC, m.id DESC
			LIMIT $4
		`, conversationID, params.Cursor.CreatedAt, params.Cursor.ID, fetchLimit)
	} else {
		rows, err = r.db.Query(ctx, `
			SELECT
				m.id,
				m.conversation_id,
				m.role,
				m.content,
				m.feedback,
				m.feedback_at,
				m.created_at,
				m.updated_at
			FROM messages m
			WHERE m.conversation_id = $1
				AND m.deleted_at IS NULL
			ORDER BY m.created_at DESC, m.id DESC
			LIMIT $2
		`, conversationID, fetchLimit)
	}
	if err != nil {
		if isInvalidUUID(err) {
			return nil, ErrInvalidCursor
		}
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	items := make([]Message, 0, fetchLimit)
	for rows.Next() {
		var m Message
		if err := scanMessage(rows, &m); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate messages: %w", err)
	}

	return items, nil
}

func (r *Repository) GetByID(ctx context.Context, userID string, id string) (*Message, error) {
	query := `
		SELECT
			m.id,
			m.conversation_id,
			m.role,
			m.content,
			m.feedback,
			m.feedback_at,
			m.created_at,
			m.updated_at
		FROM messages m
		INNER JOIN conversations c ON c.id = m.conversation_id
		WHERE m.id = $1
			AND c.user_id = $2
			AND c.deleted_at IS NULL
			AND m.deleted_at IS NULL
		LIMIT 1
	`

	var m Message
	if err := scanMessage(r.db.QueryRow(ctx, query, id, userID), &m); err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get message by id: %w", err)
	}

	return &m, nil
}

func (r *Repository) Delete(ctx context.Context, userID string, id string) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE messages m
		SET deleted_at = NOW(),
			updated_at = NOW()
		FROM conversations c
		WHERE m.conversation_id = c.id
			AND m.id = $1
			AND c.user_id = $2
			AND c.deleted_at IS NULL
			AND m.deleted_at IS NULL
	`, id, userID)
	if err != nil {
		if isInvalidUUID(err) {
			return ErrNotFound
		}
		return fmt.Errorf("delete message: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

func (r *Repository) SetFeedback(ctx context.Context, userID string, id string, feedback string) (*Message, error) {
	query := `
		UPDATE messages m
		SET feedback = $3,
			feedback_at = NOW(),
			updated_at = NOW()
		FROM conversations c
		WHERE m.conversation_id = c.id
			AND m.id = $1
			AND c.user_id = $2
			AND c.deleted_at IS NULL
			AND m.deleted_at IS NULL
		RETURNING
			m.id,
			m.conversation_id,
			m.role,
			m.content,
			m.feedback,
			m.feedback_at,
			m.created_at,
			m.updated_at
	`

	var m Message
	if err := scanMessage(r.db.QueryRow(ctx, query, id, userID, feedback), &m); err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("set message feedback: %w", err)
	}

	return &m, nil
}

func (r *Repository) ClearFeedback(ctx context.Context, userID string, id string) (*Message, error) {
	query := `
		UPDATE messages m
		SET feedback = NULL,
			feedback_at = NULL,
			updated_at = NOW()
		FROM conversations c
		WHERE m.conversation_id = c.id
			AND m.id = $1
			AND c.user_id = $2
			AND c.deleted_at IS NULL
			AND m.deleted_at IS NULL
		RETURNING
			m.id,
			m.conversation_id,
			m.role,
			m.content,
			m.feedback,
			m.feedback_at,
			m.created_at,
			m.updated_at
	`

	var m Message
	if err := scanMessage(r.db.QueryRow(ctx, query, id, userID), &m); err != nil {
		if isNotFoundOrInvalidUUID(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("clear message feedback: %w", err)
	}

	return &m, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMessage(row rowScanner, m *Message) error {
	return row.Scan(
		&m.ID,
		&m.ConversationID,
		&m.Role,
		&m.Content,
		&m.Feedback,
		&m.FeedbackAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
}

func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

func isNotFoundOrInvalidUUID(err error) bool {
	return errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err)
}
