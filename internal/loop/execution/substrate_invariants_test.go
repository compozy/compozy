package execution_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestSubstrateInvariantsWatchingCapLateResultAndGoalLiveness(t *testing.T) {
	t.Parallel()

	t.Run("Should keep watching Loops eligible for coordinator claim while workers stay parked", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openInvariantGlobalDB(t)
		now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

		seedInvariantWorkspace(ctx, t, db, "ws-watch", t.TempDir(), now)
		seedInvariantLoopRun(ctx, t, db, "lr-watching", store.DefaultProfileID, "ws-watch", "watching", now)

		svc := mustInvariantService(t, db, func() time.Time { return now })
		principal := invariantDaemonActor()

		coordRes := execution.Reservation{
			Key: execution.Key{
				ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-watch",
				RunID:       "lr-watching",
				ExecutionID: "exec-watch-coord",
			},
			Kind:           execution.KindCoordinator,
			Origin:         principal.Origin,
			IdempotencyKey: "watch-coord-1",
			QueuedAt:       now,
		}
		if _, err := svc.Reserve(ctx, coordRes, principal); err != nil {
			t.Fatalf("Reserve(coordinator) error = %v", err)
		}

		gen := int64(1)
		itemIdx := int64(0)
		workerRes := execution.Reservation{
			Key: execution.Key{
				ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-watch",
				RunID:       "lr-watching",
				ExecutionID: "exec-watch-worker",
			},
			Kind:           execution.KindWorker,
			Generation:     &gen,
			NodeID:         "step_a",
			ItemIndex:      &itemIdx,
			Attempt:        1,
			CellEpoch:      1,
			Origin:         principal.Origin,
			IdempotencyKey: "watch-worker-1",
			QueuedAt:       now,
		}
		if _, err := svc.Reserve(ctx, workerRes, principal); err != nil {
			t.Fatalf("Reserve(worker) error = %v", err)
		}

		nextCoord, err := db.NextQueuedLoopCoordinator(ctx, execution.Scope{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-watch",
		})
		if err != nil {
			t.Fatalf("NextQueuedLoopCoordinator(watching) error = %v", err)
		}
		if nextCoord.ExecutionID != coordRes.ExecutionID {
			t.Fatalf("NextQueuedLoopCoordinator() = %q, want %q", nextCoord.ExecutionID, coordRes.ExecutionID)
		}

		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key:           workerRes.Key,
			CellEpoch:     workerRes.CellEpoch,
			LeaseDuration: time.Minute,
			At:            now,
		}, principal); !errors.Is(err, execution.ErrNoClaimableExecution) {
			t.Fatalf("Claim(worker on watching Loop) error = %v, want ErrNoClaimableExecution", err)
		}

		claim, err := svc.Claim(ctx, execution.ClaimRequest{
			Key:           coordRes.Key,
			LeaseDuration: time.Minute,
			At:            now,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(coordinator on watching Loop) error = %v", err)
		}
		if claim.Lease.Status != execution.StatusClaimed || claim.ClaimToken == "" {
			t.Fatalf("coordinator claim = %+v, want claimed with bearer token", claim)
		}
	})

	t.Run("Should exempt @user scope from workspace cap while sharing project cap across profiles", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openInvariantGlobalDB(t)
		now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)

		const secondProfile = "01K00000000000000000000009"
		seedInvariantProfile(ctx, t, db, secondProfile, "secondary", now)
		seedInvariantWorkspace(ctx, t, db, "ws-cap", t.TempDir(), now)

		seedInvariantLoopRun(ctx, t, db, "lr-user-1", store.DefaultProfileID, "", "running", now)
		seedInvariantLoopRun(ctx, t, db, "lr-user-2", store.DefaultProfileID, "", "running", now)
		seedInvariantLoopRun(ctx, t, db, "lr-proj-p1", store.DefaultProfileID, "ws-cap", "running", now)
		seedInvariantLoopRun(ctx, t, db, "lr-proj-p2", secondProfile, "ws-cap", "running", now)

		svc := mustInvariantService(
			t,
			db,
			func() time.Time { return now },
			execution.WithWorkspaceActiveRunCap(1),
		)
		principal := invariantDaemonActor()

		// @user (workspace_id == "") is exempt from the cap=1 limit.
		u1 := reserveInvariantWorker(ctx, t, svc, store.DefaultProfileID, "", "lr-user-1", "exec-user-1", "n1", 1, now)
		u2 := reserveInvariantWorker(ctx, t, svc, store.DefaultProfileID, "", "lr-user-2", "exec-user-2", "n1", 1, now)
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: u1.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal); err != nil {
			t.Fatalf("Claim(@user 1) error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: u2.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal); err != nil {
			t.Fatalf("Claim(@user 2 under cap=1) error = %v, want @user exempt", err)
		}

		// Project workspace cap is shared across profiles.
		p1 := reserveInvariantWorker(
			ctx, t, svc, store.DefaultProfileID, "ws-cap", "lr-proj-p1", "exec-proj-p1", "n1", 1, now,
		)
		if _, err := db.DB().ExecContext(ctx, `
			INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
			) VALUES ('lr-proj-p1', 1, 'n1', 0, 'enqueued', 'exec-proj-p1', 1, 1)`,
		); err != nil {
			t.Fatalf("seed project profile 1 cell output: %v", err)
		}
		p2 := reserveInvariantWorker(
			ctx, t, svc, secondProfile, "ws-cap", "lr-proj-p2", "exec-proj-p2", "n1", 1, now,
		)
		claimP1, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: p1.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(project profile 1) error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: p2.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal); !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			t.Fatalf(
				"Claim(project profile 2 while profile 1 holds cap=1) error = %v, want ErrWorkspaceActiveRunCapReached",
				err,
			)
		}

		// Completing profile 1's execution reopens capacity for profile 2.
		if _, err := svc.Complete(ctx, execution.Fence{
			Key: p1.Key, ClaimToken: claimP1.ClaimToken, CellEpoch: 1,
		}, execution.Completion{
			Result: json.RawMessage(`{"done":true}`),
			At:     now.Add(5 * time.Second),
		}, principal); err != nil {
			t.Fatalf("Complete(project profile 1) error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: p2.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now.Add(6 * time.Second),
		}, principal); err != nil {
			t.Fatalf("Claim(project profile 2 after capacity freed) error = %v", err)
		}
	})

	t.Run("Should bound late large UTF-8 result without mutating newer cell while counting tokens", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openInvariantGlobalDB(t)
		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

		seedInvariantWorkspace(ctx, t, db, "ws-late", t.TempDir(), now)
		seedInvariantLoopRun(ctx, t, db, "lr-late", store.DefaultProfileID, "ws-late", "running", now)

		// Cell has already moved on to epoch=2 with exec-newer; exec-late belongs to epoch=1.
		if _, err := db.DB().ExecContext(ctx, `
			INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
			) VALUES ('lr-late', 1, 'work', 0, 'running', 'exec-newer', 2, 2)`,
		); err != nil {
			t.Fatalf("seed newer cell output: %v", err)
		}

		svc := mustInvariantService(t, db, func() time.Time { return now })
		principal := invariantDaemonActor()
		lateRes := reserveInvariantWorker(
			ctx, t, svc, store.DefaultProfileID, "ws-late", "lr-late", "exec-late", "work", 1, now,
		)
		claim, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: lateRes.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(late execution) error = %v", err)
		}

		utf8Text := strings.Repeat("café-🚀-日本語-", 2500)
		largePayload, err := json.Marshal(map[string]string{"body": utf8Text})
		if err != nil {
			t.Fatalf("marshal large UTF-8 payload: %v", err)
		}
		if _, err := svc.Complete(ctx, execution.Fence{
			Key: lateRes.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1,
		}, execution.Completion{
			Result:     largePayload,
			TokensUsed: 888,
			At:         now.Add(2 * time.Second),
		}, principal); err != nil {
			t.Fatalf("Complete(late large result) error = %v", err)
		}

		// Newer cell stays untouched at epoch=2.
		var cellStatus, cellExecID string
		var cellEpoch int64
		if err := db.DB().QueryRowContext(ctx, `
			SELECT status, execution_id, epoch
			FROM loop_generation_outputs
			WHERE loop_run_id = 'lr-late' AND generation = 1 AND node_id = 'work' AND item_index = 0`,
		).Scan(&cellStatus, &cellExecID, &cellEpoch); err != nil {
			t.Fatalf("read cell output: %v", err)
		}
		if cellStatus != "running" || cellExecID != "exec-newer" || cellEpoch != 2 {
			t.Fatalf(
				"newer cell mutated: (%q, %q, %d), want (running, exec-newer, 2)",
				cellStatus, cellExecID, cellEpoch,
			)
		}

		// Late execution tokens still count toward Loop total.
		var loopTokens int64
		if err := db.DB().QueryRowContext(
			ctx, "SELECT tokens_used FROM loop_runs WHERE id = 'lr-late'",
		).Scan(&loopTokens); err != nil {
			t.Fatalf("read loop_runs.tokens_used: %v", err)
		}
		if loopTokens != 888 {
			t.Fatalf("loop_runs.tokens_used = %d, want 888", loopTokens)
		}

		// Execution detail JSON never exposes a claim_token key (UT-020).
		detail, err := svc.Get(ctx, lateRes.Key)
		if err != nil {
			t.Fatalf("Get(late execution) error = %v", err)
		}
		encodedDetail, err := json.Marshal(detail)
		if err != nil {
			t.Fatalf("marshal execution detail: %v", err)
		}
		if strings.Contains(string(encodedDetail), `"claim_token"`) ||
			actor.ContainsRawClaimToken(string(encodedDetail)) {
			t.Fatalf("execution detail leaked claim_token: %s", encodedDetail)
		}

		// UTF-8 edge paging across arbitrary byte boundaries reassembles byte-identically.
		var assembled bytes.Buffer
		var offset int64
		pages := 0
		for {
			page, err := svc.ReadResult(ctx, lateRes.Key, offset, 4093)
			if err != nil {
				t.Fatalf("ReadResult(offset=%d) error = %v", offset, err)
			}
			chunk, err := base64.StdEncoding.DecodeString(page.DataBase64)
			if err != nil {
				t.Fatalf("decode page base64 at offset %d: %v", offset, err)
			}
			assembled.Write(chunk)
			pages++
			offset = page.NextOffset
			if page.EOF {
				break
			}
		}
		if pages < 4 {
			t.Fatalf("pages = %d, want multiple pages for large UTF-8 result", pages)
		}
		if !bytes.Equal(assembled.Bytes(), largePayload) {
			t.Fatalf("reassembled bytes length=%d != original length=%d", assembled.Len(), len(largePayload))
		}
		// Exact EOF offset returns eof=true with empty data (UT-019).
		eofPage, err := svc.ReadResult(ctx, lateRes.Key, int64(len(largePayload)), 64)
		if err != nil {
			t.Fatalf("ReadResult(at EOF) error = %v", err)
		}
		if !eofPage.EOF || eofPage.DataBase64 != "" {
			t.Fatalf("ReadResult(at EOF) = %+v, want eof=true empty data", eofPage)
		}
	})

	t.Run("Should reject raw credentials before control redaction and enforce 64 KiB control cap", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openInvariantGlobalDB(t)
		now := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

		seedInvariantWorkspace(ctx, t, db, "ws-ctrl", t.TempDir(), now)
		seedInvariantLoopRun(ctx, t, db, "lr-ctrl", store.DefaultProfileID, "ws-ctrl", "running", now)
		if _, err := db.DB().ExecContext(ctx, `
			INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
			) VALUES ('lr-ctrl', 1, 'goal_node', 0, 'running', 'exec-ctrl-1', 1, 1)`,
		); err != nil {
			t.Fatalf("seed control cell output: %v", err)
		}

		// Configure small action limit (128B) to prove 64 KiB coordinator control cap stays independent.
		svc := mustInvariantService(
			t,
			db,
			func() time.Time { return now },
			execution.WithActionResultMaxBytes(128),
		)
		principal := invariantDaemonActor()
		res := reserveInvariantWorker(
			ctx, t, svc, store.DefaultProfileID, "ws-ctrl", "lr-ctrl", "exec-ctrl-1", "goal_node", 1, now,
		)
		claim, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: res.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(control execution) error = %v", err)
		}
		fence := execution.Fence{Key: res.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1}

		// 1. Credential rejection precedes control redaction.
		rawToken, err := actor.NewClaimToken()
		if err != nil {
			t.Fatalf("actor.NewClaimToken() error = %v", err)
		}
		leaked := json.RawMessage(`{"kind":"goal_checkpoint","payload":{"token":"` + rawToken + `"}}`)
		if _, err := svc.Complete(ctx, fence, execution.Completion{
			Result:         leaked,
			ControlPending: true,
			At:             now.Add(time.Second),
		}, principal); !errors.Is(err, execution.ErrValidation) {
			t.Fatalf("Complete(raw token in control) error = %v, want ErrValidation", err)
		}

		// 2. Coordinator control payload exceeding 64 KiB fails with ErrPayloadTooLarge.
		prefix := `{"blob":"`
		suffix := `"}`
		overPayload := prefix + strings.Repeat("x", execution.MaxControlResultBytes-len(prefix)-len(suffix)+1) + suffix
		if _, err := svc.Complete(ctx, fence, execution.Completion{
			Result:         json.RawMessage(`{"kind":"goal_checkpoint","payload":` + overPayload + `}`),
			ControlPending: true,
			At:             now.Add(time.Second),
		}, principal); !errors.Is(err, execution.ErrPayloadTooLarge) {
			t.Fatalf("Complete(control payload 64KiB+1) error = %v, want ErrPayloadTooLarge", err)
		}

		// 3. Exact 64 KiB control payload succeeds even when action limit is 128B, and tokens count.
		exactPayload := prefix + strings.Repeat("y", execution.MaxControlResultBytes-len(prefix)-len(suffix)) + suffix
		if int64(len(exactPayload)) != execution.MaxControlResultBytes {
			t.Fatalf("exact control payload bytes = %d, want %d", len(exactPayload), execution.MaxControlResultBytes)
		}
		state, err := svc.Complete(ctx, fence, execution.Completion{
			Result:         json.RawMessage(`{"kind":"goal_checkpoint","payload":` + exactPayload + `}`),
			ControlPending: true,
			TokensUsed:     555,
			At:             now.Add(2 * time.Second),
		}, principal)
		if err != nil || state.Status != execution.StatusCompleted {
			t.Fatalf("Complete(exact 64KiB control) = %+v, %v; want completed", state, err)
		}
		var loopTokens int64
		if err := db.DB().QueryRowContext(
			ctx, "SELECT tokens_used FROM loop_runs WHERE id = 'lr-ctrl'",
		).Scan(&loopTokens); err != nil || loopTokens != 555 {
			t.Fatalf("control_pending loop tokens = %d (%v), want 555", loopTokens, err)
		}
	})

	t.Run("Should keep Goal liveness-only sessions unbound and off confirmed-death continuation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openInvariantGlobalDB(t)
		now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)

		seedInvariantWorkspace(ctx, t, db, "ws-goal", t.TempDir(), now)
		seedInvariantLoopRun(ctx, t, db, "lr-goal", store.DefaultProfileID, "ws-goal", "running", now)

		svc := mustInvariantService(t, db, func() time.Time { return now })
		principal := invariantDaemonActor()

		gen := int64(1)
		itemIdx := int64(0)
		goalEpoch := int64(1)
		goalRes := execution.Reservation{
			Key: execution.Key{
				ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-goal",
				RunID:       "lr-goal",
				ExecutionID: "exec-goal-seg-1",
			},
			Kind:             execution.KindGoalSegment,
			Generation:       &gen,
			NodeID:           "converge",
			ItemIndex:        &itemIdx,
			Attempt:          1,
			CellEpoch:        1,
			GoalControlEpoch: &goalEpoch,
			Origin:           principal.Origin,
			IdempotencyKey:   "goal-seg-1",
			Metadata: jsontext.Value(
				`{"generation":1,"node_id":"converge","item_index":0,"attempt":1,"epoch":1}`,
			),
			QueuedAt: now,
		}
		if _, err := svc.Reserve(ctx, goalRes, principal); err != nil {
			t.Fatalf("Reserve(goal_segment) error = %v", err)
		}
		claim, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: goalRes.Key, CellEpoch: 1, LeaseDuration: time.Minute, At: now,
		}, principal)
		if err != nil {
			t.Fatalf("Claim(goal_segment) error = %v", err)
		}
		fence := execution.Fence{Key: goalRes.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1}

		recorder := &invariantActionUsageRecorder{
			onBound: func(sessionID string) {
				if err := svc.BindSession(ctx, fence, sessionID); err != nil {
					t.Errorf("BindSession(%q) error = %v", sessionID, err)
				}
			},
		}
		runCtx := looppkg.ContextWithActionUsageReporter(ctx, recorder)

		// Goal executor reports liveness-only session; it MUST NOT invoke ReportActionSessionBound.
		looppkg.ReportActionLivenessSession(runCtx, "sess-goal-owned")
		if recorder.livenessSessionID != "sess-goal-owned" {
			t.Fatalf("livenessSessionID = %q, want sess-goal-owned", recorder.livenessSessionID)
		}
		if recorder.boundSessionID != "" {
			t.Fatalf("ReportActionLivenessSession unexpectedly triggered bound session %q", recorder.boundSessionID)
		}

		stored, err := svc.GetExecution(ctx, goalRes.ExecutionID)
		if err != nil {
			t.Fatalf("GetExecution(goal_segment) error = %v", err)
		}
		if stored.SessionID != "" {
			t.Fatalf("goal execution SessionID = %q, want empty (liveness-only must not bind)", stored.SessionID)
		}

		// Session-scoped release and generic boot mark-running do not own Goal liveness-only sessions.
		released, err := svc.ReleaseSession(ctx, execution.SessionRelease{
			ReadScope:   goalRes.ReadScope,
			WorkspaceID: goalRes.WorkspaceID,
			SessionID:   "sess-goal-owned",
			Reason:      "session stopped",
		}, principal)
		if err != nil || len(released) != 0 {
			t.Fatalf("ReleaseSession(goal liveness session) = %+v, %v; want 0 released", released, err)
		}
		if _, err := svc.RecoverOnBoot(ctx, execution.BootRecoveryRequest{
			Key:    goalRes.Key,
			Action: execution.BootRecoveryMarkRunning,
			Reason: "daemon_restart",
		}, principal); !errors.Is(err, execution.ErrInvalidStatusTransition) {
			t.Fatalf("RecoverOnBoot(mark_running on unbound Goal) error = %v, want ErrInvalidStatusTransition", err)
		}

		// Generic confirmed-death continuation rejects an empty bound session ID so Goal liveness-only
		// sessions are never transferred into generic death-resume ownership (9059ead4d).
		if _, err := looppkg.DeadNodeResumeRequestForExecution(
			stored,
			looppkg.WorkspaceID("ws-goal"),
			stored.SessionID,
			nil,
			3,
			"confirmed session death",
			principal,
			now.Add(time.Second),
		); !errors.Is(err, looppkg.ErrValidation) {
			t.Fatalf("DeadNodeResumeRequestForExecution(liveness-only Goal) error = %v, want ErrValidation", err)
		}

		// Contrast: ordinary run-agent ReportActionSessionBound DOES bind SessionID on the lease
		// and produces a valid confirmed-death continuation request.
		looppkg.ReportActionSessionBound(runCtx, "sess-bound-worker")
		afterBound, err := svc.GetExecution(ctx, goalRes.ExecutionID)
		if err != nil {
			t.Fatalf("GetExecution(after ReportActionSessionBound) error = %v", err)
		}
		if afterBound.SessionID != "sess-bound-worker" {
			t.Fatalf("SessionID after ReportActionSessionBound = %q, want sess-bound-worker", afterBound.SessionID)
		}
		req, err := looppkg.DeadNodeResumeRequestForExecution(
			afterBound,
			looppkg.WorkspaceID("ws-goal"),
			afterBound.SessionID,
			nil,
			3,
			"confirmed session death",
			principal,
			now.Add(time.Second),
		)
		if err != nil || req.SourceSessionID != "sess-bound-worker" {
			t.Fatalf("DeadNodeResumeRequestForExecution(bound worker) = %+v, %v; want sess-bound-worker", req, err)
		}
	})
}

