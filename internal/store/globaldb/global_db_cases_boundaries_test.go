package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

func TestCaseLedgerBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("Should serialize concurrent sightings into one case", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		var group sync.WaitGroup
		ids := make([]string, 2)
		errs := make([]error, 2)
		for i := range 2 {
			group.Go(func() {
				errs[i] = store.ExecuteWriteOperation(
					t.Context(),
					db.db,
					"concurrent sighting",
					func(ctx context.Context, tx *store.WriteTx) error {
						var err error
						ids[i], err = recordCaseSighting(ctx, sqlcgen.New(tx),
							cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID},
							cases.SignalSighting{Key: "concurrent"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
						return err
					},
				)
			})
		}
		group.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
		}
		if actual := len(ids[0]); actual == 0 {
			t.Fatalf("len(ids[0]) = %d, want nonzero", actual)
		}
		if actual := ids[1]; actual != ids[0] {
			t.Fatalf("ids[1] = %#v, want %#v", actual, ids[0])
		}
		snapshot, err := db.Cases().Load(t.Context(), ids[0])
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Summary.Origin.Signals); actual != 1 {
			t.Fatalf("len(snapshot.Summary.Origin.Signals) = %d, want %d", actual, 1)
		}
	})
	t.Run("Should delete only the workspace origin and cascade its ledger", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "case-space", filepath.Join(t.TempDir(), "space"))
		id := seedBoundaryCase(t, db, workspace, "case-delete")
		other := seedBoundaryCase(t, db, "", "case-retain")
		registerSubagentSession(
			t,
			db,
			workspace,
			"foreign-attempt-session",
			"",
			"",
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		)
		_, err := db.DB().
			ExecContext(t.Context(), `INSERT INTO case_attempts(id,case_id,kind,session_id,workspace_id,profile_id,last_status,started_at,ended_at)
			VALUES ('foreign-attempt',?,'pick','foreign-attempt-session',?,?,'completed','2026-01-01T00:00:00Z','2026-01-01T01:00:00Z')`, other, workspace, store.DefaultProfileID)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		_, err = db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET state='stopped' WHERE id='foreign-attempt-session'")
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if err := db.DeleteWorkspace(t.Context(), workspace); err != nil {
			t.Fatalf("db.DeleteWorkspace error = %v, want nil", err)
		}
		_, err = db.Cases().Load(t.Context(), id)
		if !errors.Is(err, cases.ErrNotFound) {
			t.Fatalf("err = %v, want %v", err, cases.ErrNotFound)
		}
		foreign, err := db.Cases().Load(t.Context(), other)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(foreign.Attempts); actual != 1 {
			t.Fatalf("len(foreign.Attempts) = %d, want %d", actual, 1)
		}
		if actual := foreign.Attempts[0].Deleted; !actual {
			t.Fatalf("foreign.Attempts[0].Deleted = %v, want true", actual)
		}
		if actual := cases.Assemble(&foreign).Gaps[0].Kind; actual != "session_deleted" {
			t.Fatalf("cases.Assemble(&foreign).Gaps[0].Kind = %#v, want %#v", actual, "session_deleted")
		}
		var aliases int
		if err := db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM case_keys WHERE case_id = ?", id).
			Scan(&aliases); err != nil {
			t.Fatalf("db.readDB.QueryRowContext error = %v, want nil", err)
		}
		if actual := aliases; actual != 0 {
			t.Fatalf("aliases = %v, want zero", actual)
		}
	})
	t.Run("Should keep reads free of summary and repair writes", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		id := seedBoundaryCase(t, db, "", "case-read")
		before, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		service := cases.NewService(db.Cases())
		access := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		_, err = service.List(t.Context(), cases.Query{Search: "case-read"}, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		_, err = service.Get(t.Context(), id, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		after, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := after; !reflect.DeepEqual(actual, before) {
			t.Fatalf("after = %#v, want %#v", actual, before)
		}
	})
	for _, mode := range []string{"non-snapshot", "same branch", "backfill", "renamed origin"} {
		t.Run("Should retain only the numbered origin as case evidence for "+mode, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, sessionID, at := subagentFixture(t)
			const repo = "github.com/alice/repo"
			const branch = "topic"
			link := store.SessionWorkLink{
				SessionID:   sessionID,
				WorkspaceID: workspace,
				Repository:  repo,
				Branch:      branch,
				PRNumber:    42,
				Provenance:  "user",
			}
			if mode == "same branch" {
				if _, err := db.DB().
					ExecContext(ctx, "UPDATE sessions SET branch = ? WHERE id = ?", branch, sessionID); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
				t.Fatal(err)
			}
			id := ""
			if mode != "backfill" {
				id = seedCaseLifecycleAttempt(t, db, workspace, sessionID, at, true)
			}
			save := func(key worktree.PullRequestKey, url, canonical string, number int, state string, seen time.Time) {
				t.Helper()
				if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
					Key: key, LookupState: "ok", AttemptAt: &seen,
					Facts: &worktree.ForgeStatus{
						Provider: "github", PRURL: url, CanonicalOrigin: canonical, PRNumber: &number,
						PRState: &state, Merged: new(state == "merged"), FetchedAt: &seen,
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
			parent := worktree.PullRequestKey{WorkspaceID: workspace, RepoKey: repo, Branch: branch}
			origin := parent
			origin.OriginOnly = true
			const otherURL = "https://github.com/acme/repo/pull/42"
			wantURL, canonical := "https://"+repo+"/pull/42", ""
			if mode == "renamed origin" {
				canonical = "github.com/alice/renamed"
				wantURL = "https://" + canonical + "/pull/42"
			}
			observed := at.Add(time.Hour)
			// A different remote, mismatched provider numbers, a stale response
			// and an unconfirmed parent must never supply the case outcome.
			foreign := parent
			foreign.RepoKey = "github.com/acme/repo"
			save(foreign, otherURL, "", 42, "merged", observed)
			save(parent, otherURL, "", 42, "merged", observed)
			save(origin, otherURL, "", 42, "merged", observed)
			save(origin, wantURL, canonical, 43, "merged", observed)
			save(origin, "https://"+repo+"/pull/43", "", 42, "merged", observed)
			save(origin, "https://"+repo+"/pull/43", "", 43, "merged", observed)
			save(origin, wantURL, canonical, 42, "merged", at.Add(-time.Minute))
			save(origin, wantURL, canonical, 42, "open", observed)
			save(parent, otherURL, "", 42, "merged", observed.Add(time.Minute))
			if id == "" {
				id = seedCaseLifecycleAttempt(t, db, workspace, sessionID, at, true)
				for range 4 {
					if err := db.Cases().Maintain(ctx, 100); err != nil {
						t.Fatal(err)
					}
				}
			}
			requireOrigin := func() {
				t.Helper()
				snapshot, err := db.Cases().Load(ctx, id)
				if err != nil || len(snapshot.Outcomes) != 1 {
					t.Fatalf("origin outcomes = %+v, error = %v", snapshot.Outcomes, err)
				}
				got := snapshot.Outcomes[0]
				if got.Evidence != "recorded" || got.URL != wantURL || got.Artifact == nil ||
					got.Artifact.Ref != "#42" || got.Artifact.State != "open" {
					t.Fatalf("expected the linked origin only, got %+v", got)
				}
			}
			requireOrigin()
			save(origin, wantURL, canonical, 42, "merged", at.Add(time.Minute))
			save(origin, wantURL, canonical, 42, "open", observed.Add(time.Minute))
			if mode == "non-snapshot" {
				save(origin, wantURL, canonical, 42, "merged", observed.Add(2*time.Minute))
				snapshot, err := db.Cases().Load(ctx, id)
				if err != nil || len(snapshot.Outcomes) != 2 ||
					!slices.ContainsFunc(snapshot.Outcomes, func(outcome cases.OutcomeRecord) bool {
						return outcome.URL == wantURL && outcome.Artifact != nil && outcome.Artifact.State == "merged"
					}) {
					t.Fatalf("updated origin outcomes = %+v, error = %v", snapshot.Outcomes, err)
				}
				return
			}
			if err := db.UnlinkSessionWork(ctx, link); err != nil {
				t.Fatal(err)
			}
			save(parent, otherURL, "", 42, "merged", observed.Add(2*time.Minute))
			save(origin, wantURL, canonical, 42, "merged", observed.Add(2*time.Minute))
			requireOrigin()
		})
	}

	t.Run("Should keep independent observation times for branch and origin sessions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "numbered", "", "", at)
		if err := db.Cases().queries.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
			ID: "origin", CaseID: id, Kind: "pick", SessionID: "numbered", ProfileID: store.DefaultProfileID,
			WorkspaceID: workspace, StartedAt: store.FormatTimestamp(at),
		}); err != nil {
			t.Fatal(err)
		}
		const repo = "github.com/example/project"
		if err := db.SaveSessionWorkLink(ctx, store.SessionWorkLink{
			WorkspaceID: workspace, SessionID: "numbered", Repository: repo, Branch: "delivery",
			PRNumber: 42, Provenance: "user",
		}, false); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, "UPDATE sessions SET branch='delivery' WHERE id=?", parent); err != nil {
			t.Fatal(err)
		}
		save := func(origin bool, state string, observed time.Time) {
			t.Helper()
			if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
				Key: worktree.PullRequestKey{
					WorkspaceID: workspace, RepoKey: repo, Branch: "delivery", OriginOnly: origin,
				},
				LookupState: "ok", Facts: &worktree.ForgeStatus{
					PRURL: "https://github.com/example/project/pull/42", PRNumber: new(42), PRState: &state,
					FetchedAt: &observed,
				},
			}); err != nil {
				t.Fatal(err)
			}
		}
		early, late := at.Add(time.Hour), at.Add(2*time.Hour)
		save(false, "merged", late)
		save(true, "open", early)
		maintainCaseLedger(t, db)
		snapshot, err := db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 2 {
			t.Fatalf("independent observations = %+v, error = %v", snapshot.Outcomes, err)
		}
		first, second := snapshot.Outcomes[0], snapshot.Outcomes[1]
		if first.AttemptID != "origin" || first.At != store.FormatTimestamp(early) || first.Artifact == nil ||
			first.Artifact.State != "open" || second.AttemptID == "origin" || second.At != store.FormatTimestamp(late) ||
			second.Artifact == nil || second.Artifact.State != "merged" {
			t.Fatalf("unexpected observations %+v", snapshot.Outcomes)
		}
		save(true, "merged", late)
		maintainCaseLedger(t, db)
		snapshot, err = db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 3 {
			t.Fatalf("shared observations = %+v, error = %v", snapshot.Outcomes, err)
		}
		var count int
		if err := db.readDB.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM case_facts WHERE outcome_kind='pull_request'",
		).Scan(&count); err != nil || count != 2 {
			t.Fatalf("fact count = %d, error = %v", count, err)
		}
	})
	t.Run("Should share a pull request fact without changing which attempts saw it", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		id := seedBoundaryCase(t, db, workspace, "mixed-links")
		registerSubagentSession(t, db, workspace, "linked", "", "", at)
		const repo = "github.com/example/project"
		if err := db.SaveSessionWorkLink(ctx, store.SessionWorkLink{
			WorkspaceID: workspace, SessionID: "linked", Repository: repo, Branch: "delivery", Provenance: "user",
		}, false); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, "UPDATE sessions SET branch='delivery' WHERE id=?", parent); err != nil {
			t.Fatal(err)
		}
		add := func(attempt, session string) {
			t.Helper()
			if err := db.Cases().queries.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
				ID: attempt, CaseID: id, Kind: "pick", SessionID: session, ProfileID: store.DefaultProfileID,
				WorkspaceID: workspace, StartedAt: store.FormatTimestamp(at),
			}); err != nil {
				t.Fatal(err)
			}
		}
		add("branch", parent)
		add("explicit", "linked")
		registerSubagentSession(t, db, workspace, "delayed-link", "", "", at)
		add("early-sibling", "delayed-link")
		observed := at.Add(time.Hour)
		entry := worktree.PullRequestEntry{
			Key:         worktree.PullRequestKey{WorkspaceID: workspace, RepoKey: repo, Branch: "delivery"},
			LookupState: "ok", Facts: &worktree.ForgeStatus{
				PRURL: "https://github.com/example/project/pull/42", PRState: new("open"), FetchedAt: &observed,
			},
		}
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		// One session had an attempt before the observation but no branch link yet.
		// A different session joined the case only after the observation.
		add("backdated", parent)
		registerSubagentSession(t, db, workspace, "new-session", "", "", at)
		add("new-attempt", "new-session")
		add("late-sibling", "delayed-link")
		if _, err := db.DB().ExecContext(ctx,
			"UPDATE sessions SET branch='delivery' WHERE id IN ('new-session','delayed-link')",
		); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		snapshot, err := db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 3 {
			t.Fatalf("initial outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
		var count int
		if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM case_facts WHERE outcome_kind='pull_request'").
			Scan(&count); err != nil ||
			count != 1 {
			t.Fatalf("shared fact count = %d, error = %v", count, err)
		}
		later := observed.Add(time.Hour)
		entry.Facts.FetchedAt = &later
		for range 2 {
			if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
				t.Fatal(err)
			}
		}
		snapshot, err = db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 6 {
			t.Fatalf("updated outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
		want := map[string]string{
			"branch": "derived", "explicit": "recorded", "early-sibling": "derived",
			"backdated": "derived", "new-attempt": "derived", "late-sibling": "derived",
		}
		for _, o := range snapshot.Outcomes {
			stamp := store.FormatTimestamp(observed)
			if o.AttemptID == "backdated" || o.AttemptID == "new-attempt" || o.AttemptID == "late-sibling" {
				stamp = store.FormatTimestamp(later)
			}
			if o.Evidence != want[o.AttemptID] || o.At != stamp || o.URL != entry.Facts.PRURL {
				t.Fatalf("unexpected attempt history %+v", o)
			}
			delete(want, o.AttemptID)
		}

		// An unchanged refresh creates no fact. It must still preserve the membership at that refresh.
		unchanged := later.Add(time.Hour)
		entry.Facts.FetchedAt = &unchanged
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		registerSubagentSession(t, db, workspace, "after-refresh", "", "", at)
		add("backdated-after-refresh", "after-refresh")
		if _, err := db.DB().ExecContext(ctx,
			"UPDATE sessions SET branch='delivery' WHERE id='after-refresh'",
		); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		snapshot, err = db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 6 {
			t.Fatalf("unchanged refresh outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
		if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM case_facts WHERE outcome_kind='pull_request'").
			Scan(&count); err != nil || count != 2 {
			t.Fatalf("fact count after unchanged refresh = %d, error = %v", count, err)
		}
		next := unchanged.Add(time.Hour)
		entry.Facts.FetchedAt = &next
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		snapshot, err = db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 7 ||
			!slices.ContainsFunc(snapshot.Outcomes, func(o cases.OutcomeRecord) bool {
				return o.AttemptID == "backdated-after-refresh" && o.At == store.FormatTimestamp(next) &&
					o.URL == entry.Facts.PRURL
			}) {
			t.Fatalf("next refresh outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
	})
	t.Run("Should retain a recorded pull request after its session disappears", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		id := seedBoundaryCase(t, db, workspace, "case-pr")
		if err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"case PR fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				if _, err := tx.ExecContext(
					ctx,
					"UPDATE sessions SET branch = 'case-change' WHERE id = ?",
					parent,
				); err != nil {
					return err
				}
				return sqlcgen.New(tx).InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
					ID:          "pick-pr",
					CaseID:      id,
					Kind:        "pick",
					SessionID:   parent,
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: workspace,
					AgentName:   "Coder",
					LastStatus:  "completed",
					StartedAt:   store.FormatTimestamp(at),
					EndedAt:     store.FormatTimestamp(at.Add(time.Minute)),
				})
			},
		); err != nil {
			t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
		}
		state := "open"
		entry := worktree.PullRequestEntry{
			Key: worktree.PullRequestKey{
				WorkspaceID: workspace,
				RepoKey:     "github.com/example/project",
				Branch:      "case-change",
			},
			LookupState: "ok",
			Facts: &worktree.ForgeStatus{
				PRURL:     "https://github.com/example/project/pull/1",
				PRState:   &state,
				FetchedAt: &at,
			},
		}
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		later := at.Add(time.Hour)
		entry.Facts.FetchedAt = &later
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		entry.Facts.FetchedAt = nil
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		snapshot, err := db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Outcomes); actual != 1 {
			t.Fatalf("len(snapshot.Outcomes) = %d, want %d", actual, 1)
		}
		if actual := snapshot.Outcomes[0].Artifact.Ref; actual != "#1" {
			t.Fatalf("snapshot.Outcomes[0].Artifact.Ref = %#v, want %#v", actual, "#1")
		}
		revision, updated := snapshot.Revision, snapshot.Summary.UpdatedAt
		for range 4 {
			if err := db.Cases().Maintain(t.Context(), 100); err != nil {
				t.Fatalf("db.Cases error = %v, want nil", err)
			}
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Outcomes); actual != 1 {
			t.Fatalf("len(snapshot.Outcomes) = %d, want %d", actual, 1)
		}
		if actual := snapshot.Revision; actual != revision {
			t.Fatalf("snapshot.Revision = %#v, want %#v", actual, revision)
		}
		if actual := snapshot.Summary.UpdatedAt; actual != updated {
			t.Fatalf("snapshot.Summary.UpdatedAt = %#v, want %#v", actual, updated)
		}
		entry.Facts.Title = "Changed title"
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		state = "closed"
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		state = "merged"
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Outcomes); actual != 4 {
			t.Fatalf("len(snapshot.Outcomes) = %d, want %d", actual, 4)
		}
		before := cases.Assemble(&snapshot)
		if err := db.DeleteSession(t.Context(), parent); err != nil {
			t.Fatalf("db.DeleteSession error = %v, want nil", err)
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		value := cases.Assemble(&snapshot)
		if value.UpdatedAt != before.UpdatedAt || value.ClosedAt != before.ClosedAt {
			t.Fatalf("deletion moved the end: updated %q to %q, closed %q to %q",
				before.UpdatedAt, value.UpdatedAt, before.ClosedAt, value.ClosedAt)
		}
		if actual := value.State; actual != "delivered" {
			t.Fatalf("value.State = %#v, want %#v", actual, "delivered")
		}
		if actual := value.Outcome.Strength; actual != 2 {
			t.Fatalf("value.Outcome.Strength = %#v, want %#v", actual, 2)
		}
		if actual := value.Gaps[0].Kind; actual != "session_deleted" {
			t.Fatalf("value.Gaps[0].Kind = %#v, want %#v", actual, "session_deleted")
		}
	})
}

