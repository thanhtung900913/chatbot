package conversation

import "errors"

var (
	ErrNotFound              = errors.New("conversation not found")
	ErrInvalidTitle          = errors.New("title must not be empty")
	ErrTitleTooLong          = errors.New("title must not exceed 255 characters")
	ErrMissingPinState       = errors.New("is_pinned is required")
	ErrCannotPinArchived     = errors.New("cannot pin an archived conversation")
	ErrInvalidPagination     = errors.New("invalid pagination parameters")
	ErrInvalidArchivedFilter = errors.New("invalid archived filter")
)
