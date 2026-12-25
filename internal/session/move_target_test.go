package session

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"crypto/rand"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/worktree"
)

type moveTargetTestWorktrees struct {
	MoveWorktrees
	db *globaldb.GlobalDB
}

func (w moveTargetTestWorktrees) PlanMoveBranch(
	_ context.Context,
	_ worktree.Workspace,
	branch, _ string,
) (string, error) {
	return branch, nil
}

func (w moveTargetTestWorktrees) CheckMovePrerequisites(
	context.Context,
	worktree.Workspace,
	[]string,
) (worktree.MovePrerequisites, error) {
	return worktree.MovePrerequisites{}, nil
}

func (w moveTargetTestWorktrees) ImportMove(
	ctx context.Context, ws worktree.Workspace, input worktree.ImportInput,
) (worktree.Worktree, error) {
	item := worktree.Worktree{
		ID: input.Create.ID, WorkspaceID: ws.ID, ProfileID: input.Create.ProfileID, Path: ws.Root,
		Branch: input.TargetBranch, Name: "Moved", State: worktree.StateReady, Origin: worktree.OriginManual,
		SetupState: worktree.SetupNone, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := input.BeforeBranchUpdate(
		ctx,
		worktree.MoveBranchUpdate{WorktreeID: item.ID, Branch: item.Branch},
	); err != nil {
		return worktree.Worktree{}, err
	}
	for _, step := range []string{"importing", "restoring", "restored", "setup_running", "setup_done"} {
		if err := input.OnStep(ctx, step); err != nil {
			return worktree.Worktree{}, err
		}
	}
	return item, w.db.Worktrees.Insert(ctx, item)
}

func (w moveTargetTestWorktrees) RollbackMoveImport(
	ctx context.Context,
	ws worktree.Workspace,
	update worktree.MoveBranchUpdate,
) error {
	return w.db.Worktrees.SetState(ctx, ws.ID, update.WorktreeID, worktree.StateDismissed, time.Now().UTC())
}

type moveTargetFixture struct {
	h        *harness
	db       *globaldb.GlobalDB
	s        *MoveService
	key      ed25519.PrivateKey
	manifest MoveManifest
	open     MovePartReader
	keyReads *atomic.Int64
}

func moveFixtureWorktreeResolver(db *globaldb.GlobalDB) WorktreeResolver {
	return &fakeSessionWorktreeResolver{
		resolve: func(ctx context.Context, ws, id string) (string, string, error) {
			wt, err := db.Worktrees.Get(ctx, ws, id)
			if err != nil {
				return "", "", err
			}
			return wt.ID, wt.Path, nil
		},
	}
}

func newMoveTargetFixture(t *testing.T) moveTargetFixture {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(
		t,
		WithSessionCatalog(db),
		WithSessionInputQueueStore(db),
		WithWorktreeResolver(moveFixtureWorktreeResolver(db)),
	)
	cleanupTestManager(t, h.manager)
	registerManagerInputQueueWorkspace(t, db, h)
	key, jwk, kid := moveTestCrypto(t, h.manager)
	ws := worktree.Workspace{ID: h.workspaceID, Root: h.workspace, Worktrees: config.DefaultWorktreesConfig()}
	reads := new(atomic.Int64)
	s := NewMoveService(
		h.manager,
		db,
		moveTargetTestWorktrees{db: db},
		config.DefaultSessionMoveConfig(),
		MoveEnvironment{
			TargetAvailable: func(context.Context) error { return nil },
			ResolveTarget: func(_ context.Context, _ string, profile string) (worktree.Workspace, string, error) {
				if profile == "" {
					profile = store.DefaultProfileID
				}
				return ws, profile, nil
			},
			ResolveRuntime: func(_ context.Context, _ MoveTarget, _ string, _ store.SessionPermissionPolicy, runtime MoveRuntime) (MoveRuntime, error) {
				return runtime, nil
			},
			AccountComputer: func(_ context.Context, id remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
				reads.Add(1)
				return remoteproto.AccountComputer{ID: id, AccountID: "account", SigningJWK: &jwk, SigningKID: kid}, nil
			},
		},
	)
	source := MoveIdentity{
		ComputerID: "source", Name: "MacBook",
		SessionID: "foreign-session",
	}
	copied, err := json.Marshal(movedTranscript{Generation: 1, ChainRoot: source, Items: []transcript.Entry{
		moveTestText("user-message", "user", "earlier work"),
	}})
	requireMoveOK(t, err)
	bundle := []byte("verified bundle part")
	policy := store.NormalizeSessionPermissionPolicy(store.SessionPermissionPolicy{})
	policyDigest, err := MoveContentDigest(policy)
	requireMoveOK(t, err)
	manifest := MoveManifest{
		MoveID:     moveTestID,
		Protocol:   remoteproto.SessionMoveProtocol,
		AccountID:  "account",
		Attempt:    1,
		Generation: 1,
		ChainRoot:  source,
		Source:     source,
		Target: MoveTarget{
			MoveComputer: MoveComputer{ComputerID: "target", Name: "devbox"}, ProfileID: store.DefaultProfileID,
			WorkspaceID: ws.ID, WorkspacePath: ws.Root,
		},
		Session: MoveSessionSummary{
			Title:            "Moved topic",
			AgentName:        "coder",
			PermissionPolicy: policy,
			Runtime:          MoveRuntime{Provider: "claude"},
		},
		SourceSigningKID:   kid,
		PolicyDigest:       policyDigest,
		SetupAllowanceMS:   ws.Worktrees.SetupTimeout.Milliseconds(),
		Git:                MoveGit{Branch: "topic", TargetBranch: "topic"},
		ContinuationPrompt: "Continue.",
		Parts:              []MovePart{describeMovePart("bundle", bundle), describeMovePart("transcript", copied)},
	}
	return moveTargetFixture{h: h, db: db, s: s, key: key, manifest: manifest, keyReads: reads,
		open: func(_ context.Context, part MovePart) (io.ReadCloser, error) {
			data := copied
			if part.Name == "bundle" {
				data = bundle
			}
			return io.NopCloser(bytes.NewReader(data)), nil
		},
	}
}

func (f *moveTargetFixture) restart(t *testing.T) {
	t.Helper()
	requireMoveOK(t, f.h.manager.Shutdown(t.Context()))
	restarted := *f.h
	restarted.driver = newFakeDriver()
	restarted.manager = newManagerWithHarness(t, &restarted, WithSessionCatalog(f.db), WithSessionInputQueueStore(f.db),
		WithWorktreeResolver(moveFixtureWorktreeResolver(f.db)))
	restarted.manager.SetMoveDecisionCrypto(nil, remoteproto.VerifyMoveDecision)
	f.h = &restarted
	f.s = NewMoveService(restarted.manager, f.db, f.s.worktrees, f.s.options, f.s.env)
	t.Cleanup(func() {
		ctx := testutil.Context(t)
		if err := restarted.manager.Shutdown(ctx); err != nil {
			t.Errorf("shutdown restarted session manager: %v", err)
		}
	})
}

func (f *moveTargetFixture) commit(t *testing.T, receipt MovePreparedReceipt) string {
	t.Helper()
	digest, err := MoveContentDigest(receipt)
	requireMoveOK(t, err)
	m := f.manifest
	token, err := remoteproto.SignMoveDecision(f.key, remoteproto.SignedDecision{
		Protocol:              m.Protocol,
		AccountID:             m.AccountID,
		MoveID:                m.MoveID,
		Generation:            m.Generation,
		Attempt:               m.Attempt,
		Decision:              "commit",
		ManifestDigest:        receipt.ManifestDigest,
		PreparedReceiptDigest: digest,
		Kid:                   m.SourceSigningKID,
		Source: remoteproto.MoveDecisionSource{
			ComputerID: remoteproto.ComputerID(m.Source.ComputerID),
			SessionID:  m.Source.SessionID,
		},
		Target: remoteproto.MoveDecisionTarget{
			ComputerID: remoteproto.ComputerID(m.Target.ComputerID),
		},
		IssuedAt: time.Now().Unix(),
	})
	requireMoveOK(t, err)
	return token
}

func TestSessionMovePreparedActivation(t *testing.T) {
	t.Parallel()
	t.Run("Should prepare a hidden session and activate once with the persisted key", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		receipt, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
		requireMoveOK(t, err)
		info, err := f.h.manager.Status(t.Context(), receipt.SessionID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.LineageKindMove, info.Lineage.Kind)
		requireMoveEqual(t, "Moved topic", info.Name)
		requireMoveEqual(t, "coder", info.AgentName)
		requireMoveEqual(t, "", info.ACPSessionID)
		requireMoveEqual(t, receipt.ProfileID, info.ProfileID)
		visible, err := f.h.manager.ListAll(t.Context())
		requireMoveOK(t, err)
		for _, item := range visible {
			if item.ID == receipt.SessionID {
				t.Fatal("prepared session appeared in the catalog")
			}
		}
		_, err = f.h.manager.SendPrompt(t.Context(), receipt.SessionID, SendPromptOpts{Message: "Should be refused."})
		requireMoveError(t, err, ErrSessionMoveInProgress)
		f.h.driver.mu.Lock()
		count := len(f.h.driver.startCalls)
		f.h.driver.mu.Unlock()
		requireMoveEqual(t, 0, count)
		row, err := f.s.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePrepared, row.Phase)
		requireMoveContains(t, row.SourceSigningJWK, "Ed25519")
		f.restart(t)
		requireMoveOK(t, f.s.Recover(t.Context()))
		row, err = f.s.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePrepared, row.Phase)
		info, err = f.h.manager.Status(t.Context(), receipt.SessionID)
		requireMoveOK(t, err)
		checkout, err := f.db.Worktrees.Get(t.Context(), info.WorkspaceID, info.WorktreeID)
		requireMoveOK(t, err)
		requireMoveEqual(t, worktree.StateReady, checkout.State)
		visible, err = f.h.manager.ListAll(t.Context())
		requireMoveOK(t, err)
		for _, item := range visible {
			if item.ID == receipt.SessionID {
				t.Fatal("prepared session appeared after restart")
			}
		}
		requireMoveError(t, f.s.Abort(t.Context(), moveTestID, "unsigned", "controller", "target", "account"),
			remoteproto.ErrMoveDecisionInvalid)
		row, err = f.s.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePrepared, row.Phase)
		requireMoveEqual(t, receipt.SessionID, row.SessionID)
		f.s.env.AccountComputer = func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
			f.keyReads.Add(1)
			return remoteproto.AccountComputer{}, errors.New("directory offline")
		}
		token := f.commit(t, receipt)
		first, err := f.s.Activate(t.Context(), moveTestID, token, "controller")
		requireMoveOK(t, err)
		second, err := f.s.Activate(t.Context(), moveTestID, token, "replacement")
		requireMoveOK(t, err)
		requireMoveEqual(t, first, second)
		selection, err := f.h.manager.RootLabels(
			t.Context(),
			store.LabelOwner{ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID, SessionID: receipt.SessionID},
		)
		requireMoveOK(t, err)
		requireMoveEqual(t, receipt.SessionID, selection.RootID)
		requireMoveEqual(t, 0, len(selection.LabelIDs))
		requireMoveEqual(t, "r0", selection.Revision)
		requireMoveEqual(t, int64(1), f.keyReads.Load())
		f.h.driver.mu.Lock()
		defer f.h.driver.mu.Unlock()
		requireMoveEqual(t, 1, len(f.h.driver.promptCalls))
	})

	t.Run("Should keep ownership active after a provider start fails", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		f.h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
			return nil, errors.New("provider unavailable")
		}
		receipt, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
		requireMoveOK(t, err)
		_, err = f.s.Activate(t.Context(), moveTestID, f.commit(t, receipt), "controller")
		requireMoveOK(t, err)
		testutil.Eventually(t, "stopped arrival session", 5*time.Second, func() bool {
			info, err := f.h.manager.Status(t.Context(), receipt.SessionID)
			return err == nil && info.State == StateStopped && info.Failure != nil &&
				strings.Contains(info.Failure.Summary, "provider")
		})
		row, err := f.s.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveActive, row.Phase)
	})

	t.Run("Should keep the message of the user until a provider starts", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		f.manifest.Monitors = []MoveMonitor{{Kind: "pull_request", Repository: "acme/project", Number: 123}}
		f.s.env.RecreatePRMonitor = func(context.Context, string, string, MoveMonitor) error { return nil }
		f.h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
			return nil, errors.New("provider unavailable")
		}
		starts := func() int {
			f.h.driver.mu.Lock()
			defer f.h.driver.mu.Unlock()
			return len(f.h.driver.startCalls)
		}
		receipt, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
		requireMoveOK(t, err)
		pending := func() []PendingInput {
			t.Helper()
			inputs, err := f.h.manager.ListPendingInputs(t.Context(), receipt.SessionID)
			requireMoveOK(t, err)
			return inputs
		}
		_, err = f.s.Activate(t.Context(), moveTestID, f.commit(t, receipt), "controller")
		requireMoveOK(t, err)
		var row store.SessionMove
		var resources moveTargetResources
		testutil.Eventually(t, "settled arrival", 5*time.Second, func() bool {
			var err error
			if row, err = f.s.Journal(t.Context(), moveTestID); err != nil {
				return false
			}
			resources, err = readMoveTargetResources(&row)
			return err == nil && resources.ArrivalSettled
		})

		// The stop of the session ends its monitors, so the kept notice does not promise one.
		held := pending()
		requireMoveEqual(t, 1, len(held))
		requireMoveContains(t, held[0].Text, "This session moved from MacBook to devbox.")
		requireMoveContains(t, held[0].Text, "Couldn't watch PR #123 on devbox.")
		requireMoveContains(t, held[0].Text, "Continue.")
		requireMoveEqual(t, 0, len(resources.MonitorsRecreated))

		// A daemon that stopped before it settled the arrival runs it again.
		failed := starts()
		resources.ArrivalSettled = false
		requireMoveOK(t, f.s.runMoveArrival(t.Context(), &row, &f.manifest, &resources))
		requireMoveEqual(t, true, resources.ArrivalSettled)
		requireMoveEqual(t, failed, starts())
		requireMoveEqual(t, 1, len(pending()))

		_, err = f.h.manager.Resume(t.Context(), receipt.SessionID)
		requireMoveOK(t, err)
		testutil.Eventually(t, "message queued again after a failed start", 5*time.Second, func() bool {
			inputs := pending()
			return starts() > failed && len(inputs) == 1 && inputs[0].Status == store.SessionInputQueueStatusQueued
		})
		requireMoveEqual(t, 0, len(managerPromptCalls(f.h)))

		f.h.driver.mu.Lock()
		f.h.driver.startHook = nil
		f.h.driver.mu.Unlock()
		_, err = f.h.manager.Resume(t.Context(), receipt.SessionID)
		requireMoveOK(t, err)
		testutil.Eventually(t, "delivered message", 5*time.Second, func() bool {
			return len(managerPromptCalls(f.h)) == 1 && len(pending()) == 0
		})
		requireMoveContains(t, managerPromptCalls(f.h)[0].Message, "Continue.")
		_, err = f.h.manager.Resume(t.Context(), receipt.SessionID)
		requireMoveOK(t, err)
		requireMoveEqual(t, 1, len(managerPromptCalls(f.h)))
	})
}

