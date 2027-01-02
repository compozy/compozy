package instancemove

import (
	"bytes"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

func moveInput() *Transfer {
	return &Transfer{InstanceID: "agent", AgentName: "reviewer", Generation: 1,
		Source: Endpoint{ProfileID: "origin"}, Target: Endpoint{ComputerID: "target"}}
}

// Stop on a persisted boundary without letting the next step run.
func (p *movePair) stopAt(t *testing.T, phase string) *Journal {
	t.Helper()
	ctx := t.Context()
	h := p.source
	j, err := h.Coordinator.Preflight(ctx, moveInput())
	if err != nil {
		t.Fatal(err)
	}
	j.Phase = Freeze
	if err := h.InsertMove(ctx, j); err != nil {
		t.Fatal(err)
	}
	for range 9 {
		if j.Phase == phase {
			return j
		}
		if phase == Prepare && j.Phase == Export {
			h.failAt = opPayload
			if err := h.advance(ctx, j); Code(err) != Unavailable || j.Phase != Prepare {
				t.Fatal("expected interrupted payload", err)
			}
			h.failAt = ""
			return j
		}
		if err := h.advance(ctx, j); err != nil {
			t.Fatalf("advance at %s: %v", j.Phase, err)
		}
		if h.mode == "active" && p.target.mode == "active" {
			t.Fatal("two active copies")
		}
	}
	t.Fatalf("did not reach %s", phase)
	return nil
}

func (p *movePair) assertOwner(t *testing.T, want *moveHost) {
	t.Helper()
	for _, h := range []*moveHost{p.source, p.target} {
		if (h.mode == "active") != (h == want) {
			t.Fatalf("%s state = %s", h.id, h.mode)
		}
		if h == want && h.jobs != [2]bool{true, false} {
			t.Fatalf("incorrect job switches on %s", h.id)
		}
		if h != want && h.jobs != [2]bool{} {
			t.Fatalf("jobs active on %s", h.id)
		}
	}
}

// IT-017. Recovery must decide from the durable Cloud record, even if neither peer received the last reply.
func TestMoveRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse an older Cloud before the source freezes", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.noPreflight = true
		_, err := p.source.Start(t.Context(), moveInput())
		p.source.workers.Wait()
		if Code(err) != Unsupported || p.source.row != nil || p.target.row != nil {
			t.Fatal("the move started without Cloud support", err)
		}
		p.assertOwner(t, p.source)
	})
	t.Run("Should undo the freeze if Cloud loses the move routes before preparation", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Export)
		p.oldCloud = true
		if err := p.source.drive(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		if p.source.row.Phase != Failed || p.source.row.Code != Unsupported || p.target.row != nil {
			t.Fatal("the source sent a preparation after the downgrade")
		}
		p.assertOwner(t, p.source)
	})
	t.Run("Should wait for Cloud to return after a downgrade with a prepared target", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Reserve)
		p.oldCloud = true
		if err := p.source.drive(t.Context(), j); Code(err) != Unsupported {
			t.Fatal(err)
		}
		p.source.recoverAtBoot(t)
		p.assertOwner(t, nil)
		p.oldCloud = false
		p.source.recoverAtBoot(t)
		if p.decision.State != remoteproto.AgentMoveReleased || p.target.mode != "" {
			t.Fatal("the source did not cancel the preparation after recovery")
		}
		p.assertOwner(t, p.source)
	})
	for _, phase := range []string{Freeze, Export, Prepare, Reserve, Confirm, Archive, Activate, Complete, Completed} {
		t.Run("Should recover both computers at "+phase, func(t *testing.T) {
			t.Parallel()
			p := newMovePair(t)
			p.stopAt(t, phase)
			committed := decided(p.decision)
			p.source.offline = true
			p.target.recoverAtBoot(t)
			p.source.offline = false
			p.source.recoverAtBoot(t)
			p.target.recoverAtBoot(t)
			if committed {
				p.assertOwner(t, p.target)
				if p.target.checks != 1 || p.source.stops != 1 || p.source.row.Phase != Completed {
					t.Fatalf("checks %d, stops %d, phase %s", p.target.checks, p.source.stops, p.source.row.Phase)
				}
			} else {
				p.assertOwner(t, p.source)
				if p.target.mode != "" || p.source.row.Phase != Failed {
					t.Fatal("the partial import survived rollback")
				}
			}
		})
	}
	t.Run("Should recover a lost confirmation reply and deliver it only once", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.loseConfirmation = true
		j, err := p.source.Start(t.Context(), moveInput())
		if err != nil {
			t.Fatal(err)
		}
		p.source.workers.Wait()
		if !decided(p.decision) || p.source.row.Phase != Confirm || p.source.mode != "moving" {
			t.Fatal("the source resumed without the decision")
		}
		p.source.recoverAtBoot(t)
		p.assertOwner(t, nil)
		p.outage = false
		p.target.offline = true
		p.source.recoverAtBoot(t)
		if !p.source.row.CanRetry() || p.source.mode != "archived" {
			t.Fatal("source did not archive before retry")
		}
		if _, err := p.source.Cancel(t.Context(), j.MoveID); Code(err) != alreadyCommitted {
			t.Fatal(err)
		}
		p.target.offline = false
		retry, err := p.source.Start(t.Context(), moveInput())
		if err != nil || retry.MoveID != j.MoveID {
			t.Fatal("failed to retry the same move", err)
		}
		p.source.workers.Wait()
		for range 2 {
			r, err := p.source.send(t.Context(), p.source.row, opDecide, nil)
			if err != nil || r.Phase != Completed {
				t.Fatal("confirmation replay", err)
			}
		}
		p.assertOwner(t, p.target)
		if p.target.checks != 1 {
			t.Fatal("the overdue check ran more than once")
		}
	})
	t.Run("Should keep a manual pause and mixed switches after activation and restart", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.source.mode = "paused"
		p.stopAt(t, Completed)
		p.target.recoverAtBoot(t)
		if p.target.mode != "paused" || p.target.jobs != [2]bool{true, false} || p.target.checks != 0 {
			t.Fatal("activation changed the manual pause or job switches")
		}
	})
	t.Run("Should refuse a changed payload and expire an incomplete upload", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Prepare)
		_, err := p.target.Dispatch(t.Context(), j.MoveID, opPayload, bytes.NewBufferString("wrong"))
		if Code(err) != Invalid || p.target.mode != "" {
			t.Fatal("imported data with the wrong digest")
		}
		p.target.now = p.target.now.Add(2 * time.Minute)
		p.target.recoverAtBoot(t)
		if p.target.row.Phase != Canceled {
			t.Fatal("an incomplete upload did not expire")
		}
	})
}