type invariantActionUsageRecorder struct {
	boundSessionID    string
	livenessSessionID string
	onBound           func(string)
}

func (r *invariantActionUsageRecorder) ReportActionTokensUsed(int64) {}

func (r *invariantActionUsageRecorder) ReportActionSessionBound(sessionID string) {
	r.boundSessionID = sessionID
	if r.onBound != nil {
		r.onBound(sessionID)
	}
}

func (r *invariantActionUsageRecorder) ReportActionLivenessSession(sessionID string) {
	r.livenessSessionID = sessionID
}

func openInvariantGlobalDB(t *testing.T) *globaldb.GlobalDB {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), store.GlobalDatabaseName))
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := db.Close(context.Background()); closeErr != nil {
			t.Errorf("close invariant GlobalDB: %v", closeErr)
		}
	})
	return db
}

func mustInvariantService(
	t *testing.T,
	db *globaldb.GlobalDB,
	now func() time.Time,
	opts ...execution.Option,
) *execution.Service {
	t.Helper()
	allOpts := []execution.Option{execution.WithStore(db), execution.WithClock(now)}
	allOpts = append(allOpts, opts...)
	svc, err := execution.NewService(allOpts...)
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	return svc
}

func invariantDaemonActor() actor.Context {
	return actor.Context{
		Actor:     actor.Identity{Kind: actor.KindDaemon, Ref: "loop"},
		Origin:    actor.Origin{Kind: actor.OriginKindDaemon, Ref: "daemon.loop"},
		Authority: actor.Authority{Read: true, Write: true, CreateGlobal: true},
	}
}

