package session

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/worktree"
)

func TestForkMovedSession(t *testing.T) {
	t.Parallel()
	t.Run("Should fork the bundle and display the archived conversation", func(t *testing.T) {
		t.Parallel()
		f := newMovedForkFixture(t, false, nil)
		f.complete(t)
		preview, err := f.h.manager.DerivePreview(t.Context(), f.h.workspaceID, f.source.ID, "")
		requireMoveOK(t, err)
		requireMoveEqual(t, worktree.ForkCodeBundle, preview.CodeSource)
		requireMoveEqual(t, false, preview.NativeForkPossible)
		requireMoveEqual(t, "", preview.MoveNote)
		result, checkout := f.fork(t, "bundle", worktree.ForkCodeBundle)
		requireMoveEqual(t, preview.Branch, checkout.Branch)
		requireMoveEqual(t, store.LineageKindFork, result.Child.Lineage.Kind)
		requireMoveEqual(t, true, result.Child.Derivation.ForkedFromMoved)
		requireMoveEqual(t, "", result.Child.ACPSessionID)
		requireMoveEqual(t, DeriveSeed(store.SessionDerivationSeedReplay), result.Seed)
		assertMoveRecoveryFile(t, filepath.Join(checkout.Path, "a.txt"), "v1\n")
		assertMoveRecoveryFile(t, filepath.Join(checkout.Path, "untracked.txt"), "untracked\n")
		requireMoveEqual(t, "staged", runMoveRecoveryGit(t, f.runner, checkout.Path, "show", ":a.txt"))
		page, _, err := f.h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{})
		requireMoveOK(t, err)
		requireMovedForkHistory(t, page, "Local work")
		retry, sameCheckout := f.fork(t, "bundle", worktree.ForkCodeBundle)
		requireMoveEqual(t, true, retry.Replayed)
		requireMoveEqual(t, checkout.ID, sameCheckout.ID)
	})

	t.Run("Should use the local branch tip after the bundle expires and the checkout is removed", func(t *testing.T) {
		t.Parallel()
		f := newMovedForkFixture(t, false, nil)
		f.complete(t)
		row := f.expire(t)
		snapshot, _, err := decodeMoveSource(&row)
		requireMoveOK(t, err)
		outcome, err := f.git.RemoveIfMatchesSnapshot(
			t.Context(),
			f.checkout,
			snapshot.Capture.SnapshotExpectation(nil),
		)
		requireMoveOK(t, err)
		requireMoveEqual(t, true, outcome.Removed)
		row.WorktreeDisposition = "removed"
		requireMoveOK(t, f.s.update(t.Context(), &row, false))
		f.write(t, f.h.workspace, "tip.txt", "new local tip")
		runMoveRecoveryGit(t, f.runner, f.h.workspace, "add", "tip.txt")
		runMoveRecoveryGit(t, f.runner, f.h.workspace, "commit", "-m", "advance the local tip")
		head := runMoveRecoveryGit(t, f.runner, f.h.workspace, "rev-parse", "HEAD")
		runMoveRecoveryGit(t, f.runner, f.h.workspace, "update-ref", "refs/heads/topic", head, snapshot.Capture.Head)
		result, checkout := f.fork(t, "tip", worktree.ForkCodeBranchTip)
		requireMoveEqual(t, true, result.UncommittedUnavailable)
		requireMoveEqual(t, head, checkout.CreatedHead)
		assertMoveRecoveryFile(t, filepath.Join(checkout.Path, "a.txt"), "base\n")
		assertMoveRecoveryFile(t, filepath.Join(checkout.Path, "tip.txt"), "new local tip\n")
		_, err = os.Stat(filepath.Join(checkout.Path, "untracked.txt"))
		requireMoveError(t, err, os.ErrNotExist)
	})

	t.Run("Should permit a fork while keeping the moved source sealed", func(t *testing.T) {
		t.Parallel()
		f := newMovedForkFixture(t, false, nil)
		f.complete(t)
		f.fork(t, "sealed", worktree.ForkCodeBundle)
		f.requireSealed(t, store.MoveMoved)
	})

	t.Run("Should prefer departure bytes and carry the prior hop before local turns", func(t *testing.T) {
		t.Parallel()
		f := newMovedForkFixture(t, true, nil)
		// A checkout that still matches the snapshot is removed at completion. A change after
		// the move keeps it as retained{changed_after_move}, which UT-083 forks from.
		f.write(t, f.checkout.Path, "a.txt", "v2")
		f.complete(t)
		moved, err := f.s.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, moveCheckoutRetained, moved.WorktreeDisposition)
		requireMoveEqual(t, "changed_after_move", moved.WorktreeReason)
		result, bundle := f.fork(t, "prior-hop", worktree.ForkCodeBundle)
		assertMoveRecoveryFile(t, filepath.Join(bundle.Path, "a.txt"), "v1\n")
		f.expire(t)
		_, changed := f.fork(t, "changed", worktree.ForkCodeRetainedChanged)
		assertMoveRecoveryFile(t, filepath.Join(changed.Path, "a.txt"), "v2\n")
		requireMoveEqual(t, "staged", runMoveRecoveryGit(t, f.runner, changed.Path, "show", ":a.txt"))
		f.write(t, f.checkout.Path, "a.txt", "v1")
		_, matching := f.fork(t, "matching", worktree.ForkCodeRetainedMatching)
		assertMoveRecoveryFile(t, filepath.Join(matching.Path, "a.txt"), "v1\n")
		page, _, err := f.h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{})
		requireMoveOK(t, err)
		requireMoveEqual(t, "prior-hop-message", page.Entries[0].Message.ID)
		requireMovedForkHistory(t, page, "Local work")
		before := int64(0)
		for i, entry := range slices.Backward(page.Entries) {
			single, _, err := f.h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{
				Limit: 1, BeforeSequence: before,
			})
			requireMoveOK(t, err)
			requireMoveEqual(t, []transcript.Entry{entry}, single.Entries)
			requireMoveEqual(t, i > 0, single.HasOlder)
			before = single.NextBeforeSequence
		}
	})

	t.Run("Should fork after the signed commit and still activate the target later", func(t *testing.T) {
		t.Parallel()
		target := newMoveTargetFixture(t)
		targetWS, targetRunner, worktrees := moveRecoveryWorktrees(t, &target)
		target.s.worktrees = worktrees()
		runMoveRecoveryGit(t, targetRunner, targetWS.Root, "init", "-b", "main")
		runMoveRecoveryGit(t, targetRunner, targetWS.Root, "-c", "user.name=Move Tests",
			"-c", "user.email=move@example.test", "commit", "--no-gpg-sign", "--allow-empty", "-m", "target base")
		f := newMovedForkFixture(t, false, &target)
		before := f.requireSealed(t, store.MoveCommitted)
		preview, err := f.h.manager.DerivePreview(t.Context(), f.h.workspaceID, f.source.ID, "")
		requireMoveOK(t, err)
		requireMoveEqual(t, "The move to devbox has not finished.", preview.MoveNote)
		result, _ := f.fork(t, "committed", worktree.ForkCodeBundle)
		page, _, err := f.h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{})
		requireMoveOK(t, err)
		requireMovedForkHistory(t, page, "Local work")
		requireMoveEqual(t, before, f.requireSealed(t, store.MoveCommitted))
		activation, err := target.s.Activate(t.Context(), before.MoveID, before.DecisionToken, "controller")
		requireMoveOK(t, err)
		requireMoveEqual(t, before.TargetSessionID, activation.SessionID)
		targetRow, err := target.s.Journal(t.Context(), before.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveActive, targetRow.Phase)
		requireMoveOK(t, f.s.Complete(t.Context(), activation, "controller"))
	})
}

