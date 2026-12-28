package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/worktree"
)

// Reproduce the lineage of a pre-v2 child without relaxing current creation rules.
func (h *deriveHarness) legacySideChild(t *testing.T, parent *Session) *Session {
	t.Helper()
	legacy := createSession(t, h.harness)
	line := parent.Info().Lineage
	legacy.mu.Lock()
	legacy.Lineage = &store.SessionLineage{Kind: store.LineageKindProvenance, ParentSessionID: parent.ID,
		RootSessionID: line.RootSessionID, SpawnDepth: line.SpawnDepth + 1}
	legacy.mu.Unlock()
	if err := h.manager.persistSessionMetadataOnly(legacy); err != nil {
		t.Fatal(err)
	}
	row := sessionCatalogInfoFromRuntime(legacy.Info())
	if err := h.db.RegisterSession(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.Stop(t.Context(), legacy.ID); err != nil {
		t.Fatal(err)
	}
	return legacy
}

func (h *deriveHarness) sidePreview(t *testing.T, main, side *Session, archived bool) *Info {
	t.Helper()
	rows, err := h.manager.ListSides(t.Context(), h.workspaceID, main.ID, archived)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == side.ID {
			return row
		}
	}
	t.Fatalf("missing side %s in %+v", side.ID, rows)
	return nil
}

func (h *deriveHarness) deleteSide(t *testing.T, main, side *Session, revision string) (DeleteSideFamilyResult, error) {
	t.Helper()
	return h.manager.DeleteSideFamily(t.Context(), h.workspaceID, store.DefaultProfileID, main.ID, side.ID, revision)
}

func (h *deriveHarness) archivedSideDelegate(t *testing.T, parent *Session) *Session {
	t.Helper()
	ctx := t.Context()
	child := h.sideDelegate(t, parent)
	info := child.Info()
	row := store.SessionSubagent{
		ID: "sub-" + child.ID, WorkspaceID: h.workspaceID, ParentSessionID: parent.ID, ParentTurnID: "turn",
		Origin: store.SubagentOriginDelegated, IdempotencyKey: child.ID, RequestFingerprint: child.ID,
		Title: info.Name, Depth: info.Lineage.SpawnDepth, WakePolicy: store.SubagentWakePolicySettledOnly,
	}
	if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.LinkChild(ctx, row.ID, child.ID, info.CreatedAt); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.Stop(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
		ID: row.ID, Status: store.SubagentStatusCompleted, ChildActivity: store.SubagentChildActivityStopped,
	}); err != nil {
		t.Fatal(err)
	}
	archived, err := h.manager.Archive(ctx, h.workspaceID, child.ID)
	if err != nil || archived.ArchivedAt == nil {
		t.Fatalf("archive delegated child = %+v, %v", archived, err)
	}
	return child
}

type cancelSideCommitCatalog struct {
	*globaldb.GlobalDB
	cancel context.CancelFunc
}

func (c *cancelSideCommitCatalog) DeleteOwnedSideChainTx(ctx context.Context, _ store.OwnedSideChain, _ bool) error {
	c.cancel()
	return ctx.Err()
}

type obstructedSideRollbackCatalog struct {
	*globaldb.GlobalDB
	original string
}

func (c *obstructedSideRollbackCatalog) DeleteOwnedSideChainTx(context.Context, store.OwnedSideChain, bool) error {
	// Occupy the original path after staging so rollback cannot restore the directory.
	if err := os.WriteFile(c.original, []byte("occupied"), 0o600); err != nil {
		return err
	}
	return errors.New("catalog refused deletion")
}

type replacedSidePreviewCatalog struct {
	*globaldb.GlobalDB
	once sync.Once
}

func (c *replacedSidePreviewCatalog) OwnedSideChain(
	ctx context.Context,
	workspace, id string,
) (store.OwnedSideChain, error) {
	replaced := false
	c.once.Do(func() { replaced = true })
	if replaced {
		return store.OwnedSideChain{}, &store.SessionReplacedError{}
	}
	return c.GlobalDB.OwnedSideChain(ctx, workspace, id)
}