func seedInvariantProfile(ctx context.Context, t *testing.T, db *globaldb.GlobalDB, id, name string, now time.Time) {
	t.Helper()
	if _, err := db.DB().ExecContext(
		ctx,
		`INSERT INTO profiles (id, name, color, icon, state, created_at)
		 VALUES (?, ?, '#4cb782', 'briefcase', 'active', ?)`,
		id, name, store.FormatTimestamp(now),
	); err != nil {
		t.Fatalf("seed profile %q: %v", id, err)
	}
}

func seedInvariantWorkspace(
	ctx context.Context,
	t *testing.T,
	db *globaldb.GlobalDB,
	id, rootDir string,
	now time.Time,
) {
	t.Helper()
	stamp := store.FormatTimestamp(now)
	if _, err := db.DB().ExecContext(
		ctx,
		`INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at)
		 VALUES (?, ?, '[]', ?, 'coder', ?, ?)`,
		id, rootDir, id, stamp, stamp,
	); err != nil {
		t.Fatalf("seed workspace %q: %v", id, err)
	}
}

func seedInvariantLoopRun(
	ctx context.Context,
	t *testing.T,
	db *globaldb.GlobalDB,
	runID, profileID, workspaceID, status string,
	now time.Time,
) {
	t.Helper()
	stamp := store.FormatTimestamp(now)
	if _, err := db.DB().ExecContext(ctx, `
		INSERT INTO loop_runs (
			id, profile_id, workspace_id, loop_name, status, generation,
			last_progress_at, budget_tokens, budget_wall_sec, budget_on_exceeded,
			tokens_used, pause_requested, inputs_json, created_at, started_at, origin_kind
		) VALUES (?, ?, ?, 'invariant-loop', ?, 1, ?, 100000, 3600, 'halt', 0, 0, '{}', ?, ?, 'catalog')`,
		runID, profileID, workspaceID, status, stamp, stamp, stamp,
	); err != nil {
		t.Fatalf("seed loop_run %q: %v", runID, err)
	}
	if _, err := db.DB().ExecContext(ctx, `
		INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at)
		VALUES (?, 1, 0, 'initial', ?)`,
		runID, stamp,
	); err != nil {
		t.Fatalf("seed loop_generations %q: %v", runID, err)
	}
}

func reserveInvariantWorker(
	ctx context.Context,
	t *testing.T,
	svc *execution.Service,
	profileID, workspaceID, runID, execID, nodeID string,
	epoch int64,
	now time.Time,
) execution.Reservation {
	t.Helper()
	gen := int64(1)
	itemIdx := int64(0)
	principal := invariantDaemonActor()
	res := execution.Reservation{
		Key: execution.Key{
			ReadScope:   actor.ReadScope{ProfileID: profileID},
			WorkspaceID: workspaceID,
			RunID:       runID,
			ExecutionID: execID,
		},
		Kind:           execution.KindWorker,
		Generation:     &gen,
		NodeID:         nodeID,
		ItemIndex:      &itemIdx,
		Attempt:        1,
		CellEpoch:      epoch,
		Origin:         principal.Origin,
		IdempotencyKey: "idem-" + execID,
		Metadata: jsontext.Value(
			`{"generation":1,"node_id":"` + nodeID + `","item_index":0,"attempt":1,"epoch":1}`,
		),
		QueuedAt: now,
	}
	if _, err := svc.Reserve(ctx, res, principal); err != nil {
		t.Fatalf("Reserve(%q) error = %v", execID, err)
	}
	return res
}