func TestPreparedMoveKeepsCopyAndReplayOmissionsSeparate(t *testing.T) {
	t.Parallel()
	f := newMoveTargetFixture(t)
	copied := movedTranscript{Generation: f.manifest.Generation, ChainRoot: f.manifest.ChainRoot}
	for i := range 16 {
		copied.Items = append(copied.Items,
			moveTestText(fmt.Sprintf("earlier-%d", i), "user", strings.Repeat("earlier work ", 1024)))
	}
	data, err := fitMovedTranscript(&copied, f.s.options.MaxTranscriptBytes)
	requireMoveOK(t, err)
	requireMoveEqual(t, 0, copied.OmittedCount)
	f.manifest.Parts[1] = describeMovePart("transcript", data)
	receipt, err := f.s.Prepare(
		t.Context(),
		&f.manifest,
		"controller",
		func(ctx context.Context, part MovePart) (io.ReadCloser, error) {
			if part.Name == "transcript" {
				return io.NopCloser(bytes.NewReader(data)), nil
			}
			return f.open(ctx, part)
		},
	)
	requireMoveOK(t, err)
	info, err := f.h.manager.Status(t.Context(), receipt.SessionID)
	requireMoveOK(t, err)
	derivation := info.Derivation
	if derivation == nil || derivation.History == nil || derivation.History.CopyOmittedCount == nil {
		t.Fatalf("prepared derivation = %+v", derivation)
	}
	requireMoveEqual(t, store.LineageKindMove, derivation.Kind)
	requireMoveEqual(t, f.manifest.Source.SessionID, derivation.SourceSessionID)
	history := derivation.History
	requireMoveEqual(t, 0, *history.CopyOmittedCount)
	requireMoveEqual(t, len(copied.Items), history.MessageCount)
	if history.ReplayOmittedCount == 0 || history.ReplayMessageCount+history.ReplayOmittedCount != len(copied.Items) {
		t.Fatalf("prepared replay counts = %+v, copied items = %d", history, len(copied.Items))
	}
}

