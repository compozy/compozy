// Package agentimport previews and imports local agent definitions for the operator.
package agentimport

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
)

var (
	ErrInvalid     = errors.New("invalid_request")
	ErrChanged     = errors.New("import_changed")
	ErrConflict    = errors.New("agent_import_conflict")
	ErrUnavailable = errors.New("service_unavailable")
	ErrExpired     = errors.New("not_found")
)

type Source interface {
	ID() string
	Detect(context.Context) ([]Candidate, error)
	Read(context.Context, Candidate) (Bundle, error)
}

type Candidate struct {
	ID                           string `json:"id"`
	Product                      string `json:"product"`
	Name                         string `json:"name"`
	root, folder, key, workspace string
}

type Sources struct {
	Computer string      `json:"computer"`
	Sources  []Candidate `json:"sources"`
}

type PlanRequest struct {
	SourceID string `json:"source_id"`
	Name     string `json:"name,omitempty"`
}

type ApplyRequest struct {
	Digest    string   `json:"digest"`
	Selection []string `json:"selection"`
}

type AgentImportItem struct {
	ID          string              `json:"id"`
	Kind        string              `json:"kind"`
	Title       string              `json:"title"`
	Entered     bool                `json:"entered"`
	Selected    bool                `json:"selected"`
	Selectable  bool                `json:"selectable"`
	Reason      string              `json:"reason"`
	SecretLines int                 `json:"secret_lines"`
	Text        string              `json:"text,omitempty"`
	Rule        string              `json:"rule,omitempty"`
	Schedule    *model.ScheduleSpec `json:"schedule,omitempty"`
}

type ImportPlan struct {
	ID          string            `json:"id"`
	Digest      string            `json:"digest"`
	Agent       string            `json:"agent"`
	Source      Candidate         `json:"source"`
	Items       []AgentImportItem `json:"items"`
	SecretLines int               `json:"secret_lines"`
	ExpiresAt   time.Time         `json:"expires_at"`
}

type Result struct {
	CatalogPending    bool     `json:"catalog_pending,omitzero"`
	ProvenancePending bool     `json:"provenance_pending,omitzero"`
	Agent             string   `json:"agent"`
	PausedRoutines    int      `json:"paused_routines"`
	FailedRoutines    []string `json:"failed_routines"`
	SourceMayStillRun bool     `json:"source_may_still_run"`
}

type entry struct {
	omitted                        int
	kind, title, body, key, reason string
	date                           time.Time
	schedule                       *model.ScheduleSpec
}

type Bundle struct {
	Source  Candidate
	entries []entry
	digest  string
}

type Target struct {
	Heartbeat    bool
	Skills       map[string]bool
	generation   string
	Name, Memory string
	Imported     map[string]string
	Date         time.Time
}