type movedForkFixture struct {
	moveTargetFixture
	source   *Session
	git      *worktree.Service
	runner   *worktree.RealGitRunner
	checkout worktree.Worktree
	receipt  MovePreparedReceipt
}

func newMovedForkFixture(t *testing.T, priorHop bool, target *moveTargetFixture) movedForkFixture {
	t.Helper()
	f := movedForkFixture{moveTargetFixture: newMoveTargetFixture(t)}
	ctx := t.Context()
	ws, runner, newWorktrees := moveRecoveryWorktrees(t, &f.moveTargetFixture)
	f.runner, f.git = runner, newWorktrees()
	f.s.worktrees = f.git
	runMoveRecoveryGit(t, runner, ws.Root, "init", "-b", "main")
	runMoveRecoveryGit(t, runner, ws.Root, "config", "user.name", "Move Tests")
	runMoveRecoveryGit(t, runner, ws.Root, "config", "user.email", "move@example.test")
	runMoveRecoveryGit(t, runner, ws.Root, "config", "commit.gpgsign", "false")
	runMoveRecoveryGit(t, runner, ws.Root, "remote", "add", "origin", "https://example.invalid/acme/project.git")
	f.write(t, ws.Root, "a.txt", "base")
	runMoveRecoveryGit(t, runner, ws.Root, "add", "a.txt")
	runMoveRecoveryGit(t, runner, ws.Root, "commit", "-m", "base")
	checkout, err := f.git.Create(ctx, ws.ID, worktree.CreateOptions{
		Name: "topic", Branch: "topic", BaseRef: "HEAD", ProfileID: store.DefaultProfileID,
	})
	requireMoveOK(t, err)
	f.checkout = *checkout
	f.write(t, checkout.Path, "a.txt", "staged")
	runMoveRecoveryGit(t, runner, checkout.Path, "add", "a.txt")
	f.write(t, checkout.Path, "a.txt", "v1")
	f.write(t, checkout.Path, "untracked.txt", "untracked")

	opts := CreateOpts{Workspace: ws.ID, AgentName: "coder", Worktree: checkout.ID}
	if priorHop {
		opts.Lineage = &store.SessionLineage{Kind: store.LineageKindMove}
	}
	created, err := f.h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: opts}))
	requireMoveOK(t, err)
	f.source, _ = f.h.manager.Get(created.ID)
	if f.source == nil {
		t.Fatal("source session is unavailable")
	}
	if priorHop {
		copied := movedTranscript{
			Items:      []transcript.Entry{moveTestText("prior-hop-message", "user", "Earlier hop")},
			Generation: 1,
			ChainRoot: MoveIdentity{
				MoveComputer: MoveComputer{ComputerID: "previous", Name: "previous computer"},
				SessionID:    "previous-session",
			},
		}
		data, err := fitMovedTranscript(&copied, config.DefaultSessionMoveConfig().MaxTranscriptBytes)
		requireMoveOK(t, err)
		requireMoveOK(t, os.WriteFile(filepath.Join(f.source.SessionDir(), movedTranscriptFile), data, 0o600))
	}
	(&deriveHarness{harness: f.h, db: f.db}).promptSource(t, created.ID, "Local work")
	f.commitSource(t, target)
	return f
}