// IT-017. The next attempt can use a new link only after the previous source leaves the account.
func TestMoveAfterNewLink(t *testing.T) {
	t.Parallel()
	p := newMovePair(t)
	ctx := t.Context()
	first := p.stopAt(t, Prepare)
	if _, err := p.source.Cancel(ctx, first.MoveID); err != nil {
		t.Fatal(err)
	}
	p.source.linked = false
	p.target.recoverAtBoot(t)
	p.source.recoverAtBoot(t)
	p.assertOwner(t, p.source)
	if p.decision.State != remoteproto.AgentMoveReleased || p.target.mode != "" {
		t.Fatal("the first preparation did not end")
	}

	p.source.link(t, "source-2")
	if _, err := p.source.Start(ctx, moveInput()); Code(err) != Lost {
		t.Fatal("the previous source was still linked", err)
	}
	if p.source.row.MoveID != first.MoveID || p.target.row.MoveID != first.MoveID {
		t.Fatal("a refused link started another move")
	}
	p.assertOwner(t, p.source)
	p.retiredOwner = true
	if _, err := p.source.Coordinator.Preflight(ctx, moveInput()); err != nil || p.ownerID != "source" {
		t.Fatal("preview changed the owner", err)
	}
	second := p.stopAt(t, Reserve)
	if p.target.row.Phase != Prepared || p.ownerID != "source" {
		t.Fatal("preparation changed the source before Cloud recorded a decision")
	}
	p.target.offline = true
	if _, err := p.source.Cancel(ctx, second.MoveID); err != nil {
		t.Fatal(err)
	}
	p.target.offline = false
	p.target.recoverAtBoot(t)
	p.source.recoverAtBoot(t)
	p.assertOwner(t, p.source)
	if p.source.row.Phase != Canceled || p.target.mode != "" || p.decision.Generation != 3 ||
		p.decision.State != remoteproto.AgentMoveReleased {
		t.Fatal("cancellation did not release the second preparation")
	}
	p.stopAt(t, Completed)
	p.source.recoverAtBoot(t)
	p.target.recoverAtBoot(t)
	p.assertOwner(t, p.target)
	if p.decision.Generation != 4 {
		t.Fatal("the next reservation reused a released generation")
	}
}

