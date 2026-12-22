package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/journal"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type browserJournal struct {
	pool        *workspacedb.Pool
	days        func() int
	prunePurges func(context.Context, int64) error
	lastPurge   time.Time
	mu          sync.Mutex
	scopes      map[journal.Scope]time.Time
}

type journalWorkspace struct {
	pool    *workspacedb.Pool
	pending []string
}

func scopeOf(a browser.Actor) journal.Scope {
	return journal.Scope{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
}
func (w *journalWorkspace) database(ctx context.Context, s journal.Scope) (*workspacedb.DB, error) {
	return w.pool.Open(ctx, browser.WorkspaceStorageID(s.ProfileID, s.WorkspaceID))
}
func (w *journalWorkspace) Database(ctx context.Context, s journal.Scope) (*sql.DB, error) {
	db, err := w.database(ctx, s)
	if err != nil {
		return nil, err
	}
	return db.DB(), nil
}

func (w *journalWorkspace) Insert(ctx context.Context, s journal.Scope, e journal.Entry) error {
	db, err := w.database(ctx, s)
	if err != nil {
		return err
	}
	return db.InsertBrowserJournalEntry(ctx, workspacedb.BrowserJournalEntry{
		ID:         e.ID,
		ProfileID:  s.ProfileID,
		TabID:      e.TabID,
		ActorID:    e.ActorID,
		ActorKind:  string(e.ActorKind),
		SessionID:  e.SessionID,
		LoopRunID:  e.LoopRunID,
		Kind:       e.Kind,
		URL:        e.URL,
		Summary:    e.Summary,
		ArtifactID: e.ArtifactID,
		CreatedAt:  e.CreatedAt,
		TabTitle:   e.TabTitle, ActorLabel: e.ActorLabel, Outcome: string(e.Outcome), ErrorCode: string(e.ErrorCode),
		DetailJSON: string(e.Detail), DurationMS: e.DurationMS,
	})
}

func (w *journalWorkspace) DeleteEntry(ctx context.Context, tx *sql.Tx, s journal.Scope, id string) error {
	return workspacedb.DeleteBrowserJournalEntry(ctx, tx, s.ProfileID, id)
}

func (w *journalWorkspace) DeleteArtifact(ctx context.Context, tx *sql.Tx, s journal.Scope, id string) error {
	path, err := workspacedb.DeleteBrowserJournalArtifact(ctx, tx, s.ProfileID, id)
	if err == nil && path != "" {
		w.pending = append(w.pending, path)
	}
	return err
}

func journalPath(db *workspacedb.DB, path string) (string, string, error) {
	root := filepath.Join(filepath.Dir(db.Path()), "artifacts", "browser")
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", "", os.ErrPermission
	}
	return root, rel, nil
}

func (w *journalWorkspace) OpenPNG(ctx context.Context, s journal.Scope, id string) (io.ReadCloser, error) {
	db, err := w.database(ctx, s)
	if err != nil {
		return nil, err
	}
	row, err := db.GetBrowserArtifact(ctx, s.ProfileID, id)
	if err != nil {
		return nil, err
	}
	if row.MIMEType != "image/png" {
		return nil, os.ErrPermission
	}
	root, rel, err := journalPath(db, row.Path)
	if err != nil {
		return nil, err
	}
	return os.OpenInRoot(root, rel)
}

func (j *browserJournal) ForgetWorkspace(id string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for scope := range j.scopes {
		if scope.WorkspaceID == id {
			delete(j.scopes, scope)
		}
	}
}
func (j *browserJournal) Watch(a browser.Actor) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.scopes == nil {
		j.scopes = make(map[journal.Scope]time.Time)
	}
	s := scopeOf(a)
	if _, ok := j.scopes[s]; !ok {
		j.scopes[s] = time.Time{}
	}
}
func (j *browserJournal) store(a browser.Actor) journal.Store {
	j.Watch(a)
	return journal.Store{
		Scope:      scopeOf(a),
		Repository: journal.SQLite{Workspace: &journalWorkspace{pool: j.pool}},
	}
}

func (j *browserJournal) Record(
	ctx context.Context,
	a browser.Actor,
	t *browser.TabSnapshot,
	values *browser.RedactedValues,
	entry browser.JournalEntry,
) error {
	s := j.store(a)
	s.Values = values
	var detail json.RawMessage
	if entry.Detail != nil {
		data, err := json.Marshal(entry.Detail)
		if err != nil {
			return err
		}
		detail = data
	}
	return s.Record(ctx, t.BrowserProfile, journal.Entry{
		ID:         "bjr_" + rand.Text(),
		TabID:      t.TabID,
		ProfileID:  a.ProfileID,
		ActorKind:  a.Kind,
		ActorID:    a.ID,
		LoopRunID:  a.LoopRunID,
		SessionID:  entry.SessionID,
		TabTitle:   entry.TabTitle,
		ActorLabel: entry.ActorLabel,
		Kind:       entry.Kind,
		URL:        entry.URL,
		Summary:    entry.Summary,
		ArtifactID: entry.ArtifactID,
		DurationMS: entry.DurationMS,
		CreatedAt:  entry.CreatedAt.UnixMilli(),
		Detail:     detail,
		Outcome:    entry.Outcome,
		ErrorCode:  entry.ErrorCode,
	})
}

