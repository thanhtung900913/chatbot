package conversation

import "time"

type CreateConversationRequest struct {
	Title *string `json:"title"`
}

type RenameConversationRequest struct {
	Title *string `json:"title"`
}

type PinConversationRequest struct {
	IsPinned *bool `json:"is_pinned"`
}

type ListConversationsParams struct {
	Page     int
	PageSize int
	Archived bool
}

type ConversationDTO struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Title      string     `json:"title"`
	IsPinned   bool       `json:"is_pinned"`
	PinnedAt   *time.Time `json:"pinned_at"`
	IsArchived bool       `json:"is_archived"`
	ArchivedAt *time.Time `json:"archived_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type ConversationResponse struct {
	Conversation ConversationDTO `json:"conversation"`
}

type PaginationMeta struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"page_size"`
	Total      int64 `json:"total"`
	TotalPages int   `json:"total_pages"`
}

type ListConversationsResponse struct {
	Items      []ConversationDTO `json:"items"`
	Pagination PaginationMeta    `json:"pagination"`
}