// IT-017. The journal and the target retain the original ID when the source key changes.
func TestMoveNewLinkDuringPreparation(t *testing.T) {
	t.Parallel()
	for _, cancel := range []bool{false, true} {
		name := "Should roll back at boot after a new link"
		if cancel {
			name = "Should cancel after a new link"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newMovePair(t)
			j := p.stopAt(t, Reserve)
			p.source.linked = false
			p.retiredOwner = true
			p.source.link(t, "source-2")
			if cancel {
				if _, err := p.source.Cancel(t.Context(), j.MoveID); err != nil {
					t.Fatal(err)
				}
			}
			p.source.recoverAtBoot(t)
			p.target.recoverAtBoot(t)
			p.assertOwner(t, p.source)
			if p.source.row.CleanupPending || p.source.row.Source.ComputerID != "source" ||
				p.target.mode != "" || p.decision.State != remoteproto.AgentMoveReleased {
				t.Fatal("the new link did not finish rollback for the original journal")
			}
		})
	}
}

func TestMoveCancellation(t *testing.T) {
	t.Parallel()
	t.Run("Should fence a lost import receipt even when the abort cannot reach the target", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.losePreparation = true
		j, err := p.source.Start(t.Context(), moveInput())
		if err != nil {
			t.Fatal(err)
		}
		p.source.workers.Wait()
		if p.target.row.Phase != Prepared || !p.source.row.CleanupPending ||
			p.decision.State != remoteproto.AgentMoveReleased || p.source.row.Phase != Failed {
			t.Fatal("the source resumed without a durable release for the unreachable import")
		}
		p.assertOwner(t, p.source)
		p.source.linked = false
		p.target.offline = false
		p.restore = remoteproto.AgentMoveDecision{Generation: 2, OwnerGeneration: 2, State: remoteproto.AgentMoveActive}
		if _, err := p.target.Restore(t.Context(), j.MoveID); Code(err) != Lost {
			t.Fatal("the canceled preparation allowed a restore", err)
		}
		p.target.recoverAtBoot(t)
		if p.target.mode != "" || p.target.row.Phase != Superseded {
			t.Fatal("the target kept a released import")
		}
		p.source.linked = true
		p.source.recoverAtBoot(t)
		if p.source.row.CleanupPending {
			t.Fatal("the source still waits for an abort after the target removed its import")
		}
		p.assertOwner(t, p.source)
	})
	t.Run("Should stop the source if restore wins after a lost import receipt", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.losePreparation = true
		p.releaseErr = refuse(Unavailable)
		j, err := p.source.Start(t.Context(), moveInput())
		if err != nil {
			t.Fatal(err)
		}
		p.source.workers.Wait()
		p.assertOwner(t, nil)
		p.source.linked = false
		p.target.offline = false
		p.restore = remoteproto.AgentMoveDecision{Generation: 2, OwnerGeneration: 2, State: remoteproto.AgentMoveActive}
		if _, err := p.target.Restore(t.Context(), j.MoveID); err != nil {
			t.Fatal(err)
		}
		p.source.recoverAtBoot(t)
		if p.source.row.Phase != Superseded || p.source.mode != "archived" {
			t.Fatal("the original source ignored the restore")
		}
		p.assertOwner(t, p.target)
	})
	t.Run("Should cancel when the target leaves before the first reservation", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Reserve)
		p.target.linked, p.target.offline = false, true
		if err := p.source.drive(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		if p.source.row.Phase != Failed || p.source.row.Code != Unavailable ||
			p.decision.State != remoteproto.AgentMoveReleased {
			t.Fatal("removing the target prevented cancellation")
		}
		p.source.recoverAtBoot(t)
		p.assertOwner(t, p.source)
		p.target.offline = false
		p.target.recoverAtBoot(t)
		if p.target.mode != "" {
			t.Fatal("the removed target kept its import")
		}
	})
	for _, phase := range []string{Freeze, Export, Prepare, Reserve, Confirm} {
		t.Run("Should cancel before the decision at "+phase, func(t *testing.T) {
			t.Parallel()
			p := newMovePair(t)
			j := p.stopAt(t, phase)
			for range 2 {
				res, err := p.source.Cancel(t.Context(), j.MoveID)
				if err != nil || res.Phase != Canceled {
					t.Fatal("cancel", err)
				}
			}
			p.source.recoverAtBoot(t)
			p.assertOwner(t, p.source)
			if p.target.mode != "" || decided(p.decision) {
				t.Fatal("cancellation left a target")
			}
		})
	}
	for _, phase := range []string{Freeze, Export, Prepare, opPayload, Reserve, InProgress, Confirm, Archive, Complete} {
		t.Run("Should recover after an error at "+phase, func(t *testing.T) {
			t.Parallel()
			p := newMovePair(t)
			p.source.failAt = phase
			if phase == Reserve {
				p.releaseErr = refuse(Unavailable)
			}
			if _, err := p.source.Start(t.Context(), moveInput()); err != nil {
				t.Fatal(err)
			}
			p.source.workers.Wait()
			if phase == Reserve && (p.source.mode != "moving" || p.target.mode != "arriving") {
				t.Fatal("an unknown reservation outcome allowed the source to run")
			}
			if phase == InProgress &&
				(p.source.row.Phase != Failed || p.target.mode != "" || p.source.mode != "active") {
				t.Fatal("a failed reservation did not release both computers")
			}
			p.source.failAt = ""
			p.releaseErr = nil
			p.source.recoverAtBoot(t)
			if phase == Archive || phase == Complete {
				p.assertOwner(t, p.target)
			} else {
				p.assertOwner(t, p.source)
			}
		})
	}
	t.Run("Should reject cancellation if Cloud already committed despite the missing reply", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Confirm)
		p.loseConfirmation = true
		if err := p.source.advance(t.Context(), j); Code(err) != Unavailable {
			t.Fatal(err)
		}
		p.outage = false
		if _, err := p.source.Cancel(t.Context(), j.MoveID); Code(err) != alreadyCommitted {
			t.Fatal(err)
		}
		p.source.recoverAtBoot(t)
		p.assertOwner(t, p.target)
	})
}

