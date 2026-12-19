package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSessionMoveMonitorRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		failResume bool
		commit     bool
	}{
		{name: "Should resume the ACP session and deliver a deferred monitor once after boot abort"},
		{name: "Should cancel the deferred monitor when boot abort cannot resume the owner", failResume: true},
		{name: "Should cancel a deferred monitor when the source commits", commit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, source, moves, input := newMoveTestSource(t)
			db := moves.journal.(*globaldb.GlobalDB)
			ctx := t.Context()
			acpID := source.Info().ACPSessionID
			if acpID == "" {
				t.Fatal("live source has no ACP session ID")
			}
			anchor := time.Now().UTC()
			monitors := newMoveMonitorService(t, db, h.manager, anchor)
			created, err := monitors.Create(ctx, monitor.Spec{
				SessionID:   source.ID,
				WorkspaceID: h.workspaceID,
				ProfileID:   source.Info().ProfileID,
				Kind:        monitor.KindTimer,
				Description: "Check build",
				Delay:       time.Hour,
			})
			requireMoveOK(t, err)
			requireMoveOK(t, monitors.Shutdown(ctx))
			requireMoveOK(t, h.manager.StopWithCause(ctx, source.ID, CauseMove, ""))
			requireMoveOK(t, h.manager.Shutdown(ctx))
			_, _, kid := moveTestCrypto(t, h.manager)
			const digest = "exported-manifest"
			snapshot, err := moveJSONText(moveSourceSnapshot{AccountID: input.AccountID, ProviderStopRequested: true,
				Attempts: []moveExport{{Digest: digest, Manifest: MoveManifest{Attempt: 1}}},
			})
			requireMoveOK(t, err)
			admitted, err := moveJSONText(input.Admission)
			requireMoveOK(t, err)
			requireMoveOK(t, db.InsertSessionMove(ctx, &store.SessionMove{
				MoveID: moveTestID, Role: store.MoveRoleSource, SessionID: source.ID,
				SourceSessionID: source.ID, SourceComputerID: "source", TargetComputerID: "target",
				Protocol: remoteproto.SessionMoveProtocol, Phase: store.MoveExporting, Generation: 1, Attempt: 1,
				SourceSigningKID: kid, PayloadDigest: digest, WorkspaceID: h.workspaceID,
				AdmittedJSON: admitted, SnapshotJSON: snapshot, DeadlineAt: anchor.Add(time.Hour),
			}))
			restarted := *h
			restarted.driver = newFakeDriver()
			if tc.failResume {
				restarted.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
					return nil, errors.New("provider cannot resume")
				}
			}
			restarted.manager = newManagerWithHarness(
				t,
				&restarted,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
			)
			cleanupTestManager(t, restarted.manager)
			moveTestCrypto(t, restarted.manager)
			monitors = newMoveMonitorService(t, db, restarted.manager, created.DeadlineAt)
			moves = NewMoveService(restarted.manager, db, moves.worktrees, moves.options, moves.env)
			moves.env.CancelMonitors = func(id string) { monitors.CancelSession(id) }
			requireMoveOK(t, monitors.Recover(ctx))
			before, err := db.LoadMonitors(ctx)
			requireMoveOK(t, err)
			if len(before) != 1 || before[0].Monitor.ID != created.ID ||
				before[0].Monitor.Status != monitor.StatusActive ||
				before[0].OwnerCheckFailedAt == nil || before[0].OwnerCheckFailedAt.IsZero() {
				t.Fatalf("monitor after the transient boot owner check = %+v", before)
			}
			if tc.commit {
				_, err := moves.Decide(
					ctx,
					moveTestID,
					MoveDecisionInput{Decision: "commit", PreparedReceipt: MovePreparedReceipt{
						MoveID:           moveTestID,
						SessionID:        "arrived",
						ComputerID:       "target",
						ManifestDigest:   digest,
						Attempt:          1,
						PolicyDigest:     input.Admission.PolicyDigest,
						SourceSigningKID: kid,
						ProfileID:        input.Admission.Target.ProfileID,
					}},
				)
				requireMoveOK(t, err)
			} else {
				requireMoveOK(t, moves.Recover(ctx))
			}
			row, err := moves.Journal(ctx, moveTestID)
			requireMoveOK(t, err)
			switch {
			case tc.commit:
				requireMoveEqual(t, store.MoveCommitted, row.Phase)
			case tc.failResume:
				requireMoveEqual(t, store.MoveAborted, row.Phase)
				requireMoveEqual(t, "failed", row.RuntimeResume)
			default:
				requireMoveEqual(t, store.MoveAborted, row.Phase)
				requireMoveEqual(t, "resumed", row.RuntimeResume)
			}
			if tc.failResume || tc.commit {
				after, err := db.LoadMonitors(ctx)
				requireMoveOK(t, err)
				if len(after) != 1 || after[0].Monitor.Status != monitor.StatusCanceled {
					t.Fatalf("monitor after %s move = %+v, want canceled", row.Phase, after)
				}
				requireMoveEqual(t, 0, len(monitors.List(source.ID)))
				admitted, err := restarted.manager.SyntheticWakeAdmitted(ctx, source.ID, "monitor:"+created.ID)
				requireMoveOK(t, err)
				requireMoveEqual(t, false, admitted)
				return
			}
			testutil.Eventually(t, "monitor redelivery after boot abort", 8*time.Second, func() bool {
				records, err := db.LoadMonitors(ctx)
				return err == nil && len(records) == 1 && records[0].Monitor.Status == monitor.StatusFired
			})
			info, err := restarted.manager.Status(ctx, source.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, acpID, info.ACPSessionID)
			// UT-047. The resumed owner can admit a managed write after boot abort.
			_, release, err := restarted.manager.GuardSessionMoveWrite(ctx, source.ID)
			requireMoveOK(t, err)
			release()
			admittedWake, err := restarted.manager.SyntheticWakeAdmitted(ctx, source.ID, "monitor:"+created.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, true, admittedWake)
			requireMoveOK(t, restarted.manager.WaitForPromptDrains(ctx))
			restarted.driver.mu.Lock()
			defer restarted.driver.mu.Unlock()
			requireMoveEqual(t, 1, len(restarted.driver.promptCalls))
		})
	}
}

