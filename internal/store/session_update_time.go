package store

import "time"

// SessionUpdateTime is the last catalog change of one session.
type SessionUpdateTime struct {
	ID        string
	UpdatedAt time.Time
}
