package store

import (
	"slices"
	"time"
)

// SessionLimitFallback retains routing intent without copying commands or environment variables.
type SessionLimitFallback struct {
	OriginalRoute   *SessionAcceptedRoute    `json:"original_route,omitempty"`
	Original        *SessionRuntimeSelection `json:"original"`
	Selected        *SessionRuntimeSelection `json:"selected,omitempty"`
	Reason          string                   `json:"reason"`
	ReturnState     string                   `json:"return_state"`
	Until           time.Time                `json:"until,omitzero"`
	Tried           []SessionLimitedRoute    `json:"tried"`
	Index           int                      `json:"index"`
	Digest          string                   `json:"digest"`
	NextSelectionAt time.Time                `json:"next_selection_at,omitzero"`
	Revision        int64                    `json:"revision,omitzero"`
}

type SessionLimitedRoute struct {
	Provider string    `json:"provider"`
	Model    string    `json:"model,omitempty"`
	Reset    time.Time `json:"reset,omitzero"`
	Proxy    bool      `json:"proxy,omitzero"`
}

func (f *SessionLimitFallback) Clone() *SessionLimitFallback {
	if f == nil {
		return nil
	}
	c := *f
	c.OriginalRoute = CloneSessionAcceptedRoute(f.OriginalRoute)
	c.Original = CloneSessionRuntimeSelection(f.Original)
	c.Selected = CloneSessionRuntimeSelection(f.Selected)
	c.Tried = slices.Clone(f.Tried)
	return &c
}
