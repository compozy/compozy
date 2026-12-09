package session

import (
	"context"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

// MoveForwardPointer reads the journal so even deleted moved copies keep forwarding.
func (s *MoveService) MoveForwardPointer(ctx context.Context, id string) (MoveIdentity, error) {
	row, found, err := s.journal.LatestSessionMove(ctx, id)
	if err != nil {
		return MoveIdentity{}, err
	}
	if found {
		if _, err := remoteproto.MoveProtocol(row.Protocol); err != nil {
			return MoveIdentity{}, err
		}
	}
	if found && row.Role == store.MoveRoleSource && (row.Phase == store.MoveCommitted || row.Phase == store.MoveMoved) {
		return MoveIdentity{MoveComputer: MoveComputer{ComputerID: row.TargetComputerID, Name: row.TargetComputerName},
			SessionID: row.TargetSessionID}, nil
	}
	if found && row.Role == store.MoveRoleTarget && row.Phase != store.MoveActive {
		return MoveIdentity{}, ErrMoveNotFound
	}
	_, err = s.manager.Status(ctx, id)
	return MoveIdentity{}, err
}
