package conversation

import "time"

type Conversation struct {
	ID         string
	UserID     string
	Title      string
	IsPinned   bool
	PinnedAt   *time.Time
	IsArchived bool
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