func TestSessionMoveTargetCheck(t *testing.T) {
	t.Parallel()
	t.Run("Should bind target profile and setup allowance and report the runtime fallback", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		f.s.env.ResolveRuntime = func(_ context.Context, target MoveTarget, agent string, _ store.SessionPermissionPolicy, runtime MoveRuntime) (MoveRuntime, error) {
			if target.ProfileID != store.DefaultProfileID || agent != "coder" {
				return MoveRuntime{}, errors.New("runtime resolved outside the target profile")
			}
			return MoveRuntime{
				Provider:       "claude",
				Model:          "target-default",
				RequestedModel: runtime.Model,
				Fallback:       true,
			}, nil
		}
		input := MoveTargetCheck{
			MoveID:           moveTestID,
			AccountID:        "account",
			Source:           f.manifest.Source,
			SourceSigningKID: f.manifest.SourceSigningKID,
			Target:           f.manifest.Target.MoveComputer,
			Branch:           "topic",
			Session:          f.manifest.Session,
		}
		input.Session.Runtime.Model = "missing"
		check, err := f.s.CheckTarget(t.Context(), &input)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.DefaultProfileID, check.Target.ProfileID)
		requireMoveEqual(t, f.manifest.SetupAllowanceMS, check.SetupAllowanceMS)
		requireMoveEqual(t, true, check.Runtime.Fallback)
		requireMoveEqual(t, "target-default", check.Runtime.Model)
		requireMoveEqual(t, f.manifest.PolicyDigest, check.PolicyDigest)
		input.Session.PermissionPolicy.WorkspacePaths = []string{"/an/absolute/source/path"}
		_, err = f.s.CheckTarget(t.Context(), &input)
		requireMoveEqual(t, "move_policy_unsupported", MoveErrorCode(err))
		pathErr, ok := errors.AsType[*MovePolicyPathError](err)
		if !ok || pathErr.Path != "/an/absolute/source/path" {
			t.Fatalf("error %v does not carry blocking path /an/absolute/source/path", err)
		}
	})
}