// IT-017. The transaction order, including a canceled third move, is exercised by TestAgentMoveOwnership.
func TestMoveRestoration(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a linked owner and fence an offline copy when it reconnects", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Completed)
		ctx := t.Context()
		p.restoreErr = &Refusal{Code: Lost, ComputerID: "target", ComputerName: "work"}
		if _, err := p.source.Restore(ctx, j.MoveID); Code(err) != Lost || p.source.row.OwnerName != "work" {
			t.Fatal("linked owner was not identified", err)
		}
		p.assertOwner(t, p.target)
		p.target.linked = false
		p.target.offline = true
		p.restoreErr = nil
		p.restore = remoteproto.AgentMoveDecision{Generation: 3, OwnerGeneration: 3, State: remoteproto.AgentMoveActive}
		if !p.source.CanRestore(ctx, p.source.row) {
			t.Fatal("unlinked target still blocked restore")
		}
		for range 2 {
			got, err := p.source.Restore(ctx, j.MoveID)
			if err != nil || !got.Restored || got.Generation != 3 {
				t.Fatal("restore", err)
			}
		}
		p.target.offline = false
		p.target.recoverAtBoot(t)
		p.assertOwner(t, p.source)
		if p.target.row.Phase != Superseded || p.target.stops != 1 {
			t.Fatal("superseded copy still runs")
		}
	})
	for _, phase := range []string{Reserve, Confirm} {
		t.Run("Should restore the first prepared target without its source at "+phase, func(t *testing.T) {
			t.Parallel()
			p := newMovePair(t)
			j := p.stopAt(t, phase)
			p.source.linked = false
			p.source.offline = true
			p.target.now = p.target.now.Add(24 * time.Hour)
			p.target.recoverAtBoot(t)
			if p.target.row.Phase != Prepared || !p.target.CanRestore(t.Context(), p.target.row) {
				t.Fatal("prepared receipt expired or lost its source")
			}
			generation := j.Generation + 1
			p.restore = remoteproto.AgentMoveDecision{Generation: generation, OwnerGeneration: generation,
				State: remoteproto.AgentMoveActive}
			if _, err := p.target.Restore(t.Context(), j.MoveID); err != nil {
				t.Fatal(err)
			}
			p.source.offline = false
			p.source.recoverAtBoot(t)
			p.assertOwner(t, p.target)
		})
	}
	t.Run("Should discard a late activation after recovery on the source", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Activate)
		p.target.linked = false
		p.restore = remoteproto.AgentMoveDecision{Generation: 3, OwnerGeneration: 3, State: remoteproto.AgentMoveActive}
		if _, err := p.source.Restore(t.Context(), j.MoveID); err != nil {
			t.Fatal(err)
		}
		p.target.recoverAtBoot(t)
		if p.target.row.Phase != Superseded || p.target.mode != "" {
			t.Fatal("a late claim retained the import")
		}
		p.assertOwner(t, p.source)
	})
	t.Run("Should not suspend a moved agent because Cloud cannot answer", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.stopAt(t, Completed)
		p.outage = true
		reads := p.reads
		p.target.recoverAtBoot(t)
		if err := p.target.BeforeTurn(t.Context(), "agent"); err != nil || p.reads != reads+1 {
			t.Fatal("unexpected comparison", err)
		}
		p.assertOwner(t, p.target)
		p.outage = false
		p.target.now = p.target.now.Add(time.Minute)
		p.decision.OwnerGeneration++
		if err := p.target.BeforeTurn(t.Context(), "agent"); Code(err) != Lost {
			t.Fatal("missed supersession", err)
		}
		p.assertOwner(t, nil)
	})
	t.Run("Should recover an interrupted activation without a second scheduled turn", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.stopAt(t, Archive)
		p.target.failAt = Activate
		p.target.recoverAtBoot(t)
		if p.target.row.Phase != Activate || p.target.mode != "arriving" {
			t.Fatal("lost the activation receipt")
		}
		p.target.failAt = ""
		p.target.recoverAtBoot(t)
		p.target.recoverAtBoot(t)
		if p.target.checks != 1 {
			t.Fatal("activation did not run the overdue check exactly once")
		}
		p.assertOwner(t, p.target)
	})
}

