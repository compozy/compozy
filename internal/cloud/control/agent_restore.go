// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

// restore runs under the same account lock as confirm, release and unlink.
// A restore consumes a new number. It never changes the decision of a confirmed move.
func (c *agentMoveChange) restore(ctx context.Context) (store.AgentMove, error) {
	if c.move.RestoredFrom != "" {
		return c.replayRestore(ctx, c.move)
	}
	if c.move.MoveID != "" {
		ref := c.input.AgentMoveRef
		ref.MoveID = restorePrefix + ref.MoveID
		prior, err := c.q.AgentMove(ctx, ref)
		if err == nil {
			return c.replayRestore(ctx, prior)
		}
		if !errors.Is(err, store.ErrNotFound) {
			return store.AgentMove{}, err
		}
	}
	candidate, err := c.restoreCandidate(ctx)
	if err != nil {
		return store.AgentMove{}, err
	}
	if err := c.checkRestoreOwner(ctx); err != nil {
		return store.AgentMove{}, err
	}
	if c.latest.State == remoteproto.AgentMoveReserved {
		if _, err := c.q.DecideAgentMove(
			ctx,
			c.input.AgentMoveRef,
			c.latest,
			remoteproto.AgentMoveReleased,
			nil,
		); err != nil {
			return store.AgentMove{}, err
		}
	}
	restored, err := c.q.CreateAgentMove(ctx, c.input.AgentMoveRef, candidate)
	if err == nil {
		c.owner = restored
	}
	return restored, err
}

func (c *agentMoveChange) replayRestore(ctx context.Context, prior store.AgentMove) (store.AgentMove, error) {
	if prior.Target != c.caller.ID || !prior.Accepts(c.input.Token) {
		return store.AgentMove{}, ErrUnauthorized
	}
	if prior.Generation != c.owner.Generation {
		if err := c.checkRestoreOwner(ctx); err != nil {
			return store.AgentMove{}, err
		}
		return store.AgentMove{}, errMoveSuperseded
	}
	return prior, nil
}

func (c *agentMoveChange) restoreCandidate(ctx context.Context) (store.AgentMove, error) {
	candidate := store.AgentMove{
		Generation: c.latest.Generation + 1, State: remoteproto.AgentMoveActive, Target: c.caller.ID,
		MoveID: restorePrefix + c.input.MoveID, RestoredFrom: c.input.MoveID,
	}
	switch c.move.State {
	case remoteproto.AgentMoveConfirmed, remoteproto.AgentMoveActive:
		if c.caller.ID == c.move.Target && c.owner.Generation == c.move.Generation {
			return store.AgentMove{}, &AgentMoveConflict{ID: c.caller.ID, Name: c.caller.Name}
		}
		if c.caller.ID != c.move.Source {
			return store.AgentMove{}, ErrUnauthorized
		}
		candidate.Source = c.move.Target
	case remoteproto.AgentMoveReserved:
		if c.caller.ID != c.move.Target {
			return store.AgentMove{}, ErrUnauthorized
		}
		candidate.Source = c.move.Source
	case remoteproto.AgentMoveReleased:
		return store.AgentMove{}, errMoveSuperseded
	default:
		// A prepared target can lose its source before the reservation reaches Cloud.
		if err := c.verifyPreparation(ctx); err != nil {
			return store.AgentMove{}, err
		}
		candidate.MoveID = c.input.MoveID
		candidate.Source = c.input.SourceComputerID
	}
	return candidate, nil
}

func (c *agentMoveChange) checkRestoreOwner(ctx context.Context) error {
	if c.owner.Generation > 1 {
		owner, err := c.linkedComputer(ctx, c.owner.Target)
		if err != nil {
			return err
		}
		if owner.ID != "" {
			return &AgentMoveConflict{ID: owner.ID, Name: owner.Name}
		}
	}
	if c.latest.State == remoteproto.AgentMoveReserved {
		source, err := c.linkedComputer(ctx, c.latest.Source)
		if err != nil {
			return err
		}
		if source.ID != "" {
			return errMoveInProgress
		}
	}
	if c.move.Source == c.caller.ID {
		target, err := c.linkedComputer(ctx, c.move.Target)
		if err != nil {
			return err
		}
		if target.ID != "" {
			return &AgentMoveConflict{ID: target.ID, Name: target.Name}
		}
	}
	return nil
}

func (c *agentMoveChange) linkedComputer(
	ctx context.Context,
	id remoteproto.ComputerID,
) (store.ControlComputer, error) {
	computer, err := ownedComputer(ctx, c.q, c.input.AccountID, id)
	if errors.Is(err, errComputerNotOwned) {
		return store.ControlComputer{}, nil
	}
	return computer, err
}

func (c *agentMoveChange) verifyPreparation(ctx context.Context) error {
	source, err := c.q.ControlComputer(ctx, c.input.SourceComputerID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if source.AccountID != c.input.AccountID {
		return ErrUnauthorized
	}
	p, err := remoteproto.VerifyAgentMoveProof(c.input.Proof, source.Key)
	if err != nil || !p.Matches(c.input.AgentMoveRef, remoteproto.AgentMovePrepare, source.ID, c.caller.ID) {
		return ErrProofInvalid
	}
	if c.owner.Target != "" && c.owner.Target != source.ID {
		return errMoveSuperseded
	}
	// A canceled reservation consumes a number but cannot invalidate a newer copy of the same owner.
	next := c.latest.Generation + 1
	if p.Generation != next && (c.latest.State != remoteproto.AgentMoveReleased ||
		p.Generation <= c.owner.Generation || p.Generation > next) {
		return errMoveSuperseded
	}
	if source.UnlinkedAt.IsZero() {
		return errMoveInProgress
	}
	return nil
}
