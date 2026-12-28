package message

import "errors"

var (
	ErrNotFound             = errors.New("message not found")
	ErrConversationNotFound = errors.New("conversation not found")
	ErrInvalidLimit         = errors.New("invalid limit parameter")
	ErrInvalidCursor        = errors.New("invalid cursor")
	ErrInvalidFeedback      = errors.New("feedback must be 'like' or 'dislike'")
)
