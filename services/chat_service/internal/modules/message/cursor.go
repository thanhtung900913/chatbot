package message

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Cursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

func EncodeCursor(createdAt time.Time, id string) (string, error) {
	raw, err := json.Marshal(Cursor{
		CreatedAt: createdAt.UTC(),
		ID:        id,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func DecodeCursor(encoded string) (*Cursor, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, ErrInvalidCursor
	}

	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.Join(ErrInvalidCursor, err)
	}

	var c Cursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, errors.Join(ErrInvalidCursor, err)
	}

	if c.CreatedAt.IsZero() || strings.TrimSpace(c.ID) == "" {
		return nil, ErrInvalidCursor
	}

	c.CreatedAt = c.CreatedAt.UTC()
	return &c, nil
}
