package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

// Invariant: one missing write is one open row, facts that keep failing do not starve the others, and a
// fact with nothing left to write is closed.
// Owner: globaldb savepoints; suite: TestCaseLedgerLifecycle.
func TestCaseMissingWrites(t *testing.T) {
	t.Parallel()
	admit := func(t *testing.T, db *GlobalDB, workspace, recipient, suffix, sender string, at time.Time) {
		t.Helper()
		req := promptAdmissionRequest(workspace, recipient, suffix, at)
		req.Origin = json.RawMessage(
			`{"kind":"session","session_id":"` + sender + `","sender_turn_id":"picked-turn","hop":1}`,
		)
		if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(t *testing.T, db *GlobalDB, query string) {
		t.Helper()
		if _, err := db.DB().ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	repair := func(t *testing.T, db *GlobalDB, limit int, at time.Time) {
		t.Helper()
		if err := db.Cases().repairCaseBatch(t.Context(), limit, at); err != nil {
			t.Fatal(err)
		}
	}
	count := func(t *testing.T, db *GlobalDB, caseID, kind string) int {
		t.Helper()
		facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for index := range facts {
			if facts[index].Kind == kind {
				total++
			}
		}
		return total
	}

	// Only attempts that joined before the forge commit belong to the interrupted observation.
	joinLate := func(t *testing.T, db *GlobalDB, id, session string, at time.Time) {
		t.Helper()
		if err := db.Cases().queries.InsertCaseAttempt(t.Context(), sqlcgen.InsertCaseAttemptParams{
			ID: "late", CaseID: id, Kind: "pick", SessionID: session, ProfileID: store.DefaultProfileID,
			StartedAt: store.FormatTimestamp(at.Add(time.Minute)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, resume := range []string{"maintenance", "next save"} {
		t.Run("Should retain the observation after an interrupted projection and "+resume, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, session, at := subagentFixture(t)
			id := seedCaseLifecycleAttempt(t, db, workspace, session, at, true)
			exec(t, db, "UPDATE sessions SET branch='delivery' WHERE id='parent'")
			seen := at.Add(time.Hour)
			entry := worktree.PullRequestEntry{
				Key: worktree.PullRequestKey{
					WorkspaceID: workspace,
					RepoKey:     "github.com/example/project",
					Branch:      "delivery",
				},
				LookupState: "ok",
				Facts: &worktree.ForgeStatus{
					PRURL: "https://github.com/example/project/pull/42", PRState: new("open"), FetchedAt: &seen,
				},
			}
			commits := 0
			fenced := store.ContextWithMutationCommitFence(ctx, func(context.Context) error {
				commits++
				if commits > 1 {
					return errors.New("interrupted case projection")
				}
				return nil
			})
			if err := db.Worktrees.SavePullRequest(fenced, entry); err != nil {
				t.Fatal(err)
			}
			if commits < 2 || count(t, db, id, globalDBOutcomeKey) != 0 {
				t.Fatal("the forge row and the case observation did not commit independently")
			}
			path := db.Path()
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db = openGlobalDBForTest(t, path)
			joinLate(t, db, id, session, at)
			if resume == "maintenance" {
				maintainCaseLedger(t, db)
				if count(t, db, id, globalDBOutcomeKey) != 1 {
					t.Fatal("maintenance did not recover the interrupted observation")
				}
			}
			merged := seen.Add(time.Hour)
			entry.Facts.FetchedAt, entry.Facts.PRState = &merged, new("merged")
			if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
				t.Fatal(err)
			}
			maintainCaseLedger(t, db)
			snapshot, err := db.Cases().Load(ctx, id)
			if err != nil || len(snapshot.Outcomes) != 3 || count(t, db, id, globalDBOutcomeKey) != 2 {
				t.Fatalf("outcomes = %+v, error = %v", snapshot.Outcomes, err)
			}
			for i, attempt := range []string{"lifecycle-pick", "lifecycle-pick", "late"} {
				state, stamp := "merged", merged
				if i == 0 {
					state, stamp = "open", seen
				}
				if o := snapshot.Outcomes[i]; o.AttemptID != attempt || o.Artifact == nil ||
					o.Artifact.State != state ||
					o.At != store.FormatTimestamp(stamp) {
					t.Fatalf("unexpected recovered observation %+v", o)
				}
			}
			var pending int
			if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM case_pull_request_pending").
				Scan(&pending); err != nil ||
				pending != 0 {
				t.Fatalf("pending = %d, error = %v", pending, err)
			}
		})
	}

	t.Run("Should repair a failed case savepoint before a later refresh of the same pull request", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, session, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, session, at, true)
		exec(t, db, "UPDATE sessions SET branch='delivery' WHERE id='parent'")
		exec(t, db, `CREATE TRIGGER reject_open BEFORE INSERT ON case_facts
			WHEN NEW.outcome_kind='pull_request' AND NEW.label='In review'
			BEGIN SELECT RAISE(FAIL,'fixture'); END`)
		key := worktree.PullRequestKey{
			WorkspaceID: workspace,
			RepoKey:     "github.com/example/project",
			Branch:      "delivery",
		}
		seen := at.Add(time.Hour)
		merged := seen.Add(time.Hour)
		save := func(title, state string, fetched time.Time) {
			t.Helper()
			if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
				Key: key, LookupState: "ok",
				Facts: &worktree.ForgeStatus{
					PRURL:     "https://github.com/example/project/pull/42",
					Title:     title,
					PRState:   &state,
					FetchedAt: &fetched,
				},
			}); err != nil {
				t.Fatal(err)
			}
		}
		pending := func(want int) {
			t.Helper()
			rows, err := db.Cases().readQueries.ListPendingCasePullRequests(
				ctx,
				sqlcgen.ListPendingCasePullRequestsParams{
					WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch,
				},
			)
			if err != nil || len(rows) != want {
				t.Fatalf("pending = %d, want %d, error = %v", len(rows), want, err)
			}
		}
		save("In review", "open", seen)
		joinLate(t, db, id, "", at)
		exec(t, db, "UPDATE case_attempts SET session_id='parent' WHERE id='late'")
		save("Done", "merged", merged)
		pending(2)
		if count(t, db, id, caseFactWriteMissing) != 1 || count(t, db, id, globalDBOutcomeKey) != 0 {
			t.Fatal("the later refresh bypassed the missing observation")
		}
		exec(t, db, "DROP TRIGGER reject_open")
		repair(t, db, 100, merged)
		snapshot, err := db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Gaps) != 0 || len(snapshot.Outcomes) != 1 {
			t.Fatalf("outcomes = %+v, gaps = %+v, error = %v", snapshot.Outcomes, snapshot.Gaps, err)
		}
		if o := snapshot.Outcomes[0]; o.AttemptID != "lifecycle-pick" || o.Label != "In review" ||
			o.At != store.FormatTimestamp(seen) ||
			o.Artifact == nil ||
			o.Artifact.State != "open" {
			t.Fatalf("repair lost the failed observation: %+v", o)
		}
		maintainCaseLedger(t, db)
		pending(0)
		snapshot, err = db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 3 || count(t, db, id, globalDBOutcomeKey) != 2 {
			t.Fatalf("outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
		for i, attempt := range []string{"lifecycle-pick", "late"} {
			if o := snapshot.Outcomes[i+1]; o.AttemptID != attempt || o.Label != "Done" ||
				o.At != store.FormatTimestamp(merged) ||
				o.Artifact == nil ||
				o.Artifact.State != "merged" {
				t.Fatalf("maintenance lost the later observation: %+v", o)
			}
		}
	})

	for _, blocked := range []string{"branch", "origin"} {
		t.Run("Should recover the completed observation while a write fails for the "+blocked, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, parent, at := subagentFixture(t)
			id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
			const repo = "github.com/example/project"
			link := func(session string, origin bool) {
				t.Helper()
				number := 0
				if origin {
					number = 42
				}
				if err := db.SaveSessionWorkLink(ctx, store.SessionWorkLink{
					WorkspaceID: workspace, SessionID: session, Repository: repo,
					Branch: "delivery", PRNumber: number, Provenance: "user",
				}, false); err != nil {
					t.Fatal(err)
				}
			}
			for _, session := range []string{"complete", "delayed"} {
				registerSubagentSession(t, db, workspace, session, "", "", at)
				if err := db.Cases().queries.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
					ID: session, CaseID: id, Kind: "pick", SessionID: session, ProfileID: store.DefaultProfileID,
					WorkspaceID: workspace, StartedAt: store.FormatTimestamp(at),
				}); err != nil {
					t.Fatal(err)
				}
			}
			failedOrigin := blocked == "origin"
			link(parent, failedOrigin)
			link("complete", !failedOrigin)
			exec(t, db, `CREATE TRIGGER reject_first BEFORE INSERT ON case_facts
				WHEN NEW.outcome_kind='pull_request' AND NEW.label='Blocked'
				BEGIN SELECT RAISE(FAIL,'fixture'); END`)
			save := func(origin bool, title string, seen time.Time) string {
				t.Helper()
				url := "https://github.com/upstream/project/pull/42"
				if origin {
					url = "https://github.com/example/project/pull/42"
				}
				if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
					Key: worktree.PullRequestKey{
						WorkspaceID: workspace,
						RepoKey:     repo,
						Branch:      "delivery",
						OriginOnly:  origin,
					},
					LookupState: "ok",
					Facts: &worktree.ForgeStatus{
						PRNumber: new(42), PRURL: url, Title: title, PRState: new("open"), FetchedAt: &seen,
					},
				}); err != nil {
					t.Fatal(err)
				}
				return url
			}
			save(failedOrigin, "Blocked", at.Add(time.Hour))
			save(failedOrigin, "Must wait", at.Add(2*time.Hour))
			url := save(!failedOrigin, "Complete", at.Add(3*time.Hour))
			link("delayed", !failedOrigin)
			maintainCaseLedger(t, db)
			snapshot, err := db.Cases().Load(ctx, id)
			if err != nil || len(snapshot.Outcomes) != 2 || len(snapshot.Gaps) != 1 ||
				count(t, db, id, globalDBOutcomeKey) != 1 {
				t.Fatalf("outcomes = %+v, gaps = %+v, error = %v", snapshot.Outcomes, snapshot.Gaps, err)
			}
			var attempts []string
			for _, outcome := range snapshot.Outcomes {
				if outcome.Label != "Complete" || outcome.URL != url {
					t.Fatalf("unexpected observation %+v", outcome)
				}
				attempts = append(attempts, outcome.AttemptID)
			}
			slices.Sort(attempts)
			if !slices.Equal(attempts, []string{"complete", "delayed"}) {
				t.Fatalf("completed attempts = %v", attempts)
			}
		})
	}

	t.Run("Should repair an older attempt when only its sibling has a legacy fact", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, session, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, session, at, true)
		const url = "https://github.com/example/project/pull/42"
		const repo = "github.com/example/project"
		stamp := store.FormatTimestamp(at.Add(time.Hour))
		exec(t, db, "UPDATE sessions SET branch='delivery' WHERE id='parent'")
		// Pre-upgrade attempts have sequence zero. Only the newer one received the observation.
		if err := db.Cases().queries.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
			ID: "newer", CaseID: id, Kind: "pick", SessionID: session, ProfileID: store.DefaultProfileID,
			StartedAt: store.FormatTimestamp(at.Add(time.Minute)),
		}); err != nil {
			t.Fatal(err)
		}
		exec(t, db, "UPDATE case_attempts SET session_seq=0")
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO forge_pull_requests
(workspace_id,repo_key,branch,pr_url,pr_state,title,observed_at,lookup_state)
VALUES (?,?,'delivery',?,'merged','Done',?,'ok')`, workspace, repo, url, stamp); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO case_facts
(id,case_id,attempt_id,kind,at,stated_by,outcome_kind,label,url,strength,detail)
VALUES ('old_sibling',?,'newer','outcome',?,'forge','pull_request','Done',?,2,
'{"artifact":{"ref":"#42","state":"merged"},"evidence":"derived","rule":"session_branch"}')`, id, stamp, url); err != nil {
			t.Fatal(err)
		}
		key := caseWriteKey{
			caseID: id, transition: caseKindPullRequest, sourceID: workspace + "\n" + repo + "\ndelivery",
			attemptID: "lifecycle-pick", prURL: url,
		}
		if err := recordCaseMissingWrite(ctx, db.Cases().queries, key, at.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		snapshot, err := db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Gaps) != 0 || len(snapshot.Outcomes) != 2 ||
			snapshot.Outcomes[0].ID != "old_sibling" || snapshot.Outcomes[1].AttemptID != key.attemptID {
			t.Fatalf("outcomes = %+v, gaps = %+v, error = %v", snapshot.Outcomes, snapshot.Gaps, err)
		}
	})
	t.Run("Should repair a numbered origin outcome even after a parent refresh", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, sessionID, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, sessionID, at, true)
		const origin = "github.com/alice/project"
		const branch = "delivery"
		link := store.SessionWorkLink{
			WorkspaceID: workspace,
			SessionID:   sessionID,
			Repository:  origin,
			Branch:      branch,
			PRNumber:    12,
			Provenance:  "user",
		}
		if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
			t.Fatal(err)
		}
		exec(t, db, `CREATE TRIGGER fail_origin BEFORE INSERT ON case_facts WHEN NEW.outcome_kind='pull_request'
			BEGIN SELECT RAISE(FAIL,'fixture'); END`)
		seen := at.Add(time.Hour)
		const url = "https://github.com/alice/project/pull/12"
		entry := worktree.PullRequestEntry{
			Key: worktree.PullRequestKey{
				WorkspaceID: workspace,
				RepoKey:     origin,
				Branch:      branch,
				OriginOnly:  true,
			},
			LookupState: "ok",
			Facts:       &worktree.ForgeStatus{PRNumber: new(12), PRURL: url, PRState: new("open"), FetchedAt: &seen},
		}
		for range 2 {
			if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
				t.Fatal(err)
			}
		}
		entry.Key.OriginOnly = false
		entry.Facts.PRURL = "https://github.com/parent/project/pull/12"
		entry.Facts.PRState = new("merged")
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		repair(t, db, 100, seen.Add(time.Minute))
		if count(t, db, id, caseFactWriteMissing) != 1 || count(t, db, id, caseFactWriteRepaired) != 0 {
			t.Fatal("repeated write did not leave one pending repair")
		}
		exec(t, db, "DROP TRIGGER fail_origin")
		for range 2 {
			repair(t, db, 100, seen.Add(2*time.Minute))
		}
		snapshot, err := db.Cases().Load(ctx, id)
		if err != nil || len(snapshot.Outcomes) != 1 || snapshot.Outcomes[0].URL != url ||
			snapshot.Outcomes[0].Artifact == nil || snapshot.Outcomes[0].Artifact.State != "open" ||
			snapshot.Outcomes[0].At != store.FormatTimestamp(seen) || count(t, db, id, caseFactWriteRepaired) != 1 {
			t.Fatalf("repaired outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
		var inapplicable int
		if err := db.DB().QueryRowContext(ctx, `SELECT COALESCE(json_extract(detail, '$.not_applicable'),0)
			FROM case_facts WHERE case_id = ? AND kind = 'write_repaired'`, id).Scan(&inapplicable); err != nil || inapplicable != 0 {
			t.Fatalf("repair marked inapplicable = %d, error = %v", inapplicable, err)
		}
	})

	t.Run("Should repair each branch and numbered attempt of one case independently", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		for _, recipient := range []string{"branch", "retry"} {
			registerSubagentSession(t, db, workspace, recipient, "", "", at)
			admit(t, db, workspace, recipient, recipient, parent, at.Add(time.Minute))
		}
		exec(t, db, `UPDATE sessions SET branch='delivery' WHERE id='branch'`)
		const repo = "github.com/alice/project"
		link := func(sessionID string, number int) {
			t.Helper()
			if err := db.SaveSessionWorkLink(ctx, store.SessionWorkLink{
				WorkspaceID: workspace, SessionID: sessionID, Repository: repo,
				Branch: "delivery", PRNumber: number, Provenance: "user",
			}, false); err != nil {
				t.Fatal(err)
			}
		}
		link(parent, 12)
		link("retry", 12)
		seen := at.Add(time.Hour)
		const originURL = "https://github.com/alice/project/pull/12"
		const branchURL = "https://github.com/parent/project/pull/12"
		save := func(origin bool, number int, url string) {
			t.Helper()
			if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
				Key: worktree.PullRequestKey{
					WorkspaceID: workspace, RepoKey: repo, Branch: "delivery", OriginOnly: origin,
				},
				LookupState: "ok",
				Facts: &worktree.ForgeStatus{
					PRNumber:  &number,
					PRURL:     url,
					PRState:   new("open"),
					FetchedAt: &seen,
				},
			}); err != nil {
				t.Fatal(err)
			}
		}
		exec(t, db, `CREATE TRIGGER fail_pr BEFORE INSERT ON case_facts WHEN NEW.outcome_kind='pull_request'
			BEGIN SELECT RAISE(FAIL,'fixture'); END`)
		for range 2 {
			save(true, 12, originURL)
			save(false, 12, branchURL)
		}
		if missing := count(t, db, id, caseFactWriteMissing); missing != 3 {
			t.Fatalf("missing writes = %d, want one per attempt", missing)
		}
		exec(t, db, "DROP TRIGGER fail_pr")
		var original string
		if err := db.DB().QueryRowContext(ctx, "SELECT origin_observation FROM forge_pull_requests").
			Scan(&original); err != nil {
			t.Fatal(err)
		}
		setOrigin := func(observation string) {
			t.Helper()
			if _, err := db.DB().ExecContext(
				ctx, "UPDATE forge_pull_requests SET origin_observation=?", observation,
			); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(pending int, outcomes ...string) {
			t.Helper()
			for range 2 {
				repair(t, db, 100, seen.Add(time.Minute))
			}
			snapshot, err := db.Cases().Load(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, outcome := range snapshot.Outcomes {
				if outcome.At != store.FormatTimestamp(seen) {
					t.Fatalf("unexpected observation time: %+v", outcome)
				}
				got = append(got, outcome.AttemptID+" "+outcome.URL)
			}
			slices.Sort(got)
			slices.Sort(outcomes)
			if !slices.Equal(got, outcomes) || len(snapshot.Gaps) != pending ||
				count(t, db, id, caseFactWriteRepaired) != 3-pending {
				t.Fatalf("outcomes = %v, gaps = %+v, want %v and %d pending", got, snapshot.Gaps, outcomes, pending)
			}
		}
		branch := "prompted_admission-branch_" + id + " " + branchURL
		retry := "prompted_admission-retry_" + id + " " + originURL
		setOrigin(`{"fetched_at":"invalid"}`)
		expect(2, branch)
		link(parent, 13)
		setOrigin(original)
		expect(1, branch, retry)
		const movedURL = "https://github.com/alice/project/pull/13"
		save(true, 13, movedURL)
		expect(1, branch, retry, "lifecycle-pick "+movedURL)
		link(parent, 12)
		setOrigin(original)
		expect(0, branch, retry, "lifecycle-pick "+movedURL, "lifecycle-pick "+originURL)
	})

	t.Run("Should distinguish both slots for the same attempt and URL", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		exec(t, db, `UPDATE sessions SET branch='delivery' WHERE id='parent'`)
		exec(t, db, `CREATE TRIGGER fail_branch BEFORE INSERT ON case_facts WHEN NEW.outcome_kind='pull_request'
			BEGIN SELECT RAISE(FAIL,'fixture'); END`)
		const repo = "github.com/alice/project"
		const url = "https://github.com/alice/project/pull/12"
		if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
			Key:         worktree.PullRequestKey{WorkspaceID: workspace, RepoKey: repo, Branch: "delivery"},
			LookupState: "ok",
			Facts:       &worktree.ForgeStatus{PRURL: url, PRNumber: new(12), PRState: new("open"), FetchedAt: &at},
		}); err != nil {
			t.Fatal(err)
		}
		exec(t, db, "DROP TRIGGER fail_branch")
		if err := db.SaveSessionWorkLink(ctx, store.SessionWorkLink{
			WorkspaceID: workspace,
			SessionID:   parent,
			Repository:  repo,
			Branch:      "delivery",
			PRNumber:    12,
			Provenance:  "user",
		}, false); err != nil {
			t.Fatal(err)
		}
		repair(t, db, 100, at.Add(time.Minute))
		if count(t, db, id, globalDBOutcomeKey) != 1 || count(t, db, id, caseFactWriteRepaired) != 0 {
			t.Fatal("a numbered observation closed the pending branch write")
		}
		exec(t, db, `UPDATE session_work_links SET pr_number=NULL WHERE session_id='parent'`)
		repair(t, db, 100, at.Add(2*time.Minute))
		if count(t, db, id, globalDBOutcomeKey) != 1 || count(t, db, id, caseFactWriteRepaired) != 1 {
			t.Fatal("branch replay did not acknowledge exactly one outcome")
		}
	})

	t.Run("Should require complete current evidence for a branch marker without an attempt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		exec(t, db, `UPDATE sessions SET branch='delivery' WHERE id='parent'`)
		const repo = "github.com/alice/project"
		entry := worktree.PullRequestEntry{
			Key:         worktree.PullRequestKey{WorkspaceID: workspace, RepoKey: repo, Branch: "delivery"},
			LookupState: "ok",
			Facts: &worktree.ForgeStatus{
				PRURL:     "https://github.com/parent/project/pull/12",
				PRNumber:  new(12),
				PRState:   new("open"),
				FetchedAt: &at,
			},
		}
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		detail, err := json.Marshal(map[string]string{
			"transition": caseKindPullRequest, "source_id": workspace + "\n" + repo + "\ndelivery",
		})
		if err != nil {
			t.Fatal(err)
		}
		seen := at.Add(time.Hour)
		if err := sqlcgen.New(db.DB()).InsertCaseFact(ctx, sqlcgen.InsertCaseFactParams{
			ID: "old-branch-gap", CaseID: id, Kind: caseFactWriteMissing,
			At: store.FormatTimestamp(seen), Detail: string(detail),
		}); err != nil {
			t.Fatal(err)
		}
		repair(t, db, 100, seen)
		if count(t, db, id, caseFactWriteRepaired) != 0 {
			t.Fatal("an older outcome closed the gap")
		}
		entry.Facts.FetchedAt, entry.Facts.PRState = &seen, new("merged")
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		exec(t, db, `UPDATE forge_pull_requests SET origin_observation='{"fetched_at":"invalid"}'`)
		repair(t, db, 100, seen)
		if count(t, db, id, caseFactWriteRepaired) != 0 {
			t.Fatal("a partial replay closed an ambiguous gap")
		}
		exec(t, db, "UPDATE forge_pull_requests SET origin_observation=NULL")
		repair(t, db, 100, seen)
		if count(t, db, id, caseFactWriteRepaired) != 1 {
			t.Fatal("the original branch marker remained open after a complete replay")
		}
	})

	t.Run("Should keep one row for a write that fails again", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		exec(
			t,
			db,
			`CREATE TRIGGER fail_prompted BEFORE INSERT ON case_attempts WHEN NEW.kind='prompted' BEGIN SELECT RAISE(FAIL,'fixture'); END`,
		)
		before := caseUpdatedAt(t, db, caseID)
		admit(t, db, workspace, "recipient", "message", parent, at.Add(time.Minute))
		for range 3 {
			repair(t, db, 100, at.Add(2*time.Minute))
		}
		if updated := caseUpdatedAt(t, db, caseID); updated != before {
			t.Fatalf("updated=%s, want %s: a missing record is no work", updated, before)
		}
		if missing, repaired := count(t, db, caseID, caseFactWriteMissing),
			count(t, db, caseID, caseFactWriteRepaired); missing != 1 || repaired != 0 {
			t.Fatalf("missing=%d repaired=%d, want 1 and 0", missing, repaired)
		}
	})

	t.Run("Should reach a newer fact behind a batch that always fails", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "failing", "", "", at)
		registerSubagentSession(t, db, workspace, "healthy", "", "", at)
		exec(
			t,
			db,
			`CREATE TRIGGER fail_always BEFORE INSERT ON case_attempts WHEN NEW.session_id='failing' BEGIN SELECT RAISE(FAIL,'fixture'); END`,
		)
		exec(
			t,
			db,
			`CREATE TRIGGER fail_once BEFORE INSERT ON case_attempts WHEN NEW.session_id='healthy' BEGIN SELECT RAISE(FAIL,'fixture'); END`,
		)
		admit(t, db, workspace, "failing", "failing", parent, at.Add(time.Minute))
		admit(t, db, workspace, "healthy", "healthy", parent, at.Add(2*time.Minute))
		exec(t, db, `DROP TRIGGER fail_once`)
		for index := range 100 {
			if err := sqlcgen.New(db.DB()).InsertCaseFact(t.Context(), sqlcgen.InsertCaseFactParams{
				ID:     fmt.Sprintf("stuck-%03d", index),
				CaseID: caseID,
				Kind:   caseFactWriteMissing,
				At:     store.FormatTimestamp(at),
				Detail: `{"transition":"message","source_id":"admission-failing"}`,
			}); err != nil {
				t.Fatal(err)
			}
		}
		repair(t, db, 100, at.Add(3*time.Minute))
		repair(t, db, 100, at.Add(4*time.Minute))
		if repaired := count(t, db, caseID, caseFactWriteRepaired); repaired != 1 {
			t.Fatalf("repaired=%d, want the healthy message", repaired)
		}
		want := store.FormatTimestamp(at.Add(2 * time.Minute))
		if updated := caseUpdatedAt(t, db, caseID); updated != want {
			t.Fatalf("updated=%s, want the time of the message %s and not of its repair", updated, want)
		}
	})

	t.Run("Should commit each repair with its cursor before an interruption", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		exec(t, db, `CREATE TRIGGER fail_both BEFORE INSERT ON case_attempts WHEN NEW.kind='prompted'
			BEGIN SELECT RAISE(FAIL,'fixture'); END`)
		for index, receiver := range []string{"first", "second"} {
			registerSubagentSession(t, db, workspace, receiver, "", "", at)
			admit(t, db, workspace, receiver, receiver, parent, at.Add(time.Duration(index+1)*time.Minute))
		}
		exec(t, db, "DROP TRIGGER fail_both")
		interrupted := errors.New("fixture interrupted repair")
		commits := 0
		ctx := store.ContextWithMutationCommitFence(t.Context(), func(context.Context) error {
			commits++
			if commits == 2 {
				return interrupted
			}
			return nil
		})
		if err := db.Cases().repairCaseBatch(ctx, 100, at.Add(time.Hour)); !errors.Is(err, interrupted) {
			t.Fatalf("repair error = %v, want interruption at second row", err)
		}
		path := db.Path()
		if err := db.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		db = openGlobalDBForTest(t, path)
		cursor, err := loadCaseRepairCursor(t.Context(), db.Cases().readQueries)
		if err != nil || cursor.ID == "" || cursor.At != store.FormatTimestamp(at.Add(time.Minute)) {
			t.Fatalf("cursor = %+v, error = %v, want the first repair", cursor, err)
		}
		if closed := count(t, db, caseID, caseFactWriteRepaired); closed != 1 {
			t.Fatalf("closed = %d, want the first repair only", closed)
		}
		repair(t, db, 100, at.Add(time.Hour))
		if closed := count(t, db, caseID, caseFactWriteRepaired); closed != 2 {
			t.Fatalf("closed = %d, want both repairs", closed)
		}
	})

	t.Run("Should find a large closed repair history without writing", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		admit(t, db, workspace, parent, "self", parent, at.Add(time.Minute))
		_, err := db.DB().ExecContext(t.Context(), `
			WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 4000)
			INSERT INTO case_facts (id, case_id, kind, at, detail)
			SELECT printf('gap%05d', i), ?, 'write_missing', ?,
				'{"transition":"message","source_id":"admission-self"}' FROM n`,
			caseID, store.FormatTimestamp(at),
		)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, db, `INSERT INTO case_facts (id, case_id, kind, at, detail)
			SELECT 'repaired_' || id, case_id, 'write_repaired', at, json_object('missing_id', id)
			FROM case_facts WHERE kind='write_missing'`)
		ctx := store.ContextWithMutationCommitFence(t.Context(), func(context.Context) error {
			return errors.New("an empty repair pass attempted a commit")
		})
		if err := db.Cases().repairCaseBatch(ctx, 100, at); err != nil {
			t.Fatal(err)
		}
		health, err := db.Cases().Health(t.Context())
		if err != nil || health.RepairPending != 0 || health.Unrecoverable != 0 {
			t.Fatalf("health = %+v, error = %v, want no gaps", health, err)
		}
	})

	t.Run("Should close what has nothing to write and skip a gone source", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		admit(t, db, workspace, parent, "self", parent, at.Add(time.Minute))
		for id, detail := range map[string]string{
			"self": `{"transition":"message","source_id":"admission-self"}`,
			"gone": `{"transition":"pull_request","source_id":"workspace\nrepo\nbranch"}`,
		} {
			if err := sqlcgen.New(db.DB()).InsertCaseFact(t.Context(), sqlcgen.InsertCaseFactParams{
				ID: id, CaseID: caseID, Kind: caseFactWriteMissing,
				At: store.FormatTimestamp(at), Detail: detail,
			}); err != nil {
				t.Fatal(err)
			}
		}
		repair(t, db, 100, at.Add(2*time.Minute))
		open, err := db.SessionRepo.readQueries.ListCaseMissingFacts(
			t.Context(),
			sqlcgen.ListCaseMissingFactsParams{SessionID: "", BatchLimit: 100},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(open) != 0 || count(t, db, caseID, caseFactWriteRepaired) != 1 {
			t.Fatalf("open=%+v", open)
		}
	})
}

func caseUpdatedAt(t *testing.T, db *GlobalDB, caseID string) string {
	t.Helper()
	var updated string
	if err := db.DB().QueryRowContext(t.Context(), `SELECT updated_at FROM cases WHERE id=?`, caseID).
		Scan(&updated); err != nil {
		t.Fatal(err)
	}
	return updated
}
