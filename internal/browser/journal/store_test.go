package journal

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

type rows struct {
	entries []Entry
	assets  map[string]int64
}

func (r *rows) Insert(_ context.Context, _ Scope, e Entry) error {
	r.entries = append(r.entries, e)
	return nil
}
func (r *rows) Scan(_ context.Context, s Scope, f Filter, p Position, n int) ([]Entry, error) {
	var page []Entry
	for _, e := range r.entries {
		if e.ProfileID != s.ProfileID || !f.Matches(e) ||
			p.ID != "" && (e.CreatedAt > p.CreatedAt || e.CreatedAt == p.CreatedAt && e.ID >= p.ID) {
			continue
		}
		page = append(page, e)
		if len(page) == n {
			break
		}
	}
	return page, nil
}
func (r *rows) OpenPNG(_ context.Context, _ Scope, id string) (io.ReadCloser, error) {
	if _, ok := r.assets[id]; !ok {
		return nil, errors.New("missing asset")
	}
	return io.NopCloser(strings.NewReader("image")), nil
}
func (r *rows) PruneTransaction(_ context.Context, _ Scope, run func(PruneTx) error) error {
	return run(r)
}
func (r *rows) DeleteEntriesBefore(_ context.Context, ms int64) error {
	r.entries = slices.DeleteFunc(r.entries, func(e Entry) bool { return e.CreatedAt < ms })
	return nil
}
func (r *rows) DeleteUnreferencedBefore(_ context.Context, ms int64) error {
	for id, at := range r.assets {
		if at <= ms && !slices.ContainsFunc(r.entries, func(e Entry) bool { return e.ArtifactID == id }) {
			delete(r.assets, id)
		}
	}
	return nil
}

type retentionWorkspace struct {
	Workspace
	db *workspacedb.DB
}

func (w retentionWorkspace) Database(context.Context, Scope) (*sql.DB, error) {
	return w.db.DB(), nil
}

func (retentionWorkspace) DeleteEntry(ctx context.Context, tx *sql.Tx, scope Scope, id string) error {
	return workspacedb.DeleteBrowserJournalEntry(ctx, tx, scope.ProfileID, id)
}

func (retentionWorkspace) DeleteArtifact(ctx context.Context, tx *sql.Tx, scope Scope, id string) error {
	_, err := workspacedb.DeleteBrowserJournalArtifact(ctx, tx, scope.ProfileID, id)
	return err
}