type moveMonitorWaker struct{ manager *Manager }

func (w moveMonitorWaker) WakeSession(ctx context.Context, notice monitor.Notification) error {
	_, err := w.manager.EnqueueSyntheticWake(ctx, notice.Monitor.SessionID, SyntheticPromptOpts{
		MessageID: notice.WakeMessageID(), Message: notice.Message(),
		Metadata: acp.PromptSyntheticMeta{
			Kind:        acp.PromptSyntheticKindMonitor,
			Reason:      "monitor_" + notice.Outcome.Reason,
			WakeEventID: notice.Monitor.ID,
		},
	})
	return err
}

type moveMonitorOwners struct{ *Manager }

func (o moveMonitorOwners) Binding(ctx context.Context, id string) (string, error) {
	return o.MonitorOwnerBinding(ctx, id)
}

func (o moveMonitorOwners) Resume(ctx context.Context, id, binding string) error {
	err := o.ResumeMonitorOwner(ctx, id, binding)
	if errors.Is(err, ErrMonitorOwnerStopped) {
		return monitor.ErrOwnerStopped
	}
	return err
}

func newMoveMonitorService(t *testing.T, db *globaldb.GlobalDB, manager *Manager, now time.Time) *monitor.Service {
	t.Helper()
	service, err := monitor.NewService(
		t.Context(),
		nil,
		moveMonitorWaker{manager},
		monitor.WithStore(
			db,
		),
		monitor.WithOwners(moveMonitorOwners{manager}),
		monitor.WithClock(func() time.Time { return now }),
	)
	requireMoveOK(t, err)
	t.Cleanup(func() { requireMoveOK(t, service.Shutdown(testutil.Context(t))) })
	return service
}
