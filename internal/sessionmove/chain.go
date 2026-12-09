package sessionmove

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
)

const maxMoveChainHops = 8

type ChainLocation struct {
	Next *contract.ComputerMoveParty `json:"next,omitempty"`
}

func (c *Coordinator) ResolveChain(
	ctx context.Context,
	computer, id string,
	localStart, localOnly bool,
) (contract.ComputerMoveLocation, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return contract.ComputerMoveLocation{}, refusal("invalid_request", "A session id is required.")
	}
	if localStart && computer != "" && computer != localComputer && !c.local(computer) {
		return contract.ComputerMoveLocation{}, session.ErrMoveNotFound
	}
	start, err := c.resolve(ctx, computer)
	if err != nil {
		return contract.ComputerMoveLocation{}, err
	}
	return followMoveChain(
		ctx,
		party(start, id),
		func(ctx context.Context, at contract.ComputerMoveParty) (ChainLocation, error) {
			if at.ComputerID == "" || c.local(at.ComputerID) {
				return c.peer.chainLocation(ctx, at.SessionID)
			}
			if localOnly {
				return ChainLocation{}, session.ErrMoveNotFound
			}
			return callPeer[ChainLocation](ctx, c.client, at.ComputerID, peerChainLocation, at.SessionID, nil)
		},
	)
}

func followMoveChain(
	ctx context.Context, start contract.ComputerMoveParty,
	read func(context.Context, contract.ComputerMoveParty) (ChainLocation, error),
) (contract.ComputerMoveLocation, error) {
	type endpoint struct{ computer, session string }
	seen := make(map[endpoint]bool, maxMoveChainHops+1)
	result := contract.ComputerMoveLocation{Location: start}
	at := start
	for hop := 0; hop <= maxMoveChainHops; hop++ {
		id := endpoint{at.ComputerID, at.SessionID}
		if seen[id] {
			break
		}
		pointer, err := read(ctx, at)
		if err != nil {
			if hop == 0 {
				return result, err
			}
			break
		}
		result.Location, result.Hops = at, hop
		if pointer.Next == nil {
			return result, nil
		}
		seen[id] = true
		at = *pointer.Next
	}
	result.LastSeen = true
	return result, nil
}

func (p *Peer) chainLocation(ctx context.Context, id string) (ChainLocation, error) {
	next, err := p.Service.MoveForwardPointer(ctx, id)
	if errors.Is(err, session.ErrSessionNotFound) {
		return ChainLocation{}, session.ErrMoveNotFound
	}
	if err != nil || next.SessionID == "" {
		return ChainLocation{}, err
	}
	location := party(next.MoveComputer, next.SessionID)
	return ChainLocation{Next: &location}, nil
}