func TestSessionMoveAbortBeforePrepare(t *testing.T) {
	t.Parallel()
	t.Run("Should verify a deferred abort before allowing a matching payload", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		s := f.s
		manifest := f.manifest
		token, err := remoteproto.SignMoveDecision(f.key, remoteproto.SignedDecision{
			Protocol:   manifest.Protocol,
			AccountID:  manifest.AccountID,
			MoveID:     manifest.MoveID,
			Generation: manifest.Generation,
			Source: remoteproto.MoveDecisionSource{
				ComputerID: remoteproto.ComputerID(manifest.Source.ComputerID),
				SessionID:  manifest.Source.SessionID,
			},
			Target: remoteproto.MoveDecisionTarget{
				ComputerID: remoteproto.ComputerID(manifest.Target.ComputerID),
			},
			Decision: "abort",
			IssuedAt: time.Now().Unix(),
		})
		requireMoveOK(t, err)
		directory := s.env.AccountComputer
		s.env.AccountComputer = func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
			return remoteproto.AccountComputer{}, errors.New("directory offline")
		}
		requireMoveOK(
			t,
			s.Abort(t.Context(), manifest.MoveID, token, "controller", manifest.Target.ComputerID, manifest.AccountID),
		)
		row, err := s.Journal(t.Context(), manifest.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveAbortUnverified, row.Phase)
		_, err = s.Prepare(t.Context(), &manifest, "controller", f.open)
		requireMoveError(t, err, ErrMoveSourceKeyUnavailable)
		s.env.AccountComputer = directory
		_, err = s.Prepare(t.Context(), &manifest, "controller", f.open)
		requireMoveError(t, err, ErrMoveAborted)
		row, err = s.Journal(t.Context(), manifest.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveAborted, row.Phase)
		requireMoveEqual(t, "", row.SessionID)
	})

	t.Run("Should reject delayed prepare without changing an unsupported pending abort", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		ctx := t.Context()
		manifest := f.manifest
		requireMoveOK(t, f.db.InsertSessionMove(ctx, &store.SessionMove{
			MoveID:           manifest.MoveID,
			Role:             store.MoveRoleTarget,
			Protocol:         "session_move/999",
			Phase:            store.MoveAbortUnverified,
			Generation:       manifest.Generation,
			SourceComputerID: manifest.Source.ComputerID,
			SourceSessionID:  manifest.Source.SessionID,
			TargetComputerID: manifest.Target.ComputerID,
			DecisionToken:    "decision encoded by a future protocol",
		}))
		before, found, err := f.db.SessionMove(ctx, manifest.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, true, found)

		_, err = f.s.Prepare(ctx, &manifest, "replacement", f.open)
		requireMoveError(t, err, remoteproto.ErrMoveProtocolUnsupported)

		after, found, err := f.db.SessionMove(ctx, manifest.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, true, found)
		requireMoveEqual(t, before, after)
	})
}

