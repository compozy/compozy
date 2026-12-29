package transcript

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

const (
	// ProjectionVersion identifies the deterministic transcript projection contract.
	// Changing existing part values requires a versioned repair because appends only write changed fields.
	ProjectionVersion = 6
	defaultPageLimit  = 200
	maxPageLimit      = 1000
)

var (
	// ErrProjectionCorrupt reports materialized transcript data that cannot be decoded.
	ErrProjectionCorrupt = errors.New("transcript: materialized projection is corrupt")
	// ErrProjectionIncompatible reports a projection produced by an unsupported contract version.
	ErrProjectionIncompatible = errors.New("transcript: materialized projection is incompatible")
)

// HistoryReader shares complete entries from the same projection and detail mode.
type HistoryReader interface {
	ReadEntry(ctx context.Context, generation int64, id string, sequence int64, details DetailMode,
		load func(context.Context) (Entry, error),
	) (Entry, error)
}

// PageQuery selects one bounded chronological window ending before a stable start cursor.
type PageQuery struct {
	History HistoryReader `json:"-"`
	Details DetailMode
	// AssignedSequence selects the one entry that owns an event, including late results.
	AssignedSequence int64
	// PartHeaders leaves out the text, title, input, output, data and error of streamed parts.
	// It needs AssignedSequence. Tool identity and presentation stay complete.
	PartHeaders      bool
	BeforeSequence   int64
	Limit            int
	MetadataOnly     bool
	ConversationTail bool
	// ThroughSequence reads the entries as they were at the inclusive cut.
	ThroughSequence *int64
}

// Normalize validates and applies bounded defaults to a page query.
func (q PageQuery) Normalize() (PageQuery, error) {
	if q.ConversationTail && (q.BeforeSequence != 0 || q.ThroughSequence != nil || q.MetadataOnly) {
		return PageQuery{}, errors.New("transcript: conversation tail cannot combine cursors or metadata-only reads")
	}
	if q.BeforeSequence < 0 {
		return PageQuery{}, errors.New("transcript: before sequence cannot be negative")
	}
	if q.ThroughSequence != nil && *q.ThroughSequence < 0 {
		return PageQuery{}, errors.New("transcript: through sequence cannot be negative")
	}
	if q.PartHeaders && q.AssignedSequence == 0 {
		return PageQuery{}, errors.New("transcript: part headers require an event assignment")
	}
	if q.AssignedSequence != 0 {
		if q.AssignedSequence < 0 || q.BeforeSequence != 0 || q.ThroughSequence != nil || q.ConversationTail ||
			q.MetadataOnly {
			return PageQuery{}, errors.New(
				"transcript: an event assignment requires a positive sequence and no other cursors",
			)
		}
		// The store reserves negative bounds for exact event assignments. Public cursors are positive.
		q.BeforeSequence = -q.AssignedSequence
		q.Limit = 1
	}
	if q.Limit < 0 || q.Limit > maxPageLimit {
		return PageQuery{}, fmt.Errorf("transcript: page limit must be between 0 and %d", maxPageLimit)
	}
	if q.Limit == 0 {
		q.Limit = defaultPageLimit
	}
	return q, nil
}

// Page is one bounded chronological transcript window.
type Page struct {
	Epoch              int64   `json:"-"`
	Entries            []Entry `json:"entries"`
	Generation         int64   `json:"generation"`
	MaxSequence        int64   `json:"max_sequence"`
	HasOlder           bool    `json:"has_older"`
	NextBeforeSequence int64   `json:"next_before_sequence,omitzero"`
	MessageCount       int     `json:"-"`
}

// ChangeQuery selects materialized entries updated after an event cursor.
type ChangeQuery struct {
	History       HistoryReader `json:"-"`
	Details       DetailMode
	PatchBase     *PatchBase
	AfterSequence int64
	Limit         int
}

// Normalize validates and applies bounded defaults to a change query.
func (q ChangeQuery) Normalize() (ChangeQuery, error) {
	if q.AfterSequence < 0 {
		return ChangeQuery{}, errors.New("transcript: after sequence cannot be negative")
	}
	if q.Limit < 0 || q.Limit > maxPageLimit {
		return ChangeQuery{}, fmt.Errorf("transcript: change limit must be between 0 and %d", maxPageLimit)
	}
	if q.Limit == 0 {
		q.Limit = defaultPageLimit
	}
	return q, nil
}

// ChangePage is one bounded set of entries shaped by events after a cursor.
type ChangePage struct {
	Epoch       int64   `json:"-"`
	MinSequence int64   `json:"min_sequence"`
	Entries     []Entry `json:"entries"`
	Generation  int64   `json:"generation"`
	MaxSequence int64   `json:"max_sequence"`
	HasMore     bool    `json:"has_more"`
	NextAfter   int64   `json:"next_after_sequence,omitzero"`
}

// Reader exposes proportional transcript page and change reads.
type Reader interface {
	TranscriptPage(context.Context, PageQuery) (Page, error)
	TranscriptChanges(context.Context, ChangeQuery) (ChangePage, error)
}

// RangeCounter counts visible entries without reading their message bodies.
type RangeCounter interface {
	TranscriptCountThrough(context.Context, int64) (int, error)
}

// ToolPartReader reads one tool call with its output and without the other parts of its turn. A
// provider can use a tool call ID again in a later turn, so the reader offers each call with the ID
// to accept, the latest first. The result is false when accept takes no call.
type ToolPartReader interface {
	TranscriptToolPart(
		ctx context.Context, toolCallID string, accept func(UIMessagePart) bool,
	) (UIMessagePart, bool, error)
}

// ProjectionState is the durable routing state for incremental projection.
type ProjectionState struct {
	Version        int
	Generation     int64
	ActiveEntryKey string
}

// EntryKind classifies one independently materialized transcript segment.
type EntryKind string

const (
	EntryKindAssistant  EntryKind = "assistant"
	EntryKindUser       EntryKind = "user"
	EntryKindSystem     EntryKind = "system"
	EntryKindMarker     EntryKind = "marker"
	EntryKindCompaction EntryKind = "compaction"
	EntryKindReport     EntryKind = "report"
	EntryKindComponent  EntryKind = "component"
)

// EntryIdentity is the stable metadata for one logical transcript segment.
type EntryIdentity struct {
	Key             string
	Kind            EntryKind
	LogicalID       string
	TurnID          string
	BaseMessageID   string
	MessageID       string
	StartSequence   int64
	UpdatedSequence int64
	Complete        bool
}

// ProjectionResolver resolves durable routing identities without replaying history.
type ProjectionResolver interface {
	EntryIdentity(context.Context, string) (EntryIdentity, bool, error)
	ToolEntryIdentity(context.Context, string) (EntryIdentity, bool, error)
	LatestAssistantIdentity(context.Context, string) (EntryIdentity, bool, error)
	ReplySourceEntryIdentity(context.Context, string) (EntryIdentity, bool, error)
	ComponentClaimEntryIdentity(context.Context, string) (EntryIdentity, bool, error)
}

// DecodedEvent caches the decoded representation of one SessionEvent between
// Projector.Assign and incremental EntryFold reduction.
type DecodedEvent struct {
	decoded *decodedStoredEvent
}

// Assignment binds one canonical event to its stable logical entry.
type Assignment struct {
	DecisionEntryKey string
	Entry            EntryIdentity
	CompletedKeys    []string
	ToolKey          string
	Decoded          *DecodedEvent
}

// ProjectionSegment is one complete rebuildable materialized entry.
type ProjectionSegment struct {
	Identity EntryIdentity
	Events   []store.SessionEvent
	Entry    *Entry
}
