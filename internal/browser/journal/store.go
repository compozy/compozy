// Package journal owns the scoped browser journal and offline exports.
package journal

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/searchtext"
)

type Entry struct {
	TabTitle   string                `json:"tab_title,omitempty"`
	ActorLabel string                `json:"actor_label,omitempty"`
	Outcome    browser.ActionOutcome `json:"outcome,omitempty"`
	ErrorCode  browser.ErrorCode     `json:"error_code,omitempty"`
	ID         string                `json:"id"`
	TabID      string                `json:"tab_id"`
	ProfileID  string                `json:"profile_id"`
	ActorKind  browser.ActorKind     `json:"actor_kind"`
	ActorID    string                `json:"actor_id"`
	SessionID  string                `json:"session_id,omitempty"`
	LoopRunID  string                `json:"loop_run_id,omitempty"`
	Kind       string                `json:"kind"`
	URL        string                `json:"url"`
	Summary    string                `json:"summary"`
	Detail     json.RawMessage       `json:"detail,omitempty"`
	ArtifactID string                `json:"artifact_id,omitempty"`
	DurationMS int64                 `json:"duration_ms"`
	CreatedAt  int64                 `json:"created_at"`
}

type Scope struct{ ProfileID, WorkspaceID string }
type Position struct {
	CreatedAt int64
	ID        string
}
type Page struct {
	Entries    []Entry
	NextCursor string
}
type Filter struct {
	TabID, SessionID, Kind, Q string
	ActorKind                 browser.ActorKind
	Outcome                   browser.ActionOutcome
	Since, Until              time.Time
}

func journalFilter(req browser.JournalListRequest) (Filter, error) {
	f := Filter{
		TabID:     req.TabID,
		SessionID: req.SessionID,
		Kind:      req.Kind,
		ActorKind: req.ActorKind,
		Outcome:   req.Outcome,
		Q:         searchtext.MatchKey(strings.TrimSpace(req.Q)),
		Since:     req.Since.UTC(),
		Until:     req.Until.UTC(),
	}
	switch f.ActorKind {
	case "", browser.ActorAgent, browser.ActorHuman, browser.ActorSystem, browser.ActorApp, browser.ActorExtension:
	default:
		return Filter{}, invalid()
	}
	switch f.Outcome {
	case "", "ok", "failed", "interrupted", "applied_unrecorded":
	default:
		return Filter{}, invalid()
	}
	if !f.Until.IsZero() && f.Until.Second() == 0 && f.Until.Nanosecond() == 0 {
		f.Until = f.Until.Add(time.Minute - time.Millisecond)
	}
	if len(strings.TrimSpace(req.Q)) > 1024 || !f.Until.IsZero() && f.Since.After(f.Until) {
		return Filter{}, invalid()
	}
	return f, nil
}

func (f Filter) Matches(e Entry) bool {
	if f.ActorKind != "" && f.ActorKind != e.ActorKind || f.Outcome != "" && f.Outcome != e.Outcome {
		return false
	}
	if f.Q != "" && !strings.Contains(searchtext.MatchKey(e.Summary), f.Q) &&
		!strings.Contains(searchtext.MatchKey(e.URL), f.Q) &&
		!strings.Contains(searchtext.MatchKey(e.TabTitle), f.Q) &&
		!strings.Contains(searchtext.MatchKey(e.ActorLabel), f.Q) {
		return false
	}
	return (f.TabID == "" || f.TabID == e.TabID) && (f.SessionID == "" || f.SessionID == e.SessionID) &&
		(f.Kind == "" || f.Kind == e.Kind) && (f.Since.IsZero() || e.CreatedAt >= f.Since.UnixMilli()) &&
		(f.Until.IsZero() || e.CreatedAt <= f.Until.UnixMilli())
}

// Repository uses the workspace database for scope. Scan returns filtered
// rows strictly before the cursor in descending (created_at, id) order.
// Insert checks the artifact foreign key and profile in the same transaction.
type Repository interface {
	Insert(context.Context, Scope, Entry) error
	Scan(context.Context, Scope, Filter, Position, int) ([]Entry, error)
	OpenPNG(context.Context, Scope, string) (io.ReadCloser, error)
}

type Store struct {
	Scope      Scope
	Repository Repository
	Values     *browser.RedactedValues
}

var artifactPattern = regexp.MustCompile(`^bart_[0-9A-Za-z]+$`)

func invalid() error {
	return &browser.Error{Code: browser.ErrorCodeInvalidRequest, Message: "The journal request is invalid."}
}
func persistent(profile string) error {
	if profile == "incognito" {
		return &browser.Error{
			Code:    browser.ErrorCodeIncognitoPersistenceDenied,
			Message: "Incognito tabs have no persistent journal.",
		}
	}
	return nil
}