func TestSessionMoveBoundProfile(t *testing.T) {
	t.Parallel()
	t.Run("Should prepare and activate in the preflight profile after the active profile changes", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		ctx := t.Context()
		active := store.DefaultProfileID
		const otherID = "00000000000000000000000002"
		requireMoveOK(
			t,
			f.db.ExecuteProfileWrite(
				ctx,
				"create alternate move-test profile",
				func(exec globaldb.ProfileWriteExecutor) error {
					_, err := exec.ExecContext(
						ctx,
						`INSERT INTO profiles (id, name, color, emoji, created_at) VALUES (?, 'other', '#222222', 'x', ?)`,
						otherID,
						store.FormatTimestamp(f.h.manager.now()),
					)
					return err
				},
			),
		)
		resolve := f.s.env.ResolveTarget
		f.s.env.ResolveTarget = func(ctx context.Context, key, requested string) (worktree.Workspace, string, error) {
			if requested == "" {
				requested = active
			}
			return resolve(ctx, key, requested)
		}
		in := MoveTargetCheck{
			MoveID:           moveTestID,
			AccountID:        f.manifest.AccountID,
			Source:           f.manifest.Source,
			SourceSigningKID: f.manifest.SourceSigningKID,
			Target:           f.manifest.Target.MoveComputer,
			Branch:           f.manifest.Git.Branch,
			Session:          f.manifest.Session,
		}
		before, err := f.s.CheckTarget(ctx, &in)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.DefaultProfileID, before.Target.ProfileID)
		active = otherID
		current, err := f.s.CheckTarget(ctx, &in)
		requireMoveOK(t, err)
		requireMoveEqual(t, otherID, current.Target.ProfileID)
		f.manifest.Target = before.Target
		receipt, err := f.s.Prepare(ctx, &f.manifest, "controller", f.open)
		requireMoveOK(t, err)
		requireMoveEqual(t, before.Target.ProfileID, receipt.ProfileID)
		_, err = f.s.Activate(ctx, moveTestID, f.commit(t, receipt), "controller")
		requireMoveOK(t, err)
		requireMoveOK(t, f.h.manager.WaitForPromptDrains(ctx))
		info, err := f.h.manager.Status(ctx, receipt.SessionID)
		requireMoveOK(t, err)
		requireMoveEqual(t, before.Target.ProfileID, info.ProfileID)
		row, err := f.s.Journal(ctx, moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveActive, row.Phase)
	})
}

