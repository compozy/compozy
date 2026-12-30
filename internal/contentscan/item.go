package contentscan

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("suspicious item not found")
	ErrConflict = errors.New("the item is no longer held")
)

// Item records the bounded snapshot that the operator can release or dismiss.
type Item struct {
	ID              string     `json:"id"`
	InstanceID      string     `json:"instance_id"`
	SessionID       string     `json:"session_id,omitempty"`
	TurnID          string     `json:"turn_id,omitempty"`
	Source          string     `json:"source"`
	SourceRef       string     `json:"source_ref"`
	Rule            string     `json:"rule"`
	ContentRedacted string     `json:"content_redacted"`
	ContentDigest   string     `json:"content_digest"`
	State           string     `json:"state"`
	CreatedAt       time.Time  `json:"created_at"`
	ClearedAt       *time.Time `json:"cleared_at,omitempty"`
}

type Store interface {
	ListSuspiciousContent(context.Context, string) ([]Item, error)
	ResolveSuspiciousContent(context.Context, string, string, bool) (Item, error)
}
