//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspace"
)

type providerHoldObserver struct {
	viewed                         bool
	sessionID, approvalID, message string
	dispatches                     atomic.Int64
}

func (o *providerHoldObserver) SessionWatched(string) bool { return o.viewed }
func (o *providerHoldObserver) SteerProviderHold(_ context.Context, id, _, approval, message string) error {
	o.sessionID, o.approvalID, o.message = id, approval, message
	return nil
}
func (o *providerHoldObserver) DispatchApproval(context.Context, *tools.ApprovalStatus) (json.RawMessage, error) {
	o.dispatches.Add(1)
	return nil, nil
}

func TestProviderHoldIntegration(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name            string
		restart, expire bool
	}{
		{"Should consume only the exact child request after its wake", false, false},
		{"Should preserve the permission across a daemon restart", true, false},
		{"Should expire the permission thirty minutes after the wake", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := tools.WithApprovalProfile(t.Context(), store.DefaultProfileID)
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			var db *globaldb.GlobalDB
			var coordinator tools.ApprovalCoordinator
			observer := new(providerHoldObserver)
			now := time.Now().UTC().Truncate(time.Millisecond)
			gate := &daemonActionGate{
				ask:    func(context.Context, string, string) (bool, error) { return false, nil },
				record: func(context.Context, agentinstance.ActionDecision) error { return nil },
			}
			open := func() {
				t.Helper()
				var err error
				db, err = openDaemonTestGlobalDBAtPath(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				gate.actCalls = db
				coordinator, err = tools.NewApprovalCoordinator(db, observer)
				if err != nil {
					t.Fatal(err)
				}
				gate.providerHolds.Store(&providerHolds{store: db, sessions: observer, coordinator: coordinator,
					timeout: func() time.Duration { return 12 * time.Hour }, now: func() time.Time { return now }})
				if err := coordinator.Recover(ctx); err != nil {
					t.Fatal(err)
				}
			}
			closeStore := func() {
				t.Helper()
				if err := coordinator.Close(); err != nil {
					t.Error(err)
				}
				var count int
				if err := db.ReadDB().
					QueryRowContext(context.Background(), "SELECT count(*) FROM external_operations").
					Scan(&count); err != nil || count != 0 ||
					observer.dispatches.Load() != 0 {
					t.Errorf(
						"provider operations = %d, dispatches = %d, error = %v",
						count,
						observer.dispatches.Load(),
						err,
					)
				}
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			}
			open()
			t.Cleanup(closeStore)
			if err := db.InsertWorkspace(
				ctx,
				workspace.Workspace{ID: "ws", Name: "workspace", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now},
			); err != nil {
				t.Fatal(err)
			}
			instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
				ProfileID:         store.DefaultProfileID,
				WorkspaceID:       "ws",
				AgentName:         "coder",
				PermissionCeiling: "{}",
				CreatedByKind:     "human",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			main := store.SessionInfo{
				ID:            "main",
				ProfileID:     instance.ProfileID,
				WorkspaceID:   "ws",
				AgentName:     "coder",
				SessionType:   "user",
				State:         "active",
				RuntimeStatus: store.SessionRuntimeUnbound,
			}
			if _, err := db.RegisterInstanceSession(ctx, &main, instance.ID, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Instances().BindMain(ctx, instance.ID, main.ID); err != nil {
				t.Fatal(err)
			}
			child := store.SessionInfo{
				ID:            "child",
				ProfileID:     instance.ProfileID,
				WorkspaceID:   "ws",
				AgentName:     "worker",
				SessionType:   "spawned",
				State:         "active",
				RuntimeStatus: store.SessionRuntimeUnbound,
				Lineage: &store.SessionLineage{
					Kind:            store.LineageKindSpawn,
					SpawnDepth:      1,
					ParentSessionID: main.ID,
					RootSessionID:   main.ID,
					SpawnRole:       "worker",
				},
			}
			if err := db.RegisterSession(ctx, &child); err != nil {
				t.Fatal(err)
			}
			gate.status = func(_ context.Context, id string) (*session.Info, error) {
				info := &session.Info{ID: id, ProfileID: instance.ProfileID, WorkspaceID: "ws", Provider: "provider"}
				if id == child.ID {
					info.Lineage = child.Lineage
				} else {
					info.InstanceID = instance.ID
				}
				return info, nil
			}
			input := acp.ProviderAction{
				SessionID:    child.ID,
				TurnID:       "source",
				Kind:         "execute",
				CallID:       "original",
				HasAllowOnce: true,
				Level:        config.PermissionModeApproveReads,
				Input:        json.RawMessage(`{"command":"go","args":["build"]}`),
			}
			decide := func(a acp.ProviderAction) acp.ProviderActionResult {
				t.Helper()
				out, err := gate.provider(ctx, a)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			transfer := func(a acp.ProviderAction) string {
				t.Helper()
				out := decide(a)
				if out.Decision != acp.PermissionDecisionPending || out.Hold == nil || out.Hold.Delay != 0 {
					t.Fatalf("decision = %+v", out)
				}
				notify, err := out.Hold.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				notify()
				if observer.sessionID != child.ID || observer.approvalID == "" {
					t.Fatalf("notice = %s %s", observer.sessionID, observer.approvalID)
				}
				return observer.approvalID
			}
			observer.viewed = true
			if answer := decide(input); answer.Hold == nil || answer.Hold.Delay != 15*time.Second {
				t.Fatalf("presence = %+v", answer)
			}
			observer.viewed = false
			unavailable := input
			unavailable.HasAllowOnce = false
			if got := decide(unavailable); got.Hold != nil || got.Decision != acp.PermissionDecisionPending {
				t.Fatalf("missing allow-once = %+v", got)
			}
			unavailable = input
			unavailable.Input = nil
			if got := decide(unavailable); got.Hold != nil || got.Decision != acp.PermissionDecisionPending {
				t.Fatalf("missing input = %+v", got)
			}
			if _, err := db.DB().ExecContext(ctx, `INSERT INTO automation_runs
				(id,job_id,profile_id,workspace_id,status,session_id,queue_session_id,queue_message_id,turn_id,metadata_json)
				VALUES('held-act','job',?,'ws','running','child','child','job:held-act','source',?)`,
				instance.ProfileID, `{"actions":[],"act_main_session":"main"}`); err != nil {
				t.Fatal(err)
			}
			owner, err := db.DeliveryMain(ctx, child.ID)
			if err != nil || owner.SessionID != child.ID || owner.InstanceID != instance.ID {
				t.Fatalf("Act delivery destination=%+v, error=%v", owner, err)
			}
			id := transfer(input)
			stored, err := db.GetApproval(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(
				stored.Target.Payload,
				&payload,
			); err != nil ||
				payload.Reason != "approval_required" {
				t.Fatalf("held reason=%q err=%v", payload.Reason, err)
			}
			var decision, tool, approval string
			if err := db.ReadDB().QueryRowContext(ctx, `SELECT
				json_extract(metadata_json,'$.actions[0].decision'), json_extract(metadata_json,'$.actions[0].tool_id'),
				json_extract(metadata_json,'$.actions[0].approval_id') FROM automation_runs WHERE id='held-act' `).
				Scan(&decision, &tool, &approval); err != nil || decision != "held" || tool != "acp__execute" || approval != id {
				t.Fatalf("Act decision=%s tool=%s approval=%s error=%v", decision, tool, approval, err)
			}
			input.Input = json.RawMessage(`{"args":["build"],"command":"go"}`)
			input.CallID = "repeat"
			if got := transfer(input); got != id {
				t.Fatalf("duplicate = %q", got)
			}
			if err := coordinator.Resolve(ctx, id, tools.ApprovalApproved); err != nil {
				t.Fatal(err)
			}
			if got := transfer(
				input,
			); got != id ||
				!strings.Contains(observer.message, "approved, it runs in the next turn") {
				t.Fatalf("before wake = %q %q", got, observer.message)
			}
			wake, previous, err := db.ApprovalWake(ctx, id)
			if err != nil || wake.Target != child.ID || wake.Grant != "waiting" || wake.TurnID != "source" {
				t.Fatalf("wake = %+v, %v", wake, err)
			}
			queue, err := inputqueue.New(db, inputqueue.Config{QueueCap: 8}, inputqueue.WithClock(func() time.Time {
				return now
			}))
			if err != nil {
				t.Fatal(err)
			}
			insert, err := queue.PrepareQueue(inputqueue.InputRequest{
				SessionID: child.ID,
				MessageID: wake.MessageID(),
				Text:      "Repeat the approved call.",
			})
			if err != nil {
				t.Fatal(err)
			}
			metadata, err := json.Marshal(acp.PromptSyntheticMeta{
				Kind: "approval_result", Reason: "approval_resolved", WakeEventID: wake.ID,
				OriginSessionID: wake.SessionID, RequestID: wake.MessageID(),
			})
			if err != nil {
				t.Fatal(err)
			}
			insert.TurnID = "wake"
			insert.OwnerKind = store.SessionInputOwnerSynthetic
			insert.SyntheticPrompt = &store.SessionInputSyntheticPrompt{RunID: "run", Metadata: metadata}
			entry, err := db.QueueApprovalWake(ctx, wake, &previous, insert)
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Hour)
			claimed, ok, err := db.ClaimSelectedSessionInput(ctx, child.ID, entry.ID, now)
			if err != nil || !ok || claimed.Status != store.SessionInputQueueStatusDispatching ||
				claimed.MessageID != wake.MessageID() || claimed.TurnID != insert.TurnID {
				t.Fatalf("claimed wake = %+v, %v", claimed, err)
			}
			if err := db.ReadyProviderGrant(ctx, id, child.ID, now); err != nil {
				t.Fatal(err)
			}
			if test.restart {
				closeStore()
				open()
			}
			if err := db.ReadyProviderGrant(ctx, id, child.ID, now.Add(20*time.Minute)); err != nil {
				t.Fatal(err)
			}
			status, err := coordinator.Status(ctx, id)
			if err != nil || status.ExecutionStatus != "" || status.GrantExpiresAt == nil ||
				!status.GrantExpiresAt.Equal(now.Add(30*time.Minute)) {
				t.Fatalf("ready = %+v, %v", status, err)
			}
			changed := input
			changed.Input = json.RawMessage(`{"command":"go","args":["install"]}`)
			if got := decide(changed); got.Decision != acp.PermissionDecisionPending || got.Hold == nil {
				t.Fatalf("changed input = %+v", got)
			}
			changed = input
			changed.SessionID = main.ID
			if got := decide(changed); got.Decision != acp.PermissionDecisionPending {
				t.Fatalf("wrong session = %+v", got)
			}
			changed = input
			changed.Denied = true
			if got := decide(changed); got.Decision != acp.PermissionDecisionRejectOnce {
				t.Fatalf("hard denial = %+v", got)
			}
			if test.expire {
				now = now.Add(30 * time.Minute)
				if got := decide(input); got.Decision != acp.PermissionDecisionPending || got.Hold == nil {
					t.Fatalf("expired = %+v", got)
				}
				status, err = coordinator.Status(ctx, id)
				if err != nil || status.GrantState != "expired" {
					t.Fatalf("expiry = %+v, %v", status, err)
				}
				return
			}
			var runs, denialChecks atomic.Int64
			input.Rejected = func() bool { denialChecks.Add(1); return true }
			var wg sync.WaitGroup
			for range 2 {
				wg.Go(func() {
					out, err := gate.provider(ctx, input)
					if err != nil {
						t.Error(err)
						return
					}
					if out.Decision == acp.PermissionDecisionAllowOnce {
						runs.Add(1)
					} else if out.Decision != acp.PermissionDecisionRejectOnce {
						t.Errorf("repeat = %+v", out)
					}
				})
			}
			wg.Wait()
			if runs.Load() != 1 || denialChecks.Load() != 1 {
				t.Fatalf("runs = %d, denial reads = %d", runs.Load(), denialChecks.Load())
			}
			status, err = coordinator.Status(ctx, id)
			if err != nil || status.GrantState != "used" || status.ExecutionStatus != "" {
				t.Fatalf("used = %+v, %v", status, err)
			}
		})
	}
}