// UT-040 and UT-124. Replays bind both the manifest and each part's raw bytes.
func TestSessionMovePrepareReplay(t *testing.T) {
	t.Run("Should reject a changed manifest or same-length transcript on a prepared attempt", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		receipt, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
		requireMoveOK(t, err)

		changed := f.manifest
		changed.Session.Title = "A different title"
		_, err = f.s.Prepare(t.Context(), &changed, "controller", f.open)
		requireMoveError(t, err, ErrMoveConflict)

		_, err = f.s.Prepare(
			t.Context(),
			&f.manifest,
			"controller",
			func(ctx context.Context, part MovePart) (io.ReadCloser, error) {
				if part.Name != "transcript" {
					return f.open(ctx, part)
				}
				return io.NopCloser(bytes.NewReader(bytes.Repeat([]byte{'x'}, int(part.Bytes)))), nil
			},
		)
		requireMoveError(t, err, ErrMoveConflict)

		replay, err := f.s.Prepare(t.Context(), &f.manifest, "replacement", f.open)
		requireMoveOK(t, err)
		requireMoveEqual(t, receipt, replay)
	})
	t.Run("Should reject an attachment replay with different bytes of the same length", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		ctx := t.Context()
		fs, err := attachments.OpenFilesystemAttachmentStore(ctx, attachments.FilesystemStoreConfig{
			Root:      t.TempDir(),
			Retention: attachments.AttachmentRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour},
			Limits:    attachments.StoreLimits{MaxFileBytes: 1 << 16, AllowedMIME: []string{"text/plain"}},
		})
		requireMoveOK(t, err)
		original := []byte("original attachment")
		ref, err := fs.Put(ctx, attachments.PutRequest{
			WorkspaceID: f.manifest.Target.WorkspaceID, SessionID: f.manifest.Source.SessionID,
			Name: "trace.txt", Data: original,
		})
		requireMoveOK(t, err)
		f.s.env.Attachments = fs
		copied, err := json.Marshal(movedTranscript{
			Generation: f.manifest.Generation, ChainRoot: f.manifest.ChainRoot,
			Attachments: []movedAttachment{{ID: ref.ID, Name: ref.Name, Copied: true}},
		})
		requireMoveOK(t, err)
		attachment := "attachment/" + ref.ID
		f.manifest.Parts[1] = describeMovePart("transcript", copied)
		f.manifest.Parts = append(f.manifest.Parts, describeMovePart(attachment, original))
		reader := func(content []byte) func(context.Context, MovePart) (io.ReadCloser, error) {
			return func(ctx context.Context, part MovePart) (io.ReadCloser, error) {
				switch part.Name {
				case "transcript":
					return io.NopCloser(bytes.NewReader(copied)), nil
				case attachment:
					return io.NopCloser(bytes.NewReader(content)), nil
				default:
					return f.open(ctx, part)
				}
			}
		}
		receipt, err := f.s.Prepare(ctx, &f.manifest, "controller", reader(original))
		requireMoveOK(t, err)
		_, err = f.s.Prepare(ctx, &f.manifest, "controller", reader(bytes.Repeat([]byte{'x'}, len(original))))
		requireMoveError(t, err, ErrMoveConflict)
		replay, err := f.s.Prepare(ctx, &f.manifest, "replacement", reader(original))
		requireMoveOK(t, err)
		requireMoveEqual(t, receipt, replay)
	})
}

