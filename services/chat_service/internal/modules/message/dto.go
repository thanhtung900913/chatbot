package message

import "time"

type FeedbackRequest struct {
	Feedback *string `json:"feedback"`
}

type ListMessagesParams struct {
	Limit  int
	Cursor *Cursor
}

type MessageDTO struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	Role           string     `json:"role"`
	Content        string     `json:"content"`
	Feedback       *string    `json:"feedback"`
	FeedbackAt     *time.Time `json:"feedback_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type MessageResponse struct {
	Message MessageDTO `json:"message"`
}

type ListMessagesResponse struct {
	Items      []MessageDTO `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
	HasMore    bool         `json:"has_more"`
}
