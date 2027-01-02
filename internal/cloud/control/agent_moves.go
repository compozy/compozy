// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const restorePrefix = "restore:"

var (
	errMoveSuperseded = &Error{
		http.StatusConflict,
		remoteproto.AgentMoveSuperseded,
		"Another computer owns this agent.",
	}
	errMoveInProgress = &Error{http.StatusConflict, remoteproto.AgentMoveInProgress, "A computer is moving this agent."}
)

// AgentMoveConflict identifies a linked owner only to a verified participant in the same account.
type AgentMoveConflict struct {
	ID   remoteproto.ComputerID
	Name string
}

func (e *AgentMoveConflict) Error() string { return remoteproto.AgentMoveSuperseded }

func validMoveRef(ref remoteproto.AgentMoveRef) bool {
	return ref.AccountID != "" && len(ref.AccountID) <= 256 && ref.OriginID != "" && len(ref.OriginID) <= 256 &&
		ref.MoveID != "" && len(ref.MoveID) <= 256 && !strings.HasPrefix(ref.MoveID, restorePrefix) &&
		len(ref.Token) >= 26 && len(ref.Token) <= 256
}

// ReadAgentMove also works after unlink. A missing move and a bad token have the same response.
func (s *Service) ReadAgentMove(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
) (remoteproto.AgentMoveDecision, error) {
	if !validMoveRef(ref) {
		return remoteproto.AgentMoveDecision{}, ErrUnauthorized
	}
	decision, err := s.db.ReadAgentMoveDecision(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return remoteproto.AgentMoveDecision{}, ErrUnauthorized
	}
	return decision, err
}

type agentMoveChange struct {
	q                   *store.Queries
	input               remoteproto.AgentMoveRequest
	caller              store.ControlComputer
	move, owner, latest store.AgentMove
}

// ChangeAgentMove serializes every decision with account unlink and with the first reservation.
func (s *Service) ChangeAgentMove(
	ctx context.Context, computer store.ControlComputer, proof ComputerRequestAuth, principal DevicePrincipal,
	action string, input remoteproto.AgentMoveRequest,
) (remoteproto.AgentMoveDecision, error) {
	var result remoteproto.AgentMoveDecision
	if !validMoveRef(input.AgentMoveRef) || input.AccountID != computer.AccountID {
		return result, ErrUnauthorized
	}
	if err := s.consumeComputerProof(ctx, computer, proof); err != nil {
		return result, err
	}
	err := s.accountTransaction(ctx, computer.AccountID, func(q *store.Queries, account store.ControlAccount) error {
		if err := activeAccount(account); err != nil {
			return err
		}
		caller, err := ownedComputer(ctx, q, account.ID, computer.ID)
		if err != nil {
			return err
		}
		if caller.Key != computer.Key {
			return ErrProofInvalid
		}
		if action == remoteproto.AgentMoveRestore {
			if principal.AccountID != account.ID {
				return ErrUnauthorized
			}
			if _, err := checkDevice(ctx, q, account, principal); err != nil {
				return err
			}
		}
		change := agentMoveChange{q: q, input: input, caller: caller}
		result, err = change.apply(ctx, s, action)
		return err
	})
	if err != nil {
		return remoteproto.AgentMoveDecision{}, err
	}
	return result, nil
}

func (c *agentMoveChange) apply(ctx context.Context, s *Service, action string) (remoteproto.AgentMoveDecision, error) {
	ref := c.input.AgentMoveRef
	move, err := c.q.AgentMove(ctx, ref)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return remoteproto.AgentMoveDecision{}, err
	}
	if err == nil && !move.Accepts(ref.Token) {
		return remoteproto.AgentMoveDecision{}, ErrUnauthorized
	}
	c.move = move
	c.owner, c.latest, err = c.q.AgentOwnership(ctx, ref)
	if err != nil {
		return remoteproto.AgentMoveDecision{}, err
	}
	switch {
	case action == remoteproto.AgentMovePreflight, action == remoteproto.AgentMoveReserve,
		action == remoteproto.AgentMoveRelease && move.MoveID == "":
		move, err = c.allocate(ctx, s, action)
	case action == remoteproto.AgentMoveRestore:
		move, err = c.restore(ctx)
	default:
		if move.MoveID == "" {
			return remoteproto.AgentMoveDecision{}, ErrUnauthorized
		}
		move, err = c.advance(ctx, action)
	}
	if err != nil {
		return remoteproto.AgentMoveDecision{}, err
	}
	return move.Decision(c.owner.Generation), nil
}

func (c *agentMoveChange) allocate(ctx context.Context, s *Service, action string) (store.AgentMove, error) {
	target := c.input.TargetComputerID
	if target == "" || target == c.caller.ID || c.input.OwnerGeneration < 1 {
		return store.AgentMove{}, ErrInvalidInput
	}
	if c.input.SourceComputerID != "" && c.input.SourceComputerID != c.caller.ID {
		return store.AgentMove{}, ErrUnauthorized
	}
	if token := c.input.SourceToken; token != "" && (len(token) < 26 || len(token) > 256) {
		return store.AgentMove{}, ErrInvalidInput
	}
	if c.move.MoveID != "" {
		if action == remoteproto.AgentMovePreflight {
			return store.AgentMove{}, errMoveSuperseded
		}
		return c.replayReservation()
	}
	if err := c.checkSource(ctx, action); err != nil {
		return store.AgentMove{}, err
	}
	if action == remoteproto.AgentMoveRelease {
		// Fence a signed preparation even if the target left before reservation.
		return c.insert(ctx, remoteproto.AgentMoveReleased)
	}
	if _, err := ownedComputer(ctx, c.q, c.input.AccountID, target); err != nil {
		return store.AgentMove{}, err
	}
	subs, err := c.q.Subscriptions(ctx, c.input.AccountID)
	if err != nil {
		return store.AgentMove{}, err
	}
	if plan.Derive(subs, s.config.MonthlyPrice, s.config.AnnualPrice, s.config.Now()) != plan.Pro {
		return store.AgentMove{}, errPlanRequired
	}
	if action == remoteproto.AgentMovePreflight {
		return store.AgentMove{Generation: c.owner.Generation, State: remoteproto.AgentMoveEligible}, nil
	}
	return c.insert(ctx, remoteproto.AgentMoveReserved)
}