// UT-120. Only the source key and the exact prepared receipt authorize activation.
func TestSessionMoveDecisionsBindPreparedReceipt(t *testing.T) {
	t.Run("Should preserve a prepared copy after unrelated decisions", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		receipt, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
		requireMoveOK(t, err)
		tok := f.commit(t, receipt)
		claims, err := remoteproto.ReadMoveDecisionHint(tok)
		requireMoveOK(t, err)
		_, other, err := ed25519.GenerateKey(rand.Reader)
		requireMoveOK(t, err)
		wrongKey := claims
		wrongKey.Kid = ""
		unrelated, err := remoteproto.SignMoveDecision(other, wrongKey)
		requireMoveOK(t, err)
		_, err = f.s.Activate(t.Context(), moveTestID, unrelated, "controller")
		requireMoveError(t, err, remoteproto.ErrMoveDecisionInvalid)
		for _, alter := range []func(*remoteproto.SignedDecision){
			func(d *remoteproto.SignedDecision) { d.Attempt++ },
			func(d *remoteproto.SignedDecision) { d.PreparedReceiptDigest = "another-receipt" },
			func(d *remoteproto.SignedDecision) { d.ManifestDigest = "another-manifest" },
			func(d *remoteproto.SignedDecision) { d.Decision = "abort" },
		} {
			changed := claims
			alter(&changed)
			token, err := remoteproto.SignMoveDecision(f.key, changed)
			requireMoveOK(t, err)
			_, err = f.s.Activate(t.Context(), moveTestID, token, "controller")
			requireMoveError(t, err, remoteproto.ErrMoveDecisionInvalid)
		}
		requireMoveError(
			t,
			f.s.Abort(t.Context(), moveTestID, tok, "controller", "target", "account"),
			remoteproto.ErrMoveDecisionInvalid,
		)
		row, err := f.s.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePrepared, row.Phase)
		requireMoveEqual(t, "", row.DecisionToken)
	})
}