// UT-015 and IT-002 use the same catalog for the preview and transaction.
func TestDeleteSideFamily(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve unrelated sessions and reject a stale preview before stopping", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		first := h.openSide(t, main, "first")
		second := h.openSide(t, main, "second")
		third := h.openSide(t, main, "third")
		legacy := h.legacySideChild(t, first)
		old := h.archivedSideDelegate(t, first)
		tip := h.switchSide(t, first, "b")
		if err := h.manager.Stop(ctx, second.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(ctx, h.workspaceID, second.ID); err != nil {
			t.Fatal(err)
		}
		if h.sidePreview(t, main, second, true).ArchivedAt == nil {
			t.Fatal("expected archived side")
		}
		if rows, err := h.manager.ListSides(ctx, h.workspaceID, main.ID, false); err != nil || len(rows) != 2 {
			t.Fatalf("open sides = %+v, %v", rows, err)
		}
		if _, err := h.manager.Unarchive(ctx, h.workspaceID, second.ID); err != nil {
			t.Fatal(err)
		}
		live := h.sideDelegate(t, tip)
		for _, missing := range []string{"", "  "} {
			if _, err := h.deleteSide(t, main, tip, missing); !errors.Is(err, ErrValidation) {
				t.Fatalf("missing revision %q = %v", missing, err)
			}
		}
		if tip.Info().State != StateActive || live.Info().State != StateActive {
			t.Fatal("a missing revision stopped a family member")
		}
		before := h.sidePreview(t, main, tip, false)
		if before.OwnedSubagentCount != 2 || before.DeleteFamilyRevision == "" {
			t.Fatalf("preview = %+v", before)
		}
		if _, err := h.manager.DeleteSideFamily(WithActingSession(ctx, live.ID), h.workspaceID,
			store.DefaultProfileID, main.ID, tip.ID, before.DeleteFamilyRevision); !errors.Is(err, ErrValidation) {
			t.Fatalf("self deletion = %v", err)
		}
		nested := h.sideDelegate(t, live)
		if _, err := h.deleteSide(t, main, tip, before.DeleteFamilyRevision); !errors.Is(err, ErrSideFamilyChanged) {
			t.Fatalf("stale = %v", err)
		}
		for _, s := range []*Session{tip, live, nested} {
			if _, ok := h.manager.Get(s.ID); !ok {
				t.Fatalf("stale preview stopped %s", s.ID)
			}
		}
		after := h.sidePreview(t, main, tip, false)
		if after.OwnedSubagentCount != 3 || after.DeleteFamilyRevision == before.DeleteFamilyRevision {
			t.Fatalf("changed preview = %+v", after)
		}
		got, err := h.deleteSide(t, main, tip, after.DeleteFamilyRevision)
		if err != nil || got.DeletedSessionID != tip.ID ||
			!slices.Equal(got.DeletedPredecessorIDs, []string{first.ID}) ||
			len(got.DeletedSubagentIDs) != 3 {
			t.Fatalf("delete = %+v, %v", got, err)
		}
		for _, id := range []string{old.ID, live.ID, nested.ID} {
			if !slices.Contains(got.DeletedSubagentIDs, id) {
				t.Fatalf("missing %s", id)
			}
			if _, err := h.manager.Status(ctx, id); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("deleted %s = %v", id, err)
			}
		}
		for _, id := range []string{legacy.ID, second.ID, third.ID, main.ID} {
			if _, err := h.manager.Status(ctx, id); err != nil {
				t.Fatalf("survivor %s = %v", id, err)
			}
		}
		stale := h.sidePreview(t, main, third, false)
		h.promote(t, third)
		if _, err := h.deleteSide(t, main, third, stale.DeleteFamilyRevision); !errors.Is(err, ErrNotSide) {
			t.Fatalf("promoted = %v", err)
		}
		if _, ok := h.manager.Get(third.ID); !ok {
			t.Fatal("stale delete stopped a root")
		}
	})

	t.Run("Should retry a replaced tip and bind the revision to the displayed state", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "initial")
		h.openSide(t, main, "other")
		h.manager.sessionCatalog = &replacedSidePreviewCatalog{GlobalDB: h.db}
		rows, err := h.manager.ListSides(t.Context(), h.workspaceID, main.ID, false)
		if err != nil || len(rows) != 2 {
			t.Fatalf("retry = %+v, %v", rows, err)
		}
		preview := h.sidePreview(t, main, side, false)
		chain, err := h.db.OwnedSideChain(t.Context(), h.workspaceID, side.ID)
		if err != nil {
			t.Fatal(err)
		}
		preview.Prompting = !preview.Prompting
		revision := h.manager.sideFamilyRevision(chain, preview)
		if _, err := h.deleteSide(t, main, side, revision); !errors.Is(err, ErrSideFamilyChanged) {
			t.Fatalf("stale prompting state = %v", err)
		}
	})

	for _, root := range []string{"side", "main"} {
		t.Run("Should report committed side members when deleting the "+root+" tree", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			main := h.newDeriveSource(t)
			side := h.openSide(t, main, "family")
			child := h.sideDelegate(t, side)
			target, want := side.ID, []string{side.ID, child.ID}
			if root == "main" {
				target, want = main.ID, append(want, main.ID)
			}
			got, err := h.manager.DeleteWithChildren(t.Context(), h.workspaceID, target)
			slices.Sort(got)
			slices.Sort(want)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("deleted %v, %v, want %v", got, err, want)
			}
		})
	}

	t.Run("Should report failed window cleanup for a catalog-only side", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "missing")
		if err := h.manager.Stop(t.Context(), side.ID); err != nil {
			t.Fatal(err)
		}
		revision := h.sidePreview(t, main, side, false).DeleteFamilyRevision
		dir := filepath.Dir(side.MetaPath())
		if err := os.Rename(dir, dir+"-missing"); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("window unavailable")
		h.manager.sessionWindowReconciler = sessionWindowReconcilerFunc(
			func(context.Context, []string) error { return failure },
		)
		h.manager.installDeletedSessionWorker(t.Context())
		h.manager.StartDeletedSessionCleanup()
		_, err := h.deleteSide(t, main, side, revision)
		partial, ok := errors.AsType[*SideDeletePartialError](err)
		if !ok || !errors.Is(err, failure) || partial.Phase != "post_commit_cleanup" ||
			partial.FailedID != side.ID || !slices.Equal(partial.DeletedIDs, []string{side.ID}) {
			t.Fatalf("catalog-only cleanup = %+v, %v", partial, err)
		}
	})

	t.Run("Should mark a canceled side tree deletion only after stop acceptance", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "tree-cancel")
		early, cancelEarly := context.WithCancel(t.Context())
		cancelEarly()
		if _, err := h.manager.DeleteWithChildren(
			early,
			h.workspaceID,
			side.ID,
		); !errors.Is(err, context.Canceled) ||
			errors.Is(err, ErrDeleteStopAccepted) {
			t.Fatalf("before admission = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		h.manager.sessionCatalog = &cancelSideCommitCatalog{GlobalDB: h.db, cancel: cancel}
		deleted, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, side.ID)
		if len(deleted) != 0 || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrDeleteStopAccepted) {
			t.Fatalf("after admission = %v, %v", deleted, err)
		}
		if info, err := h.manager.Status(t.Context(), side.ID); err != nil || info.State != StateStopped {
			t.Fatalf("retained side = %+v, %v", info, err)
		}
	})
	t.Run("Should retain a delegate stop receipt when the stopped owner's deletion is canceled", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "delegate-cancel")
		child := h.sideDelegate(t, side)
		if err := h.manager.Stop(t.Context(), side.ID); err != nil {
			t.Fatal(err)
		}
		if child.Info().State != StateActive {
			t.Fatal("expected an active delegate before deletion")
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		h.manager.sessionCatalog = &cancelSideCommitCatalog{GlobalDB: h.db, cancel: cancel}
		deleted, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, side.ID)
		if len(deleted) != 0 || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrDeleteStopAccepted) {
			t.Fatalf("canceled family commit = %v, %v", deleted, err)
		}
		if child.Info().State != StateStopped {
			t.Fatalf("delegate state = %s, want stopped", child.Info().State)
		}
	})
	t.Run("Should reject a delegate turn that starts between review and stop admission", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "reviewed")
		child := h.sideDelegate(t, side)
		preview := h.sidePreview(t, main, side, false)
		ctx, unlock, chain, err := h.manager.lockSideTarget(
			t.Context(),
			h.workspaceID,
			store.DefaultProfileID,
			main.ID,
			side.ID,
		)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		if h.manager.sideFamilyRevision(chain, nil) != preview.DeleteFamilyRevision {
			t.Fatal("initial revision mismatch")
		}
		if _, err := child.beginExclusivePromptSetup(); err != nil {
			t.Fatal(err)
		}
		defer child.finishPromptSetup()
		err = h.manager.deleteSession(
			ctx,
			side.ID,
			sessionDeleteOptions{sideFamily: &chain, expectedFamilyRevision: preview.DeleteFamilyRevision},
		)
		if !errors.Is(err, ErrSideFamilyChanged) || side.Info().State != StateActive || !child.Info().Prompting {
			t.Fatalf("delete with a new delegate turn = %v", err)
		}
		if _, err := side.beginExclusivePromptSetup(); err != nil {
			t.Fatalf("reservation after refusal = %v", err)
		}
		side.finishPromptSetup()
	})
	t.Run("Should distinguish failed restoration from a completed rollback", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "restore")
		h.manager.sessionCatalog = &obstructedSideRollbackCatalog{
			GlobalDB: h.db,
			original: filepath.Dir(side.MetaPath()),
		}
		_, err := h.deleteSide(t, main, side, h.sidePreview(t, main, side, false).DeleteFamilyRevision)
		partial, ok := errors.AsType[*SideDeletePartialError](err)
		if !ok || partial.Phase != "rollback_failed" || len(partial.DeletedIDs) != 0 || partial.FailedID != side.ID {
			t.Fatalf("failed rollback = %+v, %v", partial, err)
		}
		if chain, err := h.db.OwnedSideChain(
			t.Context(),
			h.workspaceID,
			side.ID,
		); err != nil ||
			chain.ParentID != main.ID {
			t.Fatalf("retained catalog = %+v, %v", chain, err)
		}
	})
	t.Run("Should distinguish rollback from cleanup after commit", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		main := h.newDeriveSource(t)
		first := h.openSide(t, main, "rollback")
		tip := h.switchSide(t, first, "b")
		h.manager.sessionCatalog = &sideArchiveGuardCatalog{GlobalDB: h.db}
		_, err := h.deleteSide(t, main, tip, h.sidePreview(t, main, tip, false).DeleteFamilyRevision)
		h.manager.sessionCatalog = h.db
		partial, ok := errors.AsType[*SideDeletePartialError](err)
		if !ok || partial.Phase != "rolled_back" || len(partial.DeletedIDs) != 0 {
			t.Fatalf("rollback = %+v, %v", partial, err)
		}
		if id, err := h.db.SessionReplacement(t.Context(), first.ID); err != nil || id != tip.ID {
			t.Fatalf("replacement = %q, %v", id, err)
		}
		h.manager.checkpoints = &checkpointServices{recovery: unreadableCheckoutJournal{root: t.TempDir()}}
		_, err = h.deleteSide(t, main, tip, h.sidePreview(t, main, tip, false).DeleteFamilyRevision)
		h.manager.checkpoints = nil
		partial, ok = errors.AsType[*SideDeletePartialError](err)
		if !ok || partial.Phase != "post_commit_cleanup" ||
			!slices.Equal(partial.DeletedIDs, []string{tip.ID, first.ID}) {
			t.Fatalf("cleanup = %+v, %v", partial, err)
		}
	})
}

