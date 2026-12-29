package transcript

import (
	"context"
	"slices"
)

// DetailMode selects the tool content of a transcript page or change.
type DetailMode uint8

const (
	DetailInline DetailMode = iota
	DetailReference
)

// ToolDetailReader reads one tool part and its revision from the same transaction.
type ToolDetailReader interface {
	TranscriptToolDetail(ctx context.Context, entryID, toolCallID string) (ToolDetail, bool, error)
}

// ToolDetail identifies the entry and part revisions of a complete tool call.
type ToolDetail struct {
	EntryID             string        `json:"entry_id"`
	Epoch               int64         `json:"epoch"`
	Generation          int64         `json:"generation"`
	UpdatedSequence     int64         `json:"updated_sequence"`
	PartUpdatedSequence int64         `json:"part_updated_sequence"`
	Part                UIMessagePart `json:"part"`
}

// ToolCardDetails preserves the facts of an omitted tool result.
type ToolCardDetails struct {
	UpdatedSequence int64          `json:"updated_sequence,omitzero"`
	Omitted         bool           `json:"omitted"`
	Bytes           int            `json:"bytes"`
	Outcome         string         `json:"outcome"`
	InputShortened  []string       `json:"input_shortened,omitempty"`
	Additions       *int           `json:"additions,omitempty"`
	Deletions       *int           `json:"deletions,omitempty"`
	Files           []ToolCardFile `json:"files,omitempty"`
	Page            *ToolCardPage  `json:"page,omitempty"`
	ExitCode        *int           `json:"exit_code,omitempty"`
	TerminalID      string         `json:"terminal_id,omitempty"`
	DurationMS      *float64       `json:"duration_ms,omitempty"`
	Signal          string         `json:"signal,omitempty"`
	StillRunning    *bool          `json:"still_running,omitempty"`
	Error           string         `json:"error,omitempty"`
	Images          []ToolImageRef `json:"images,omitempty"`
	Expandable      bool           `json:"expandable"`
}

// ToolCardFile reports the line counts for a file that the tool changed.
type ToolCardFile struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// ToolCardPage identifies the page of a browser step.
type ToolCardPage struct {
	TabID          string `json:"tab_id"`
	Title          string `json:"title,omitempty"`
	URL            string `json:"url,omitempty"`
	ArtifactID     string `json:"artifact_id,omitempty"`
	Ephemeral      bool   `json:"ephemeral,omitzero"`
	BrowserProfile string `json:"browser_profile,omitempty"`
}

// Clone copies all mutable card fields for a separate transcript reader.
func (d *ToolCardDetails) Clone() *ToolCardDetails {
	if d == nil {
		return nil
	}
	cloned := *d
	cloned.InputShortened = slices.Clone(d.InputShortened)
	cloned.Files = slices.Clone(d.Files)
	cloned.Images = slices.Clone(d.Images)
	cloned.Page = cloneCardValue(d.Page)
	cloned.Additions = cloneCardValue(d.Additions)
	cloned.Deletions = cloneCardValue(d.Deletions)
	cloned.ExitCode = cloneCardValue(d.ExitCode)
	cloned.DurationMS = cloneCardValue(d.DurationMS)
	cloned.StillRunning = cloneCardValue(d.StillRunning)
	return &cloned
}

func cloneCardValue[T any](value *T) *T {
	if value == nil {
		return nil
	}
	return new(*value)
}
