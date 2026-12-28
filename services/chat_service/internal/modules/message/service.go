package message

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	DefaultLimit = 20
	MaxLimit     = 100
)

type messageRepository interface {
	ListByConversation(ctx context.Context, userID string, conversationID string, params ListMessagesParams) ([]Message, error)
	GetByID(ctx context.Context, userID string, id string) (*Message, error)
	Delete(ctx context.Context, userID string, id string) error
	SetFeedback(ctx context.Context, userID string, id string, feedback string) (*Message, error)
	ClearFeedback(ctx context.Context, userID string, id string) (*Message, error)
}

type Service struct {
	repo messageRepository
}

func NewService(repo messageRepository) *Service {
	return &Service{
		repo: repo,
	}
}

func (s *Service) ListByConversation(
	ctx context.Context,
	userID string,
	conversationID string,
	params ListMessagesParams,
) (*ListMessagesResponse, error) {
	if params.Limit < 1 || params.Limit > MaxLimit {
		return nil, ErrInvalidLimit
	}

	rows, err := s.repo.ListByConversation(ctx, userID, conversationID, params)
	if err != nil {
		if errors.Is(err, ErrConversationNotFound) || errors.Is(err, ErrInvalidCursor) {
			return nil, err
		}
		return nil, fmt.Errorf("list messages: %w", err)
	}

	hasMore := len(rows) > params.Limit
	if hasMore {
		rows = rows[:params.Limit]
	}

	items := make([]MessageDTO, 0, len(rows))
	for i := range rows {
		items = append(items, toDTO(&rows[i]))
	}

	var nextCursor *string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		encoded, err := EncodeCursor(last.CreatedAt, last.ID)
		if err != nil {
			return nil, fmt.Errorf("encode next cursor: %w", err)
		}
		nextCursor = &encoded
	}

	return &ListMessagesResponse{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func (s *Service) GetByID(ctx context.Context, userID string, id string) (*MessageResponse, error) {
	m, err := s.repo.GetByID(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get message: %w", err)
	}

	return &MessageResponse{Message: toDTO(m)}, nil
}

func (s *Service) Delete(ctx context.Context, userID string, id string) error {
	if err := s.repo.Delete(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete message: %w", err)
	}

	return nil
}

func (s *Service) SetFeedback(
	ctx context.Context,
	userID string,
	id string,
	input FeedbackRequest,
) (*MessageResponse, error) {
	if input.Feedback == nil {
		return nil, ErrInvalidFeedback
	}

	feedback := strings.ToLower(strings.TrimSpace(*input.Feedback))
	if feedback != FeedbackLike && feedback != FeedbackDislike {
		return nil, ErrInvalidFeedback
	}

	m, err := s.repo.SetFeedback(ctx, userID, id, feedback)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("set feedback: %w", err)
	}

	return &MessageResponse{Message: toDTO(m)}, nil
}

func (s *Service) ClearFeedback(ctx context.Context, userID string, id string) (*MessageResponse, error) {
	m, err := s.repo.ClearFeedback(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("clear feedback: %w", err)
	}

	return &MessageResponse{Message: toDTO(m)}, nil
}

func toDTO(m *Message) MessageDTO {
	return MessageDTO{
		ID:             m.ID,
		ConversationID: m.ConversationID,
		Role:           m.Role,
		Content:        m.Content,
		Feedback:       m.Feedback,
		FeedbackAt:     m.FeedbackAt,
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
	}
}