func (s Store) scrub(e Entry) (Entry, error) {
	if e.ProfileID != s.Scope.ProfileID || e.ID == "" || e.TabID == "" ||
		e.ArtifactID != "" && !artifactPattern.MatchString(e.ArtifactID) {
		return Entry{}, invalid()
	}
	e.TabTitle = s.Values.Scrub(e.TabTitle)
	e.ActorLabel = s.Values.Scrub(e.ActorLabel)
	e.URL = s.Values.Scrub(e.URL)
	e.Summary = s.Values.Scrub(e.Summary)
	if len(e.Detail) > 0 {
		var detail browser.JournalDetail
		if err := json.Unmarshal(e.Detail, &detail); err != nil {
			// A legacy detail can contain a value outside the current action schema.
			e.Detail = nil
			return e, nil
		}
		detail.Action = s.Values.Scrub(detail.Action)
		detail.TargetRole = s.Values.Scrub(detail.TargetRole)
		detail.TargetName = s.Values.Scrub(detail.TargetName)
		e.Detail = nil
		if detail != (browser.JournalDetail{}) {
			raw, err := json.Marshal(detail)
			if err != nil {
				return Entry{}, err
			}
			e.Detail = raw
		}
	}
	return e, nil
}

func (s Store) Record(ctx context.Context, profile string, e Entry) error {
	if err := persistent(profile); err != nil {
		return err
	}
	if s.Scope.ProfileID == "" || profile == "" {
		return invalid()
	}
	if e.ProfileID == "" {
		e.ProfileID = s.Scope.ProfileID
	}
	e, err := s.scrub(e)
	if err != nil {
		return err
	}
	return s.Repository.Insert(ctx, s.Scope, e)
}

type cursor struct {
	Position
	Hash [sha256.Size]byte
}

func (s Store) List(ctx context.Context, req browser.JournalListRequest) (Page, error) {
	if req.Limit == 0 {
		req.Limit = 50
	}
	if s.Scope.ProfileID == "" || req.Limit < 1 || req.Limit > 200 || len(req.Cursor) > 2048 {
		return Page{}, invalid()
	}
	filter, err := journalFilter(req)
	if err != nil {
		return Page{}, err
	}
	identity, err := json.Marshal([]any{s.Scope, filter})
	if err != nil {
		return Page{}, err
	}
	hash := sha256.Sum256(identity)
	before := Position{ID: req.BeforeID, CreatedAt: req.BeforeTime}
	c := cursor{Position: before}
	if req.Cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(req.Cursor)
		if err != nil || json.Unmarshal(data, &c) != nil || c.Hash != hash || c.ID == "" {
			return Page{}, invalid()
		}
	}
	entries, err := s.Repository.Scan(ctx, s.Scope, filter, c.Position, req.Limit+1)
	if err != nil {
		return Page{}, err
	}
	c.Hash = hash
	return s.buildPage(entries, filter, c, req.Limit)
}

func (s Store) buildPage(entries []Entry, filter Filter, c cursor, limit int) (Page, error) {
	page := Page{Entries: make([]Entry, 0, limit)}
	for _, e := range entries {
		if !filter.Matches(e) || e.ProfileID != s.Scope.ProfileID ||
			c.ID != "" && (e.CreatedAt > c.CreatedAt || e.CreatedAt == c.CreatedAt && e.ID >= c.ID) {
			return Page{}, errors.New("browser journal query returned an inconsistent row")
		}
		if len(page.Entries) == limit {
			data, err := json.Marshal(c)
			if err != nil {
				return Page{}, err
			}
			page.NextCursor = base64.RawURLEncoding.EncodeToString(data)
			break
		}
		clean, err := s.scrub(e)
		if err != nil {
			return Page{}, err
		}
		page.Entries = append(page.Entries, clean)
		c.Position = Position{e.CreatedAt, e.ID}
	}
	return page, nil
}

// Retention uses one workspace transaction. DeleteUnreferenced must recheck
// references before deleting the artifact row and scheduling file cleanup.
type Retention interface {
	PruneTransaction(ctx context.Context, scope Scope, run func(PruneTx) error) error
}
type PruneTx interface {
	DeleteEntriesBefore(ctx context.Context, cutoffMS int64) error
	DeleteUnreferencedBefore(ctx context.Context, cutoffMS int64) error
}

type Pruner struct {
	Retention Retention
	Days      int
}

func (p Pruner) Prune(ctx context.Context, scope Scope, now time.Time) error {
	if p.Days < 1 || scope.ProfileID == "" {
		return invalid()
	}
	cutoff := now.UTC().AddDate(0, 0, -p.Days).UnixMilli()
	return p.Retention.PruneTransaction(ctx, scope, func(tx PruneTx) error {
		if err := tx.DeleteEntriesBefore(ctx, cutoff); err != nil {
			return err
		}
		return tx.DeleteUnreferencedBefore(ctx, now.UnixMilli())
	})
}