func (f *movedForkFixture) write(t *testing.T, dir, name, content string) {
	t.Helper()
	requireMoveOK(t, os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o600))
}

func (f *movedForkFixture) commitSource(t *testing.T, target *moveTargetFixture) {
	t.Helper()
	ctx := t.Context()
	kid := f.manifest.SourceSigningKID
	f.s.env.SourceKeyID = func(context.Context, MoveIdentity, string) (string, error) { return kid, nil }
	f.s.env.SourceWorkspace = func(context.Context, *Info) (string, error) { return f.h.workspace, nil }
	f.s.env.HasActiveExecution = func(context.Context, string) (bool, error) { return false, nil }
	f.s.env.HasActiveGoal = func(context.Context, *Info) (bool, error) { return false, nil }
	f.s.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) { return nil, nil }
	f.s.env.ListMonitors = func(context.Context, string) ([]MoveMonitor, error) { return nil, nil }
	f.s.env.CancelMonitors = func(string) {}
	inspection, err := f.s.Inspect(ctx, f.source.ID, "")
	requireMoveOK(t, err)
	policy, err := MovePolicyDigest(inspection.Session)
	requireMoveOK(t, err)
	targetSpec := f.manifest.Target
	if target != nil {
		targetSpec = target.manifest.Target
	}
	admitted, err := f.s.Admit(ctx, MoveAdmitInput{
		MoveID: moveTestID, AccountID: "account", Grant: MoveGrant{Local: true},
		Source: MoveIdentity{MoveComputer: MoveComputer{ComputerID: "source", Name: "MacBook"}, SessionID: f.source.ID},
		Admission: MoveAdmission{
			Protocol: remoteproto.SessionMoveProtocol, Target: targetSpec, TargetBranch: "topic",
			PolicyDigest: policy, Runtime: inspection.Session.Runtime, SetupAllowanceMS: f.manifest.SetupAllowanceMS,
			ContinuationPrompt: "Continue.",
		},
	})
	requireMoveOK(t, err)
	// Admit registers the freeze task before returning. Join the real Git capture
	// within the move's deadline, then check the journal before consuming its bundle.
	requireMoveEqual(t, store.MoveFreezing, admitted.Phase)
	freezeCtx, cancel := context.WithDeadline(ctx, admitted.DeadlineAt)
	defer cancel()
	requireMoveOK(t, f.h.manager.WaitForPromptDrains(freezeCtx))
	row, err := f.s.Journal(ctx, admitted.MoveID)
	requireMoveOK(t, err)
	if row.Phase != store.MoveExporting || row.RuntimeResume == "pending" {
		t.Fatalf("move export did not complete: phase=%q pending=%q resume=%q code=%q message=%q",
			row.Phase, row.PendingReason, row.RuntimeResume, row.ErrorCode, row.ErrorMessage)
	}
	manifest, paths, err := f.s.Payload(ctx, row.MoveID, row.Attempt)
	requireMoveOK(t, err)
	f.receipt = MovePreparedReceipt{
		MoveID: row.MoveID, ComputerID: row.TargetComputerID, SessionID: "target-session", Attempt: row.Attempt,
		ManifestDigest: row.PayloadDigest, SourceSigningKID: kid, ProfileID: targetSpec.ProfileID, PolicyDigest: policy,
	}
	if target != nil {
		f.receipt, err = target.s.Prepare(
			ctx,
			&manifest,
			"controller",
			func(_ context.Context, part MovePart) (io.ReadCloser, error) {
				for i, candidate := range manifest.Parts {
					if candidate.Name == part.Name {
						return os.Open(paths[i])
					}
				}
				return nil, os.ErrNotExist
			},
		)
		requireMoveOK(t, err)
	}
	_, err = f.s.Decide(ctx, row.MoveID, MoveDecisionInput{Decision: "commit", PreparedReceipt: f.receipt})
	requireMoveOK(t, err)
}

