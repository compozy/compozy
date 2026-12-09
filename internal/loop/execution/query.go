package execution

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 200

	// MinTZOffsetMinutes and MaxTZOffsetMinutes bound explicit summary timezone offsets (UTC-14..UTC+14).
	MinTZOffsetMinutes = -840
	MaxTZOffsetMinutes = 840
)

// Position is the stable keyset-pagination coordinate ordered by (queued_at DESC, id DESC).
type Position struct {
	QueuedAt time.Time
	ID       string
}

type cursor struct {
	Version  int
	Query    Query
	Position Position
}

func (s Scope) Normalize() (Scope, error) {
	s.ReadScope.ProfileID = strings.TrimSpace(s.ReadScope.ProfileID)
	s.WorkspaceID = strings.TrimSpace(s.WorkspaceID)
	if err := s.ReadScope.Validate(); err != nil {
		return Scope{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if s.AllWorkspaces && s.WorkspaceID != "" || !s.AllWorkspaces && len(s.WorkspaceIDs) != 0 {
		return Scope{}, fmt.Errorf("%w: conflicting workspace filters", ErrValidation)
	}
	ids := make([]string, 0, len(s.WorkspaceIDs))
	for _, id := range s.WorkspaceIDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	s.WorkspaceIDs = slices.Compact(ids)
	return s, nil
}

func (k Key) Normalize() (Key, error) {
	scope, err := (Scope{ReadScope: k.ReadScope, WorkspaceID: k.WorkspaceID}).Normalize()
	if err != nil {
		return Key{}, err
	}
	k.ReadScope, k.WorkspaceID = scope.ReadScope, scope.WorkspaceID
	k.RunID, k.ExecutionID = strings.TrimSpace(k.RunID), strings.TrimSpace(k.ExecutionID)
	if k.RunID == "" || k.ExecutionID == "" {
		return Key{}, fmt.Errorf("%w: run and execution ids are required", ErrValidation)
	}
	return k, nil
}

func (q SummaryQuery) Normalize() (SummaryQuery, error) {
	scope, err := q.Scope.Normalize()
	if err != nil {
		return SummaryQuery{}, err
	}
	q.Scope = scope
	if !q.EndedSince.IsZero() {
		q.EndedSince = q.EndedSince.UTC()
	}
	if q.TZOffsetMinutes != nil {
		offset := *q.TZOffsetMinutes
		if offset < MinTZOffsetMinutes || offset > MaxTZOffsetMinutes {
			return SummaryQuery{}, fmt.Errorf(
				"%w: tz_offset_minutes must be between %d and %d",
				ErrValidation, MinTZOffsetMinutes, MaxTZOffsetMinutes,
			)
		}
		q.TZOffsetMinutes = new(offset)
	}
	return q, nil
}

func (q Query) Normalize() (Query, *Position, error) {
	scope, err := q.Scope.Normalize()
	if err != nil {
		return Query{}, nil, err
	}
	q.Scope = scope
	q.RunID, q.NodeID = strings.TrimSpace(q.RunID), strings.TrimSpace(q.NodeID)
	q.Status = Status(strings.TrimSpace(string(q.Status)))
	if !q.EndedSince.IsZero() {
		q.EndedSince = q.EndedSince.UTC()
	}
	q.Kinds = slices.Clone(q.Kinds)
	for i, kind := range q.Kinds {
		q.Kinds[i] = Kind(strings.TrimSpace(string(kind)))
		if !q.Kinds[i].Valid() {
			return Query{}, nil, fmt.Errorf("%w: invalid execution kind", ErrValidation)
		}
	}
	slices.Sort(q.Kinds)
	q.Kinds = slices.Compact(q.Kinds)
	if q.Status != "" && !q.Status.Valid() {
		return Query{}, nil, fmt.Errorf("%w: invalid execution status", ErrValidation)
	}
	if q.Limit < 0 || q.Limit > MaxPageSize {
		return Query{}, nil, fmt.Errorf("%w: limit must be between 1 and %d", ErrValidation, MaxPageSize)
	}
	if q.Limit == 0 {
		q.Limit = DefaultPageSize
	}
	q.Cursor = strings.TrimSpace(q.Cursor)
	if q.Cursor == "" {
		return q, nil, nil
	}
	position, err := q.decodeCursor()
	return q, position, err
}

func (q Query) filters() Query {
	q.Limit, q.Cursor = 0, ""
	return q
}

func (q Query) decodeCursor() (*Position, error) {
	raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
	if err != nil || len(raw) > 16*1024 {
		return nil, fmt.Errorf("%w: invalid execution cursor", ErrValidation)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var value cursor
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("%w: invalid execution cursor", ErrValidation)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("%w: invalid execution cursor", ErrValidation)
	}
	filter := q.filters()
	if value.Version != 1 || value.Position.QueuedAt.IsZero() || strings.TrimSpace(value.Position.ID) == "" ||
		value.Query.ReadScope != filter.ReadScope || value.Query.WorkspaceID != filter.WorkspaceID ||
		value.Query.AllWorkspaces != filter.AllWorkspaces || !slices.Equal(value.Query.WorkspaceIDs, filter.WorkspaceIDs) ||
		value.Query.RunID != filter.RunID || value.Query.NodeID != filter.NodeID ||
		!slices.Equal(value.Query.Kinds, filter.Kinds) || value.Query.Status != filter.Status ||
		!value.Query.EndedSince.Equal(filter.EndedSince) || value.Query.Limit != 0 || value.Query.Cursor != "" {
		return nil, fmt.Errorf("%w: execution cursor does not match filters", ErrValidation)
	}
	return &value.Position, nil
}

// NewList builds one bounded keyset page and encodes NextCursor when len(records) > q.Limit.
func NewList(q Query, records []Record, total int64) (List, error) {
	page := Page{Total: total, Limit: q.Limit, HasMore: len(records) > q.Limit}
	if page.HasMore {
		records = records[:q.Limit]
		last := records[len(records)-1]
		raw, err := json.Marshal(
			cursor{Version: 1, Query: q.filters(), Position: Position{QueuedAt: last.QueuedAt, ID: last.ID}},
		)
		if err != nil {
			return List{}, fmt.Errorf("encode execution cursor: %w", err)
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	if records == nil {
		records = []Record{}
	}
	return List{Executions: records, Page: page}, nil
}
