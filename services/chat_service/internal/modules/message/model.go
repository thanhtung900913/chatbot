package message

import "time"

const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleSystem    = "system"

	FeedbackLike    = "like"
	FeedbackDislike = "dislike"
)

type Message struct {
	ID             string
	ConversationID string
	Role           string
	Content        string
	Feedback       *string
	FeedbackAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