// IT-005 covers the two ownership partitions and retained provenance after restart.
func TestPromotedSideDeletion(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"parent first", "promoted first", "direct"} {
		t.Run("Should preserve provenance when deleting "+order, func(t *testing.T) {
			ctx := t.Context()
			h := newDeriveHarness(t)
			main := h.newDeriveSource(t)
			control := h.openSide(t, main, "control")
			hidden := h.legacySideChild(t, control)
			first := h.openSide(t, main, "initial")
			tip := first
			if order != "direct" {
				hidden = h.legacySideChild(t, first)
				tip = h.switchSide(t, h.switchSide(t, first, "b"), "coder")
			}
			h.promote(t, tip)
			if order == "promoted first" {
				opts := h.continueOpts(tip, "above-promoted")
				opts.ReplaceSource = true
				next, err := h.manager.ContinueSession(ctx, opts)
				if err != nil {
					t.Fatal(err)
				}
				if err := h.manager.Delete(ctx, next.ChildSessionID); err != nil {
					t.Fatal(err)
				}
				if successor, err := h.db.SessionReplacement(ctx, tip.ID); err != nil || successor != "" {
					t.Fatalf("undo = %q, %v", successor, err)
				}
				if previous, err := h.db.CurrentSessionReplacement(ctx, first.ID); err != nil || previous != tip.ID {
					t.Fatalf("side chain = %q, %v", previous, err)
				}
				tip, err = h.manager.Resume(ctx, tip.ID)
				if err != nil {
					t.Fatal(err)
				}
				h.promptSource(t, tip.ID, "Continue as a root")
				if messages := h.promptMessages(); strings.Contains(
					messages[len(messages)-1],
					"<compozy_side_promoted>",
				) {
					t.Fatal("stale generation replayed notice")
				}
			}
			child := h.newDeriveSource(t)
			if _, err := h.manager.AdoptSession(ctx, h.workspaceID, child.ID, tip.ID); err != nil {
				t.Fatal(err)
			}
			other := h.openSide(t, tip, "independent")
			ids := []string{tip.ID, main.ID}
			if order == "parent first" {
				slices.Reverse(ids)
			}
			for _, id := range ids {
				if err := h.manager.Delete(ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			h.restartManager(t)
			page, err := h.manager.ListPage(
				ctx,
				ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID},
			)
			if err != nil {
				t.Fatal(err)
			}
			visible := false
			for _, row := range page.Sessions {
				if row.ID == hidden.ID || row.ID == first.ID || row.ID == other.ID {
					t.Fatalf("exposed %s", row.ID)
				}
				visible = visible || row.ID == child.ID
			}
			if !visible {
				t.Fatal("ordinary child disappeared")
			}
			if _, err := h.manager.Status(ctx, hidden.ID); err != nil {
				t.Fatalf("lost hidden provenance = %v", err)
			}
		})
	}
}

