package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// SurfaceActionRequest is one authenticated A2UI action from a renderer.
type SurfaceActionRequest struct {
	// Action is the A2UI renderer-to-agent action envelope.
	Action json.RawMessage `json:"action"`
	// ExpectedRevision is the surface revision the renderer observed.
	ExpectedRevision int `json:"expected_revision"`
	// IdempotencyKey deduplicates a retried action.
	IdempotencyKey string `json:"idempotency_key"`
}

// Validate checks the request envelope before any surface work happens.
func (r SurfaceActionRequest) Validate() error {
	if len(bytes.TrimSpace(r.Action)) == 0 {
		return errors.New("action is required")
	}
	if !json.Valid(r.Action) {
		return errors.New("action must be valid JSON")
	}
	if r.ExpectedRevision <= 0 {
		return errors.New("expected_revision must be a positive integer")
	}
	if strings.TrimSpace(r.IdempotencyKey) == "" {
		return errors.New("idempotency_key is required")
	}
	if len(r.IdempotencyKey) > 200 {
		return errors.New("idempotency_key is too long")
	}
	return nil
}