func (c *agentMoveChange) replayReservation() (store.AgentMove, error) {
	if c.move.Source != c.caller.ID || c.move.Target != c.input.TargetComputerID || c.move.RestoredFrom != "" {
		return store.AgentMove{}, ErrUnauthorized
	}
	if c.move.Generation < c.owner.Generation || c.move.State == remoteproto.AgentMoveReleased {
		return store.AgentMove{}, errMoveSuperseded
	}
	return c.move, nil
}

func (c *agentMoveChange) checkSource(ctx context.Context, action string) error {
	if c.latest.State == remoteproto.AgentMoveReserved {
		return errMoveInProgress
	}
	if c.input.OwnerGeneration != c.owner.Generation {
		return errMoveSuperseded
	}
	if c.owner.Target == "" || c.owner.Target == c.caller.ID {
		if c.owner.State == remoteproto.AgentMoveConfirmed {
			return errMoveInProgress
		}
		return nil
	}
	if action != remoteproto.AgentMovePreflight || c.owner.Generation != 1 ||
		c.latest.State != remoteproto.AgentMoveReleased || c.caller.InstallationID == "" {
		return errMoveSuperseded
	}
	// The installation ID alone is caller supplied. Only the prior source could register this credential.
	digest := sha256.Sum256([]byte(c.input.SourceToken))
	if subtle.ConstantTimeCompare(digest[:], c.latest.SourceTokenDigest) != 1 {
		return errMoveSuperseded
	}
	old, err := c.q.ControlComputer(ctx, c.owner.Target)
	if err != nil {
		return err
	}
	if old.UnlinkedAt.IsZero() || old.AccountID != c.caller.AccountID || old.InstallationID != c.caller.InstallationID {
		return errMoveSuperseded
	}
	if !c.input.BindSource {
		return nil
	}
	return c.q.RelinkAgentMoveSource(ctx, c.input.AgentMoveRef, c.latest.Generation, c.caller.ID)
}

func (c *agentMoveChange) insert(ctx context.Context, state string) (store.AgentMove, error) {
	move := store.AgentMove{
		Generation: c.latest.Generation + 1, MoveID: c.input.MoveID,
		Source: c.caller.ID, Target: c.input.TargetComputerID, State: state,
	}
	if c.owner.Generation == 1 && c.input.SourceToken != "" {
		digest := sha256.Sum256([]byte(c.input.SourceToken))
		move.SourceTokenDigest = digest[:]
	}
	return c.q.CreateAgentMove(ctx, c.input.AgentMoveRef, move)
}

func (c *agentMoveChange) advance(ctx context.Context, action string) (store.AgentMove, error) {
	m := c.move
	if (action == remoteproto.AgentMoveActivate && c.caller.ID != m.Target) ||
		(action != remoteproto.AgentMoveActivate && c.caller.ID != m.Source) {
		return store.AgentMove{}, ErrUnauthorized
	}
	if m.Generation < c.owner.Generation || m.RestoredFrom != "" {
		return store.AgentMove{}, errMoveSuperseded
	}
	switch action {
	case remoteproto.AgentMoveConfirm:
		return c.confirm(ctx)
	case remoteproto.AgentMoveRelease:
		if m.State == remoteproto.AgentMoveReleased {
			return m, nil
		}
		if m.State != remoteproto.AgentMoveReserved {
			return store.AgentMove{}, errMoveSuperseded
		}
		return c.q.DecideAgentMove(ctx, c.input.AgentMoveRef, m, remoteproto.AgentMoveReleased, nil)
	case remoteproto.AgentMoveActivate:
		if m.State == remoteproto.AgentMoveActive {
			return m, nil
		}
		if m.State != remoteproto.AgentMoveConfirmed {
			return store.AgentMove{}, errMoveSuperseded
		}
		return c.q.DecideAgentMove(ctx, c.input.AgentMoveRef, m, remoteproto.AgentMoveActive, nil)
	default:
		return store.AgentMove{}, ErrInvalidInput
	}
}

func (c *agentMoveChange) confirm(ctx context.Context) (store.AgentMove, error) {
	m := c.move
	p, err := remoteproto.VerifyAgentMoveProof(c.input.Proof, c.caller.Key)
	if err != nil || !p.Matches(c.input.AgentMoveRef, remoteproto.AgentMoveConfirm, m.Source, m.Target) ||
		p.Generation != m.Generation {
		return store.AgentMove{}, ErrProofInvalid
	}
	digest := sha256.Sum256([]byte(c.input.Proof))
	if m.State != remoteproto.AgentMoveReserved {
		if subtle.ConstantTimeCompare(m.ConfirmationDigest, digest[:]) == 1 {
			return m, nil
		}
		return store.AgentMove{}, errMoveSuperseded
	}
	if _, err := ownedComputer(ctx, c.q, c.input.AccountID, m.Target); err != nil {
		return store.AgentMove{}, err
	}
	confirmed, err := c.q.DecideAgentMove(ctx, c.input.AgentMoveRef, m, remoteproto.AgentMoveConfirmed, digest[:])
	if err == nil {
		c.owner = confirmed
	}
	return confirmed, err
}