func (f *movedForkFixture) complete(t *testing.T) {
	t.Helper()
	digest, err := MoveContentDigest(f.receipt)
	requireMoveOK(t, err)
	requireMoveOK(t, f.s.Complete(t.Context(), MoveActivationReceipt{
		MoveID: f.receipt.MoveID, ComputerID: f.receipt.ComputerID, SessionID: f.receipt.SessionID,
		Attempt: f.receipt.Attempt, PreparedReceiptDigest: digest,
	}, "controller"))
}

func (f *movedForkFixture) expire(t *testing.T) store.SessionMove {
	t.Helper()
	row, err := f.s.Journal(t.Context(), moveTestID)
	requireMoveOK(t, err)
	row.RetainedUntil = f.h.manager.now()
	requireMoveOK(t, f.s.update(t.Context(), &row, false))
	return row
}

func (f *movedForkFixture) fork(t *testing.T, key, code string) (DeriveResult, *worktree.Worktree) {
	t.Helper()
	result, err := f.h.manager.ForkSession(t.Context(), ForkSessionOpts{
		SourceSessionID: f.source.ID, WorkspaceID: f.h.workspaceID, IdempotencyKey: key,
	})
	requireMoveOK(t, err)
	requireMoveEqual(t, code, result.CodeSource)
	requireMoveEqual(t, true, result.ForkedFromMoved)
	requireMoveEqual(t, code == worktree.ForkCodeBranchTip, result.UncommittedUnavailable)
	checkout, err := f.db.Worktrees.Get(t.Context(), f.h.workspaceID, result.Child.WorktreeID)
	requireMoveOK(t, err)
	requireMoveEqual(t, result.Branch, checkout.Branch)
	if !regexp.MustCompile(`^topic-fork-[0-9a-f]{4}$`).MatchString(checkout.Branch) {
		t.Fatalf("fork branch = %q, want topic-fork-<4 hex>", checkout.Branch)
	}
	return result, checkout
}

func (f *movedForkFixture) requireSealed(t *testing.T, phase string) store.SessionMove {
	t.Helper()
	ctx, m := t.Context(), f.h.manager
	info, err := m.Status(ctx, f.source.ID)
	requireMoveOK(t, err)
	if info.ArchivedAt == nil {
		t.Fatal("source is no longer archived")
	}
	_, err = m.ContinueSession(ctx, ContinueSessionOpts{
		SourceSessionID: f.source.ID, WorkspaceID: f.h.workspaceID, AgentName: "coder", IdempotencyKey: "continue",
	})
	requireMoveEqual(t, "session_moved", MoveErrorCode(err))
	_, err = m.Prompt(ctx, f.source.ID, "Do not run here.")
	requireMoveEqual(t, "session_moved", MoveErrorCode(err))
	_, err = m.Unarchive(ctx, f.h.workspaceID, f.source.ID)
	requireMoveEqual(t, "session_moved", MoveErrorCode(err))
	row, err := f.s.Journal(ctx, moveTestID)
	requireMoveOK(t, err)
	requireMoveEqual(t, phase, row.Phase)
	return row
}

func requireMovedForkHistory(t *testing.T, page transcript.Page, content string) {
	t.Helper()
	for _, entry := range page.Entries {
		for _, part := range entry.Message.Parts {
			if part.Text == content {
				return
			}
		}
	}
	t.Fatalf("inherited transcript does not contain %q: %+v", content, page.Entries)
}