// UT-121. A valid early abort is a tombstone, an invalid one has no authority.
func TestSessionMoveEarlyAbortVerification(t *testing.T) {
	for _, tc := range []struct {
		name            string
		valid, deferred bool
	}{
		{"Should refuse late prepare after an immediately verified abort", true, false},
		{"Should leave no record for an invalid abort with a reachable directory", false, false},
		{"Should discard an invalid pending proof when the directory returns", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveTargetFixture(t)
			m := f.manifest
			key := f.key
			if !tc.valid {
				_, other, err := ed25519.GenerateKey(rand.Reader)
				requireMoveOK(t, err)
				key = other
			}
			token, err := remoteproto.SignMoveDecision(key, remoteproto.SignedDecision{
				Protocol:   m.Protocol,
				AccountID:  m.AccountID,
				MoveID:     m.MoveID,
				Generation: m.Generation,
				Source: remoteproto.MoveDecisionSource{
					ComputerID: remoteproto.ComputerID(m.Source.ComputerID),
					SessionID:  m.Source.SessionID,
				},
				Target:   remoteproto.MoveDecisionTarget{ComputerID: remoteproto.ComputerID(m.Target.ComputerID)},
				Decision: "abort",
				IssuedAt: time.Now().Unix(),
			})
			requireMoveOK(t, err)
			directory := f.s.env.AccountComputer
			if tc.deferred {
				f.s.env.AccountComputer = func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
					return remoteproto.AccountComputer{}, errors.New("directory offline")
				}
			}
			err = f.s.Abort(t.Context(), m.MoveID, token, "controller", m.Target.ComputerID, m.AccountID)
			if !tc.valid && !tc.deferred {
				requireMoveError(t, err, remoteproto.ErrMoveDecisionInvalid)
				_, err = f.s.Journal(t.Context(), m.MoveID)
				requireMoveError(t, err, ErrMoveNotFound)
				return
			}
			requireMoveOK(t, err)
			if tc.valid {
				_, err := f.s.Prepare(t.Context(), &m, "controller", f.open)
				requireMoveError(t, err, ErrMoveAborted)
				return
			}
			_, err = f.s.Prepare(t.Context(), &m, "controller", f.open)
			requireMoveError(t, err, ErrMoveSourceKeyUnavailable)
			f.s.env.AccountComputer = directory
			receipt, err := f.s.Prepare(t.Context(), &m, "controller", f.open)
			requireMoveOK(t, err)
			requireMoveEqual(t, m.MoveID, receipt.MoveID)
		})
	}
}