func TestMoveInterruptedLocalCommit(t *testing.T) {
	t.Parallel()
	t.Run("Should retry until the target installs the agent after the Cloud claim", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		j := p.stopAt(t, Activate)
		p.target.failInstall = true
		if err := p.source.drive(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		if p.decision.State != remoteproto.AgentMoveActive || p.target.mode != "arriving" ||
			p.target.row.Phase != Activate {
			t.Fatal("the installation did not fail after the Cloud claim")
		}
		p.assertOwner(t, nil)
		if p.source.mode != "archived" || !p.source.row.CanRetry() || p.source.stops != 0 {
			t.Fatal("the source reported completion before the local activation")
		}
		p.target.offline = true
		p.source.recoverAtBoot(t)
		if !p.source.row.CanRetry() || p.source.stops != 0 {
			t.Fatal("the Cloud claim replaced the offline target's receipt")
		}
		p.target.offline, p.target.failInstall = false, false
		retry, err := p.source.Start(t.Context(), moveInput())
		if err != nil || retry.MoveID != j.MoveID {
			t.Fatal("the source did not retry delivery", err)
		}
		p.source.workers.Wait()
		p.assertOwner(t, p.target)
		if p.source.row.Phase != Completed || p.source.row.CanRetry() || p.source.stops != 1 ||
			p.target.row.Phase != Completed || p.target.checks != 1 {
			t.Fatal("the target receipt did not complete the move exactly once")
		}
	})
	t.Run("Should stop retrying an offline destination when a newer owner takes over", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.stopAt(t, Activate)
		p.target.offline = true
		p.decision.OwnerGeneration++
		p.source.recoverAtBoot(t)
		if p.source.row.Phase != Superseded || p.source.row.CanRetry() || p.source.stops != 1 ||
			p.source.row.Generation != p.decision.OwnerGeneration {
			t.Fatal("the source reported delivery to a superseded destination")
		}
		p.assertOwner(t, nil)
	})
	t.Run("Should retry a failed archive before a scheduled turn even when Cloud goes offline", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.stopAt(t, Completed)
		p.decision.OwnerGeneration++
		p.target.failAt = Archive
		if err := p.target.BeforeTurn(t.Context(), "agent"); err == nil || !p.target.row.Stopping {
			t.Fatal("a failed archive lost the decision", err)
		}
		p.target.failAt = ""
		p.outage = true
		reads := p.reads
		if err := p.target.BeforeTurn(t.Context(), "agent"); Code(err) != Lost || p.reads != reads {
			t.Fatal("a known supersession depended on a new Cloud read", err)
		}
		p.assertOwner(t, nil)
	})
	t.Run("Should archive a superseded activation after the local commit and before the receipt", func(t *testing.T) {
		t.Parallel()
		p := newMovePair(t)
		p.stopAt(t, Completed)
		p.target.row.Phase = Activate
		p.decision.OwnerGeneration = 3
		p.target.recoverAtBoot(t)
		if p.target.mode != "archived" || p.target.row.Phase != Superseded || p.target.stops != 1 {
			t.Fatal("a superseded activation survived a restart")
		}
	})
}