func (j *browserJournal) Facets(
	ctx context.Context,
	a browser.Actor,
	r browser.JournalListRequest,
) (browser.JournalFacets, error) {
	j.Watch(a)
	return (journal.SQLite{Workspace: &journalWorkspace{pool: j.pool}}).Facets(ctx, scopeOf(a), r)
}

func (j *browserJournal) List(
	ctx context.Context,
	a browser.Actor,
	r browser.JournalListRequest,
) (browser.JournalPage, error) {
	page, err := j.store(a).List(ctx, r)
	if err != nil {
		return browser.JournalPage{}, err
	}
	out := browser.JournalPage{Entries: make([]browser.JournalEntry, 0, len(page.Entries)), NextCursor: page.NextCursor}
	for _, e := range page.Entries {
		var detail *browser.JournalDetail
		if len(e.Detail) > 0 {
			var d browser.JournalDetail
			if json.Unmarshal(e.Detail, &d) == nil && d != (browser.JournalDetail{}) {
				detail = &d
			}
		}
		out.Entries = append(
			out.Entries,
			browser.JournalEntry{
				ID:         e.ID,
				TabID:      e.TabID,
				Kind:       e.Kind,
				Summary:    e.Summary,
				URL:        e.URL,
				ArtifactID: e.ArtifactID,
				CreatedAt:  time.UnixMilli(e.CreatedAt).UTC(),
				ActorKind:  e.ActorKind,
				ActorLabel: e.ActorLabel,
				SessionID:  e.SessionID,
				TabTitle:   e.TabTitle,
				DurationMS: e.DurationMS,
				Detail:     detail,
				Outcome:    e.Outcome,
				ErrorCode:  e.ErrorCode,
			},
		)
	}
	return out, nil
}

type browserArchive struct{ data bytes.Buffer }

func (b *browserArchive) Write(p []byte) (int, error) {
	if len(p) > 64<<20-b.data.Len() {
		return 0, &browser.Error{Code: browser.ErrorCodeResultTooLarge, Message: "Use a smaller journal time range."}
	}
	return b.data.Write(p)
}

func (j *browserJournal) Export(
	ctx context.Context,
	a browser.Actor,
	r browser.JournalExportRequest,
) (browser.JournalExport, error) {
	var dst browserArchive
	if err := j.store(a).Export(ctx, "default", r, &dst); err != nil {
		return browser.JournalExport{}, err
	}
	return browser.JournalExport{Format: r.Format, Content: dst.data.Bytes(), Artifacts: []string{}}, nil
}

func (j *browserJournal) Prune(ctx context.Context, now time.Time) error {
	j.mu.Lock()
	var due []journal.Scope
	for scope, last := range j.scopes {
		if now.Sub(last) >= time.Hour {
			due = append(due, scope)
		}
	}
	prunePurges := j.prunePurges != nil && now.Sub(j.lastPurge) >= time.Hour
	j.mu.Unlock()
	var result error
	days := j.days()
	if prunePurges && days > 0 {
		result = j.prunePurges(ctx, now.UTC().AddDate(0, 0, -days).UnixMilli())
		if result == nil {
			j.mu.Lock()
			j.lastPurge = now
			j.mu.Unlock()
		}
	}
	for _, scope := range due {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if err := j.prune(ctx, scope, now, days); err != nil {
			result = errors.Join(result, err)
			continue
		}
		j.mu.Lock()
		if _, ok := j.scopes[scope]; ok {
			j.scopes[scope] = now
		}
		j.mu.Unlock()
	}
	return result
}

func (j *browserJournal) prune(ctx context.Context, s journal.Scope, now time.Time, days int) error {
	w := &journalWorkspace{pool: j.pool}
	p := journal.Pruner{Retention: journal.SQLite{Workspace: w}, Days: days}
	if err := p.Prune(ctx, s, now); err != nil {
		return err
	}
	if len(w.pending) == 0 {
		return nil
	}
	db, err := w.database(ctx, s)
	if err != nil {
		return err
	}
	var result error
	for _, path := range w.pending {
		root, rel, err := journalPath(db, path)
		if err != nil {
			return err
		}
		dir, err := os.OpenRoot(root)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = dir.Remove(rel)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		result = errors.Join(result, err, dir.Close())
	}
	return result
}
