package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/journal"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

type browserJournal struct {
	pool   *workspacedb.Pool
	days   int
	mu     sync.Mutex
	scopes map[journal.Scope]time.Time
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
	db, err := w.Database(ctx, s)
	if err != nil {
		return err
	}
	nullable := func(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
	n, err := sqlcgen.New(db).InsertBrowserJournalEntry(ctx, sqlcgen.InsertBrowserJournalEntryParams{
		ID:         e.ID,
		ProfileID:  s.ProfileID,
		TabID:      e.TabID,
		ActorID:    e.ActorID,
		ActorKind:  string(e.ActorKind),
		SessionID:  nullable(e.SessionID),
		LoopRunID:  nullable(e.LoopRunID),
		Kind:       e.Kind,
		Url:        e.URL,
		Summary:    e.Summary,
		ArtifactID: nullable(e.ArtifactID),
		CreatedAt:  e.CreatedAt,
	})
	if err == nil && n != 1 {
		return sql.ErrNoRows
	}
	return err
}

func (w *journalWorkspace) DeleteEntry(ctx context.Context, tx *sql.Tx, s journal.Scope, id string) error {
	_, err := sqlcgen.New(tx).
		DeleteBrowserJournalEntry(ctx, sqlcgen.DeleteBrowserJournalEntryParams{ProfileID: s.ProfileID, ID: id})
	return err
}
func (w *journalWorkspace) DeleteArtifact(ctx context.Context, tx *sql.Tx, s journal.Scope, id string) error {
	q := sqlcgen.New(tx)
	row, err := q.GetBrowserArtifact(ctx, sqlcgen.GetBrowserArtifactParams{ProfileID: s.ProfileID, ID: id})
	if err != nil {
		return err
	}
	n, err := q.DeleteBrowserArtifact(ctx, sqlcgen.DeleteBrowserArtifactParams{ProfileID: s.ProfileID, ID: id})
	if err == nil && n == 1 {
		w.pending = append(w.pending, row.Path)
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
	row, err := sqlcgen.New(db.DB()).
		GetBrowserArtifact(ctx, sqlcgen.GetBrowserArtifactParams{ProfileID: s.ProfileID, ID: id})
	if err != nil {
		return nil, err
	}
	if row.MimeType != "image/png" {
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
func (j *browserJournal) store(a browser.Actor) journal.JournalStore {
	j.Watch(a)
	return journal.JournalStore{
		Scope:      scopeOf(a),
		Repository: journal.SQLite{Workspace: &journalWorkspace{pool: j.pool}},
	}
}

func (j *browserJournal) Record(
	ctx context.Context,
	a browser.Actor,
	t browser.TabSnapshot,
	values *browser.RedactedValues,
	op, artifact string,
) error {
	s := j.store(a)
	s.Values = values
	e := journal.Entry{
		ID:         "bjr_" + rand.Text(),
		TabID:      t.TabID,
		ProfileID:  a.ProfileID,
		ActorKind:  a.Kind,
		ActorID:    a.ID,
		LoopRunID:  a.LoopRunID,
		URL:        t.URL,
		Kind:       op,
		Summary:    op,
		ArtifactID: artifact,
		CreatedAt:  time.Now().UnixMilli(),
	}
	if a.Kind == browser.ActorAgent {
		e.SessionID = a.ID
	}
	return s.Record(ctx, t.BrowserProfile, e)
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
	j.mu.Unlock()
	var result error
	for _, scope := range due {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if err := j.prune(ctx, scope, now); err != nil {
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

func (j *browserJournal) prune(ctx context.Context, s journal.Scope, now time.Time) error {
	w := &journalWorkspace{pool: j.pool}
	p := journal.JournalPruner{Retention: journal.SQLite{Workspace: w}, Days: j.days}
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
