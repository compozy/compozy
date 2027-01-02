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
			h.failAt = "payload"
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
		if _, err := p.source.Cancel(t.Context(), j.MoveID); Code(err) != "move_committed" {
			t.Fatal(err)
		}
		p.target.offline = false
		retry, err := p.source.Start(t.Context(), moveInput())
		if err != nil || retry.MoveID != j.MoveID {
			t.Fatal("failed to retry the same move", err)
		}
		p.source.workers.Wait()
		for range 2 {
			r, err := p.source.send(t.Context(), p.source.row, "decide", nil)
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
		_, err := p.target.Dispatch(t.Context(), j.MoveID, "payload", bytes.NewBufferString("wrong"))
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

func TestMoveCancellation(t *testing.T) {
	t.Parallel()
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
	for _, phase := range []string{Freeze, Export, Prepare, "payload", Reserve, InProgress, Confirm, Archive, Complete} {
		t.Run("Should recover after an error at "+phase, func(t *testing.T) {
			t.Parallel()
			p := newMovePair(t)
			p.source.failAt = phase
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
		if _, err := p.source.Cancel(t.Context(), j.MoveID); Code(err) != "move_committed" {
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