func TestCaseLedgerRetention(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should retain the exact boundary and live work without extending ended main-session attempts",
		func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			cutoff := at.Add(24 * time.Hour)
			ids := map[string]string{}
			for _, name := range []string{"old", "boundary", "live", "whole"} {
				id := seedBoundaryCase(t, db, workspace, name)
				ids[name] = id
				closed := cutoff.Add(-time.Nanosecond)
				if name == "boundary" {
					closed = cutoff
				}
				_, err := db.DB().
					ExecContext(t.Context(), `UPDATE cases SET state='settled', closed_at=?, updated_at=?, summarized_revision=revision WHERE id=?`, store.FormatTimestamp(closed), store.FormatTimestamp(at), id)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
				ended, status, whole := store.FormatTimestamp(at.Add(time.Hour)), "completed", 0
				if name == "live" {
					ended, status = "", "running"
				}
				if name == "whole" {
					whole = 1
				}
				_, err = db.DB().
					ExecContext(t.Context(), `INSERT INTO case_attempts(id,case_id,kind,session_id,profile_id,workspace_id,whole_session,last_status,started_at,ended_at)
				VALUES (?,?, 'pick',?,?,?,?,?,?,?)`, name, id, parent, store.DefaultProfileID, workspace, whole, status, store.FormatTimestamp(at), ended)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
			_, err := db.DB().
				ExecContext(t.Context(), "UPDATE sessions SET updated_at=? WHERE id=?", store.FormatTimestamp(cutoff.Add(time.Hour)), parent)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			old, err := db.Cases().Load(t.Context(), ids["old"])
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := old.Summary.UpdatedAt; actual != store.FormatTimestamp(at) {
				t.Fatalf("old.Summary.UpdatedAt = %#v, want %#v", actual, store.FormatTimestamp(at))
			}
			dirty, err := db.Cases().Dirty(t.Context(), 100)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			got := slices.Clone(dirty)
			slices.Sort(got)
			want := []string{ids["live"], ids["whole"]}
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("dirty case IDs = %v, want %v", got, want)
			}
			disabled, err := cases.NewService(db.Cases()).Sweep(t.Context(), 0)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := disabled; actual != 0 {
				t.Fatalf("disabled = %v, want zero", actual)
			}
			removed, err := db.Cases().Sweep(t.Context(), cutoff, 100)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := removed; actual != 1 {
				t.Fatalf("removed = %#v, want %#v", actual, 1)
			}
			_, err = db.Cases().Load(t.Context(), ids["old"])
			if !errors.Is(err, cases.ErrNotFound) {
				t.Fatalf("err = %v, want %v", err, cases.ErrNotFound)
			}
			for _, name := range []string{"boundary", "live", "whole"} {
				_, err := db.Cases().Load(t.Context(), ids[name])
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
		},
	)
}

func seedBoundaryCase(t *testing.T, db *GlobalDB, workspace, key string) string {
	t.Helper()
	var id string
	if err := store.ExecuteWriteOperation(
		t.Context(),
		db.db,
		"case boundary fixture",
		func(ctx context.Context, tx *store.WriteTx) error {
			var err error
			id, err = recordCaseSighting(ctx, sqlcgen.New(tx),
				cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID, WorkspaceID: workspace},
				cases.SignalSighting{Key: key, Title: key}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			return err
		},
	); err != nil {
		t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
	}
	return id
}
