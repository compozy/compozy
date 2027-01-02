// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"

	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
	"github.com/compozy/compozy/internal/remoteproto"
)

type AgentMove struct {
	Generation                      int64
	Source, Target                  remoteproto.ComputerID
	RelinkedSource                  remoteproto.ComputerID
	SourceTokenDigest               []byte
	MoveID, State, RestoredFrom     string
	TokenDigest, ConfirmationDigest []byte
}

func (m AgentMove) Accepts(token string) bool {
	digest := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(m.TokenDigest, digest[:]) == 1
}

func (m AgentMove) Decision(owner int64) remoteproto.AgentMoveDecision {
	return remoteproto.AgentMoveDecision{
		Generation: m.Generation, OwnerGeneration: owner, State: m.State,
		ConfirmationDigest: base64.RawURLEncoding.EncodeToString(m.ConfirmationDigest),
	}
}

func agentMove(row sqlcgen.AgentOwnerGeneration, err error) (AgentMove, error) {
	if err != nil {
		return AgentMove{}, err
	}
	return AgentMove{
		Generation: row.Generation, State: row.State, MoveID: row.MoveID,
		RelinkedSource: remoteproto.ComputerID(row.RelinkedSourceID.String), SourceTokenDigest: row.SourceTokenDigest,
		Source: remoteproto.ComputerID(row.SourceComputerID), Target: remoteproto.ComputerID(row.TargetComputerID),
		TokenDigest: row.TokenDigest, ConfirmationDigest: row.ConfirmationDigest, RestoredFrom: row.RestoredFrom.String,
	}, nil
}

// ReadAgentMoveDecision reads the decision and the current owner in one Postgres snapshot.
func (q *Queries) ReadAgentMoveDecision(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
) (remoteproto.AgentMoveDecision, error) {
	row, err := q.generated.ReadAgentMoveDecision(ctx, sqlcgen.ReadAgentMoveDecisionParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID, MoveID: ref.MoveID,
	})
	if err != nil {
		return remoteproto.AgentMoveDecision{}, err
	}
	move := AgentMove{
		Generation:         row.Generation,
		State:              row.State,
		TokenDigest:        row.TokenDigest,
		ConfirmationDigest: row.ConfirmationDigest,
	}
	if !move.Accepts(ref.Token) {
		return remoteproto.AgentMoveDecision{}, ErrNotFound
	}
	return move.Decision(row.OwnerGeneration), nil
}

func (q *Queries) AgentMove(ctx context.Context, ref remoteproto.AgentMoveRef) (AgentMove, error) {
	return agentMove(q.generated.AgentMove(ctx, sqlcgen.AgentMoveParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID, MoveID: ref.MoveID,
	}))
}

// AgentOwnership separates the last allocated number from the last committed owner.
// The caller holds the account lock. Released numbers cannot be reused.
func (q *Queries) AgentOwnership(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
) (owner, latest AgentMove, err error) {
	latest, err = agentMove(q.generated.LatestAgentMove(ctx, sqlcgen.LatestAgentMoveParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID,
	}))
	if errors.Is(err, ErrNotFound) {
		return AgentMove{Generation: 1}, AgentMove{Generation: 1}, nil
	}
	if err != nil {
		return owner, latest, err
	}
	owner, err = agentMove(q.generated.AgentOwner(ctx, sqlcgen.AgentOwnerParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID,
	}))
	if errors.Is(err, ErrNotFound) {
		return AgentMove{Generation: 1, Target: cmp.Or(latest.RelinkedSource, latest.Source)}, latest, nil
	}
	return owner, latest, err
}

func (q *Queries) RelinkAgentMoveSource(
	ctx context.Context, ref remoteproto.AgentMoveRef, generation int64, id remoteproto.ComputerID,
) error {
	_, err := q.generated.RelinkAgentMoveSource(ctx, sqlcgen.RelinkAgentMoveSourceParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID, Generation: generation, ComputerID: string(id),
	})
	return err
}

func (q *Queries) CreateAgentMove(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
	move AgentMove,
) (AgentMove, error) {
	digest := sha256.Sum256([]byte(ref.Token))
	return agentMove(q.generated.CreateAgentMove(ctx, sqlcgen.CreateAgentMoveParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID, MoveID: move.MoveID, Generation: move.Generation,
		SourceComputerID: string(move.Source), TargetComputerID: string(move.Target), State: move.State,
		TokenDigest: digest[:], RestoredFrom: dbText(move.RestoredFrom),
		SourceTokenDigest: move.SourceTokenDigest,
	}))
}

func (q *Queries) DecideAgentMove(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
	move AgentMove,
	state string,
	digest []byte,
) (AgentMove, error) {
	return agentMove(q.generated.DecideAgentMove(ctx, sqlcgen.DecideAgentMoveParams{
		AccountID: ref.AccountID, OriginID: ref.OriginID, Generation: move.Generation,
		OldState: move.State, NewState: state, Digest: digest,
	}))
}