func TestJournalStore(t *testing.T) {
	t.Parallel()
	t.Run("Should enforce persistence scope and keep cursor filters across tied timestamps", func(t *testing.T) {
		t.Parallel()
		db := &rows{}
		s := Store{Scope{"p", "ws"}, db, nil}
		e := Entry{ID: "d", TabID: "a", Kind: "act", SessionID: "s", CreatedAt: 10}
		if err := s.Record(
			t.Context(),
			"incognito",
			e,
		); !errors.Is(err, &browser.Error{Code: browser.ErrorCodeIncognitoPersistenceDenied}) ||
			len(db.entries) > 0 {
			t.Fatal(err)
		}
		if err := s.Export(t.Context(), "incognito", browser.JournalExportRequest{}, io.Discard); err == nil {
			t.Fatal("incognito export")
		}
		for _, id := range []string{"d", "c", "b", "a"} {
			e.ID = id
			e.TabID = "a"
			if id == "d" {
				e.TabID = "other"
			}
			if err := s.Record(t.Context(), "default", e); err != nil {
				t.Fatal(err)
			}
		}
		q := browser.JournalListRequest{
			TabID:     "a",
			SessionID: "s",
			Kind:      "act",
			Since:     time.UnixMilli(9),
			Until:     time.UnixMilli(10),
			Limit:     2,
		}
		page, err := s.List(t.Context(), q)
		if err != nil || len(page.Entries) != 2 || page.Entries[0].ID != "c" || page.NextCursor == "" {
			t.Fatal(page, err)
		}
		q.Cursor = page.NextCursor
		page, err = s.List(t.Context(), q)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].ID != "a" || page.NextCursor != "" {
			t.Fatal(page, err)
		}
		q.SessionID = "other"
		if _, err = s.List(t.Context(), q); err == nil {
			t.Fatal("cursor crossed filters")
		}
	})
	t.Run("Should filter the full SQLite history before pagination and count only public rows", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := workspacedb.Open(
			ctx,
			workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: "ws-browser", WorkspaceRoot: t.TempDir()},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		if err := db.SaveBrowserTab(
			ctx,
			workspacedb.BrowserTab{
				ID:                    "private",
				ProfileID:             "p",
				BrowserProfile:        "incognito",
				TaintedSecretRefsJSON: "[]",
				ViewportJSON:          "{}",
				LastURL:               "about:blank",
			},
			true,
		); err != nil {
			t.Fatal(err)
		}
		end := time.Date(2026, 1, 1, 15, 4, 0, 0, time.UTC)
		stamp := end.Add(time.Minute - time.Millisecond).UnixMilli()
		for _, row := range []workspacedb.BrowserJournalEntry{
			{ID: "x", ProfileID: "foreign", TabID: "tab", CreatedAt: stamp},
			{ID: "w", ProfileID: "p", TabID: "private", CreatedAt: stamp},
			{ID: "v", ProfileID: "p", TabID: "tab", CreatedAt: stamp + 1},
			{ID: "d", ProfileID: "p", TabID: "tab", CreatedAt: stamp, Summary: "100X1"},
			{ID: "c", ProfileID: "p", TabID: "tab", CreatedAt: stamp, Summary: "Página de gestão"},
			{
				ID: "b", ProfileID: "p", TabID: "tab", CreatedAt: stamp, TabTitle: "100%_Match",
				Kind: "act", Summary: "Could not click.", Outcome: "failed", ErrorCode: "stale_ref",
			},
			{ID: "a", ProfileID: "p", TabID: "tab", CreatedAt: stamp, Summary: "100%_match", Kind: "error"},
		} {
			row.ActorKind = "agent"
			row.ActorID = "session"
			row.SessionID = "session"
			if err := db.InsertBrowserJournalEntry(ctx, row); err != nil {
				t.Fatal(err)
			}
		}
		repo := SQLite{Workspace: retentionWorkspace{db: db}}
		store := Store{Scope: Scope{"p", "ws-browser"}, Repository: repo}
		req := browser.JournalListRequest{ActorKind: browser.ActorAgent, Until: end, Limit: 1}
		facets, err := repo.Facets(ctx, store.Scope, req)
		if err != nil || len(facets.Tabs) != 1 || facets.Tabs[0].Count != 4 || len(facets.Actors) != 1 {
			t.Fatal(facets, err)
		}
		if !slices.Equal(facets.Outcomes, []browser.JournalFacet{
			{Value: "failed", Label: "failed", Count: 2},
			{Value: "ok", Label: "ok", Count: 2},
		}) {
			t.Fatal(facets.Outcomes)
		}
		req.Outcome = "failed"
		facets, err = repo.Facets(ctx, store.Scope, req)
		if err != nil || len(facets.Outcomes) != 1 || facets.Outcomes[0].Value != "failed" ||
			facets.Outcomes[0].Count != 2 || len(facets.Tabs) != 1 || facets.Tabs[0].Count != 2 {
			t.Fatal(facets, err)
		}
		failed, err := store.List(ctx, req)
		if err != nil || len(failed.Entries) != 1 || failed.Entries[0].ID != "b" || failed.NextCursor == "" {
			t.Fatal(failed, err)
		}
		var buf bytes.Buffer
		export := browser.JournalExportRequest{JournalListRequest: req, Format: "json-zip"}
		if err := store.Export(ctx, "default", export, &buf); err != nil {
			t.Fatal(err)
		}
		archive, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := fs.ReadFile(archive, "journal.json")
		if err != nil {
			t.Fatal(err)
		}
		var exported []Entry
		if err := json.Unmarshal(doc, &exported); err != nil || len(exported) != 2 ||
			exported[0].ID != "b" || exported[0].Kind != "act" || exported[0].Outcome != "failed" ||
			exported[1].ID != "a" || exported[1].Kind != "error" || exported[1].Outcome != "failed" {
			t.Fatal(exported, err)
		}
		req.Outcome, req.Q = "", "100%_match"
		page, err := store.List(ctx, req)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].ID != "b" ||
			page.Entries[0].ErrorCode != "stale_ref" ||
			page.NextCursor == "" {
			t.Fatal(page, err)
		}
		req.Cursor = page.NextCursor
		page, err = store.List(ctx, req)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].ID != "a" || page.Entries[0].Outcome != "failed" {
			t.Fatal(page, err)
		}
		req.Outcome = "failed"
		if _, err = store.List(ctx, req); err == nil {
			t.Fatal("cursor crossed outcomes")
		}
		req.Outcome, req.Q = "", "other"
		if _, err = store.List(ctx, req); err == nil {
			t.Fatal("cursor crossed searches")
		}
		req.Cursor = ""
		for _, search := range []string{"gestao", "PÁGINA", "pagina de GESTÃO"} {
			req.Q = search
			page, err = store.List(ctx, req)
			if err != nil || len(page.Entries) != 1 || page.Entries[0].ID != "c" {
				t.Fatal(search, page, err)
			}
		}
		req.Cursor, req.Outcome = "", "error"
		if _, err = store.List(ctx, req); err == nil {
			t.Fatal("accepted an event kind as an outcome")
		}
	})
	t.Run("Should list committed visits from this profile and exclude passive rows", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := workspacedb.Open(
			ctx,
			workspacedb.Options{HomeDir: t.TempDir(), WorkspaceID: "ws-visits", WorkspaceRoot: t.TempDir()},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		for _, row := range []workspacedb.BrowserJournalEntry{
			{ID: "first", ProfileID: "p", TabID: "tab", Kind: "open", Outcome: "ok", URL: "https://one.test", CreatedAt: 5},
			{ID: "second", ProfileID: "p", TabID: "tab", Kind: "navigate", Outcome: "ok", URL: "https://one.test", TabTitle: "One", CreatedAt: 10},
			{ID: "error", ProfileID: "p", TabID: "tab", Kind: "navigate", Outcome: "failed", URL: "https://two.test", CreatedAt: 12},
			{ID: "resize", ProfileID: "p", TabID: "tab", Kind: "act", Outcome: "ok", URL: "https://three.test", CreatedAt: 15},
			{ID: "other", ProfileID: "other", TabID: "tab", Kind: "open", Outcome: "ok", URL: "https://four.test", CreatedAt: 19},
		} {
			if err := db.InsertBrowserJournalEntry(ctx, row); err != nil {
				t.Fatal(err)
			}
		}
		visits, err := db.ListCommittedBrowserVisits(ctx, "p")
		if err != nil || len(visits) != 1 || visits[0].URL != "https://one.test" || visits[0].Title != "One" ||
			visits[0].VisitedAt != 10 {
			t.Fatal(visits, err)
		}
	})
	t.Run("Should stop an export on cancellation, a missing image or an exhausted byte budget", func(t *testing.T) {
		t.Parallel()
		store := Store{
			Scope:      Scope{"p", "ws"},
			Repository: &rows{entries: []Entry{{ProfileID: "p", TabID: "t", ID: "id", ArtifactID: "bart_1"}}},
		}
		req := browser.JournalExportRequest{Format: "json-zip"}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := store.Export(ctx, "default", req, io.Discard); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err := store.Export(t.Context(), "default", req, io.Discard); err == nil {
			t.Fatal("missing image")
		}
		budget := int64(128)
		dst := exportWriter{t.Context(), io.Discard, &budget}
		if err := writeEntry(
			dst,
			exportedEntry{Summary: strings.Repeat("x", 1024)},
			false,
			true,
		); !errors.Is(
			err,
			&browser.Error{Code: browser.ErrorCodeResultTooLarge},
		) {
			t.Fatal(err)
		}
	})
	t.Run("Should export all pages and deduplicate local image links after redaction", func(t *testing.T) {
		t.Parallel()
		db := &rows{assets: map[string]int64{"bart_1": 1}}
		values := &browser.RedactedValues{}
		values.Register("private")
		s := Store{Scope{"p", "ws"}, db, values}
		for _, id := range []string{"b", "a"} {
			err := s.Record(
				t.Context(),
				"default",
				Entry{
					ID:         id,
					TabID:      "tab",
					ArtifactID: "bart_1",
					Summary:    "private /api/workspaces/ws/browser-artifacts/bart_1",
					Detail:     json.RawMessage(`{"note":"private"}`),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, format := range []string{"markdown-zip", "json-zip"} {
			var buf bytes.Buffer
			req := browser.JournalExportRequest{Format: format, Limit: 1}
			if err := s.Export(t.Context(), "default", req, &buf); err != nil {
				t.Fatal(err)
			}
			z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
			if err != nil || len(z.File) != 2 || z.File[0].Name != "assets/bart_1.png" {
				t.Fatal(err)
			}
			file, err := z.File[1].Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(file)
			if err = errors.Join(err, file.Close()); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("/api/workspaces/")) ||
				bytes.Count(data, []byte("assets/bart_1.png")) != 4 ||
				format == "json-zip" && !json.Valid(data) {
				t.Fatal("invalid portable document")
			}
		}
	})
	t.Run("Should prune expired SQLite artifacts only when no entry references them", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := workspacedb.Open(ctx, workspacedb.Options{
			HomeDir: t.TempDir(), WorkspaceID: "ws-browser", WorkspaceRoot: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		now := time.Unix(10000000, 0).UTC()
		for _, item := range []workspacedb.BrowserArtifact{
			{ID: "expired", ProfileID: "a", CreatedAt: now.UnixMilli() - 1, ExpiresAt: now.UnixMilli()},
			{ID: "active", ProfileID: "a", CreatedAt: 1, ExpiresAt: now.UnixMilli() + 1},
			{ID: "linked", ProfileID: "a", CreatedAt: 1, ExpiresAt: 2},
			{ID: "other", ProfileID: "b", CreatedAt: 1, ExpiresAt: 2},
		} {
			item.Kind = "screenshot"
			item.Path = item.ID
			if err := db.InsertBrowserArtifact(ctx, item); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.InsertBrowserJournalEntry(ctx, workspacedb.BrowserJournalEntry{
			ID: "entry", ProfileID: "a", ArtifactID: "linked", CreatedAt: now.UnixMilli(),
		}); err != nil {
			t.Fatal(err)
		}
		pruner := Pruner{Retention: SQLite{Workspace: retentionWorkspace{db: db}}, Days: 30}
		if err := pruner.Prune(ctx, Scope{"a", "ws-browser"}, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.GetBrowserArtifact(ctx, "a", "expired"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expired artifact error = %v", err)
		}
		for id, profile := range map[string]string{"linked": "a", "active": "a", "other": "b"} {
			if _, err := db.GetBrowserArtifact(ctx, profile, id); err != nil {
				t.Fatalf("artifact %s: %v", id, err)
			}
		}
	})
	t.Run("Should delete only old entries and expired orphan images", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(10000000, 0).UTC()
		cutoff := now.AddDate(0, 0, -30).UnixMilli()
		db := &rows{
			entries: []Entry{{CreatedAt: cutoff, ArtifactID: "live"}, {CreatedAt: 1, ArtifactID: "old"}},
			assets:  map[string]int64{"live": 1, "old": 1, "recent": now.UnixMilli() + 1, "expired": now.UnixMilli()},
		}
		p := Pruner{db, 30}
		if err := p.Prune(t.Context(), Scope{"p", "ws"}, now); err != nil {
			t.Fatal(err)
		}
		if len(db.entries) != 1 || len(db.assets) != 2 || db.assets["live"] != 1 ||
			db.assets["recent"] != now.UnixMilli()+1 {
			t.Fatal(db)
		}
	})
}
