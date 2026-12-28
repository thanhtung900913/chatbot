package conversation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	DefaultTitle    = "New Conversation"
	MaxTitleLength  = 255
	DefaultPage     = 1
	DefaultPageSize = 20
	MaxPageSize     = 100
)

type conversationRepository interface {
	Create(ctx context.Context, userID string, title string) (*Conversation, error)
	List(ctx context.Context, userID string, params ListConversationsParams) ([]Conversation, int64, error)
	GetByID(ctx context.Context, userID string, id string) (*Conversation, error)
	Rename(ctx context.Context, userID string, id string, title string) (*Conversation, error)
	Archive(ctx context.Context, userID string, id string) (*Conversation, error)
	Unarchive(ctx context.Context, userID string, id string) (*Conversation, error)
	SetPinned(ctx context.Context, userID string, id string, pinned bool) (*Conversation, error)
	Delete(ctx context.Context, userID string, id string) error
}

type Service struct {
	repo conversationRepository
}

func NewService(repo conversationRepository) *Service {
	return &Service{
		repo: repo,
	}
}

func (s *Service) Create(
	ctx context.Context,
	userID string,
	input CreateConversationRequest,
) (*ConversationResponse, error) {
	title := DefaultTitle
	if input.Title != nil {
		validated, err := validateTitle(*input.Title)
		if err != nil {
			return nil, err
		}
		title = validated
	}

	c, err := s.repo.Create(ctx, userID, title)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("create conversation: %w", err)
	}

	return &ConversationResponse{Conversation: toDTO(c)}, nil
}

func (s *Service) List(
	ctx context.Context,
	userID string,
	params ListConversationsParams,
) (*ListConversationsResponse, error) {
	if params.Page < 1 || params.PageSize < 1 || params.PageSize > MaxPageSize {
		return nil, ErrInvalidPagination
	}

	items, total, err := s.repo.List(ctx, userID, params)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}

	dtos := make([]ConversationDTO, 0, len(items))
	for i := range items {
		dtos = append(dtos, toDTO(&items[i]))
	}

	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(params.PageSize) - 1) / int64(params.PageSize))
	}

	return &ListConversationsResponse{
		Items: dtos,
		Pagination: PaginationMeta{
			Page:       params.Page,
			PageSize:   params.PageSize,
			Total:      total,
			TotalPages: totalPages,
		},
	}, nil
}

func (s *Service) GetByID(ctx context.Context, userID string, id string) (*ConversationResponse, error) {
	c, err := s.repo.GetByID(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get conversation: %w", err)
	}

	return &ConversationResponse{Conversation: toDTO(c)}, nil
}

func (s *Service) Rename(
	ctx context.Context,
	userID string,
	id string,
	input RenameConversationRequest,
) (*ConversationResponse, error) {
	if input.Title == nil {
		return nil, ErrInvalidTitle
	}

	title, err := validateTitle(*input.Title)
	if err != nil {
		return nil, err
	}

	c, err := s.repo.Rename(ctx, userID, id, title)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("rename conversation: %w", err)
	}

	return &ConversationResponse{Conversation: toDTO(c)}, nil
}

func (s *Service) Archive(ctx context.Context, userID string, id string) (*ConversationResponse, error) {
	c, err := s.repo.Archive(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("archive conversation: %w", err)
	}

	return &ConversationResponse{Conversation: toDTO(c)}, nil
}

func (s *Service) Unarchive(ctx context.Context, userID string, id string) (*ConversationResponse, error) {
	c, err := s.repo.Unarchive(ctx, userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("unarchive conversation: %w", err)
	}

	return &ConversationResponse{Conversation: toDTO(c)}, nil
}

func (s *Service) SetPinned(
	ctx context.Context,
	userID string,
	id string,
	input PinConversationRequest,
) (*ConversationResponse, error) {
	if input.IsPinned == nil {
		return nil, ErrMissingPinState
	}

	c, err := s.repo.SetPinned(ctx, userID, id, *input.IsPinned)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("set conversation pinned: %w", err)
		}

		// Distinguish pinning an archived conversation from a missing one.
		if *input.IsPinned {
			existing, getErr := s.repo.GetByID(ctx, userID, id)
			if getErr == nil && existing != nil && existing.IsArchived {
				return nil, ErrCannotPinArchived
			}
			if getErr != nil && !errors.Is(getErr, ErrNotFound) {
				return nil, fmt.Errorf("check conversation archive state: %w", getErr)
			}
		}

		return nil, ErrNotFound
	}

	return &ConversationResponse{Conversation: toDTO(c)}, nil
}

func (s *Service) Delete(ctx context.Context, userID string, id string) error {
	if err := s.repo.Delete(ctx, userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("delete conversation: %w", err)
	}

	return nil
}

func validateTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", ErrInvalidTitle
	}
	if utf8.RuneCountInString(title) > MaxTitleLength {
		return "", ErrTitleTooLong
	}
	return title, nil
}

func toDTO(c *Conversation) ConversationDTO {
	return ConversationDTO{
		ID:         c.ID,
		UserID:     c.UserID,
		Title:      c.Title,
		IsPinned:   c.IsPinned,
		PinnedAt:   c.PinnedAt,
		IsArchived: c.IsArchived,
		ArchivedAt: c.ArchivedAt,
		CreatedAt:  c.CreatedAt,
		UpdatedAt:  c.UpdatedAt,
	}
}
