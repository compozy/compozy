// Package agentoutput defines the evidence and the scoped catalog for an agent's work.
package agentoutput

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

const (
	Proven      = "proven"
	Declared    = "declared"
	PullRequest = "pull_request"
	MaxFiles    = 20
)

type File struct {
	Path, Digest, Proof string
	Size                int64
}

func (f File) Kind() string {
	switch strings.ToLower(filepath.Ext(f.Path)) {
	case ".md", ".html", ".pdf", ".docx", ".pptx", ".xlsx", ".csv":
		return "report"
	default:
		return "file"
	}
}

type Query struct {
	ProfileID, Agent                  string
	WorkspaceIDs                      []string
	Kind, Proof, Since, Until, Cursor string
	Limit                             int
}

var ErrFilter = errors.New("invalid delivery filter")

func (q *Query) Validate() error {
	if q.ProfileID == "" || strings.TrimSpace(q.Agent) == "" || q.Limit < 0 || q.Limit > 100 {
		return ErrFilter
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	switch q.Kind {
	case "", PullRequest, "report", "file":
	default:
		return ErrFilter
	}
	switch q.Proof {
	case "", Proven, Declared:
	default:
		return ErrFilter
	}
	return nil
}

func (q Query) Period(now time.Time) (from, to time.Time, err error) {
	if q.Until != "" {
		to, err = time.Parse(time.RFC3339, q.Until)
		if err != nil {
			return from, to, ErrFilter
		}
	}
	switch q.Since {
	case "", "all":
	case "7d", "30d":
		end := to
		if end.IsZero() {
			end = now
		}
		days := 7
		if q.Since == "30d" {
			days = 30
		}
		from = end.AddDate(0, 0, -days)
	default:
		from, err = time.Parse(time.RFC3339, q.Since)
		if err != nil {
			return from, to, ErrFilter
		}
	}
	if !to.IsZero() && !from.Before(to) {
		return from, to, ErrFilter
	}
	return from, to, nil
}

type DeliverySource struct {
	ProfileID      string `json:"profile_id"`
	WorkspaceID    string `json:"workspace_id"`
	WorkspaceName  string `json:"workspace_name"`
	Agent          string `json:"agent"`
	SessionID      string `json:"session_id,omitempty"`
	SessionTitle   string `json:"session_title"`
	SessionDeleted bool   `json:"session_deleted"`
	TurnID         string `json:"turn_id,omitempty"`
	Title          string `json:"title"`
	Proof          string `json:"proof"`
	ForgeAccount   string `json:"forge_account,omitempty"`
	At             string `json:"at"`
}

type Delivery struct {
	ID           string           `json:"id"`
	Kind         string           `json:"kind"`
	Title        string           `json:"title"`
	Ref          string           `json:"ref"`
	Proof        string           `json:"proof"`
	FirstAt      string           `json:"first_at"`
	LastAt       string           `json:"last_at"`
	FileState    string           `json:"file_state,omitempty"`
	PRState      string           `json:"pr_state,omitempty"`
	ObservedAt   string           `json:"observed_at,omitempty"`
	SessionCount int              `json:"session_count"`
	Sources      []DeliverySource `json:"sources"`
}

type DeliveryLabels struct {
	Proven      string `json:"proven"`
	Declared    string `json:"declared"`
	Unavailable string `json:"unavailable"`
}

func Labels(locale string) DeliveryLabels {
	if locale == "pt-BR" {
		return DeliveryLabels{
			Proven:      "Confirmado",
			Declared:    "Declarado pelo agente",
			Unavailable: "Não foi possível verificar o arquivo.",
		}
	}
	return DeliveryLabels{
		Proven:      "Confirmed",
		Declared:    "Stated by the agent",
		Unavailable: "Could not verify the file.",
	}
}

type Page struct {
	Labels     DeliveryLabels `json:"labels"`
	Items      []Delivery     `json:"items"`
	Total      int            `json:"total"`
	Confirmed  int            `json:"confirmed"`
	Declared   int            `json:"declared"`
	FilesSince string         `json:"files_since"`
	Limit      int            `json:"limit"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

type Reader interface {
	ListAgentDeliveries(context.Context, Query) (Page, error)
}

type Position struct {
	SessionID string
	Since     time.Time
	Sequence  int64
}

type Index interface {
	DeliveryPositions(ctx context.Context, sessionID, after string) ([]Position, error)
	SaveDeliveryFiles(ctx context.Context, pos Position, turnID, root string, at time.Time, files []File) error
}