// The fake driver has no provider CLI. Keep the real manager for every runtime operation.
type sideDelegationRuntime struct{ managerSubagentRuntime }

func (r sideDelegationRuntime) Resolve(_ context.Context, parent *Info, target SubagentTarget) (SubagentTarget, error) {
	return resolveSubagentTarget(subagentInherited(parent), target, SubagentTarget{Model: "default"}, false), nil
}

// IT-004 uses real roster persistence, worktree records and prompt admission.
func TestSideDelegationLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should keep both delegates alive after the side turn and wake only the side", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		root := t.TempDir()
		resolver := &fakeSessionWorktreeResolver{id: "wt-side", root: root}
		h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option { return WithSessionInputQueueStore(db) },
			func(*globaldb.GlobalDB) Option { return WithWorktreeResolver(resolver) })
		main := h.newDeriveSource(t)
		side := h.openSide(t, main, "delegate")
		wt := &subagentWorktreeStub{worktree: SubagentWorktree{
			ID: "wt-side", Name: "isolated", Branch: "side", Path: root, BaseRef: "main", BaseSHA: "abcdef",
		}}
		if err := h.db.WorktreeStore().Insert(ctx, worktree.Worktree{
			ID:          "wt-side",
			WorkspaceID: h.workspaceID,
			ProfileID:   side.ProfileID,
			Name:        "isolated",
			Branch:      "side",
			Path:        root,
			State:       worktree.StateReady,
			Origin:      worktree.OriginManual,
			SetupState:  worktree.SetupNone,
			CreatedAt:   h.manager.now(),
			UpdatedAt:   h.manager.now(),
		}); err != nil {
			t.Fatal(err)
		}
		svc, err := NewSubagentService(h.db, h.manager, WithSubagentWorktrees(wt), func(s *subagentService) {
			s.runtime = sideDelegationRuntime{managerSubagentRuntime{m: h.manager}}
		})
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetSubagentService(svc)
		stream := make(chan acp.AgentEvent, 1)
		release := sync.OnceFunc(func() { close(stream) })
		defer release()
		type turn struct {
			id, turnID string
			proc       *AgentProcess
			events     chan acp.AgentEvent
		}
		children := make(chan turn, 2)
		wakes := make(chan *AgentProcess, 8)
		mainProc, sideProc := main.processHandle(), side.processHandle()
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			id := proc.handle.SessionID
			if req.Message == "delegate" {
				return stream, nil
			}
			events := make(chan acp.AgentEvent, 2)
			if proc.handle == mainProc || proc.handle == sideProc {
				wakes <- proc.handle
				events <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: id, TurnID: req.TurnID, Timestamp: h.manager.now(),
					PromptStopReason: acp.PromptStopReasonEndTurn, StopReason: string(acp.PromptStopReasonEndTurn)}
				close(events)
				return events, nil
			}
			children <- turn{proc: proc.handle, turnID: req.TurnID, events: events}
			return events, nil
		}
		out, err := h.manager.Prompt(ctx, side.ID, "delegate")
		if err != nil {
			t.Fatal(err)
		}
		var delegated []turn
		for _, isolation := range []string{subagentIsolationShared, SubagentIsolationWorktree} {
			req := subagentTestRequest()
			req.Caller = SubagentCaller{
				WorkspaceID: h.workspaceID,
				SessionID:   side.ID,
				TurnID:      side.CurrentTurnID(),
				ToolCallID:  isolation,
				AgentName:   "coder",
			}
			req.Target.Agent, req.Isolation = "coder", isolation
			row, err := svc.Delegate(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case child := <-children:
				if row.ChildSessionID == nil {
					t.Fatalf("missing child = %+v", row)
				}
				child.id = *row.ChildSessionID
				if active, ok := h.manager.Get(child.id); !ok || active.processHandle() != child.proc {
					t.Fatalf("child = %+v", row)
				}
				delegated = append(delegated, child)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		stream <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: sideProc.SessionID, TurnID: side.CurrentTurnID(), Timestamp: h.manager.now(),
			PromptStopReason: acp.PromptStopReasonEndTurn, StopReason: string(acp.PromptStopReasonEndTurn)}
		release()
		collectEvents(t, out)
		if got := h.sidePreview(
			t,
			main,
			side,
			false,
		); got.SideSubagentSummary.Live != 2 ||
			got.OwnedSubagentCount != 2 {
			t.Fatalf("live = %+v", got)
		}
		for _, child := range delegated {
			if _, ok := h.manager.Get(child.id); !ok {
				t.Fatalf("lost %s", child.id)
			}
			child.events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, SessionID: child.proc.SessionID, TurnID: child.turnID, Timestamp: h.manager.now(), Text: "reviewed"}
			child.events <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: child.proc.SessionID, TurnID: child.turnID, Timestamp: h.manager.now(), PromptStopReason: acp.PromptStopReasonEndTurn, StopReason: string(acp.PromptStopReasonEndTurn)}
			close(child.events)
		}
		waitForCondition(t, "both side wake deliveries", func() bool {
			for _, child := range delegated {
				row, err := h.db.GetSubagentByChild(ctx, child.id)
				if err != nil ||
					(row.Delivery != store.SubagentDeliveryDelivered && row.Delivery != store.SubagentDeliveryAcknowledged) {
					return false
				}
			}
			return len(wakes) > 0
		})
		for range len(wakes) {
			if target := <-wakes; target != sideProc {
				t.Fatalf("wake target = %s", target.SessionID)
			}
		}
		if err := h.manager.Stop(ctx, side.ID); err != nil {
			t.Fatal(err)
		}
		// The cascade never holds the side stop, so its delegates settle after Stop returns.
		waitForCondition(t, "both delegates to stop with their side", func() bool {
			return !slices.ContainsFunc(delegated, func(child turn) bool {
				_, active := h.manager.Get(child.id)
				return active
			})
		})
		if _, err := h.deleteSide(t, main, side, h.sidePreview(t, main, side, false).DeleteFamilyRevision); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.WorktreeStore().Get(ctx, h.workspaceID, "wt-side"); err != nil {
			t.Fatal(err)
		}
		if wt.rollbacks != 0 {
			t.Fatal("side deletion removed the isolated worktree")
		}
	})
}
