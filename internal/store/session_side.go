package store

import (
	"context"
	"errors"
	"slices"
)

var ErrSessionSideParentArchived = errors.New("session: side chat parent is archived")

var (
	ErrSessionNotSide           = errors.New("session: target is not a side chat")
	ErrSessionSideFamilyChanged = errors.New("session: side chat family changed")
)

type SessionSideStore interface {
	ListSessionSidesForLifecycle(context.Context, string, string) ([]SessionInfo, error)
	ListSessionSides(context.Context, string, string, bool) ([]SessionInfo, error)
}

type OwnedSideChain struct {
	WorkspaceID  string
	ProfileID    string
	OwnerID      string
	ParentID     string
	Predecessors []string
	Subagents    []string
}

func (chain OwnedSideChain) Equal(other OwnedSideChain) bool {
	return chain.OwnerID == other.OwnerID && chain.WorkspaceID == other.WorkspaceID &&
		chain.ProfileID == other.ProfileID && chain.ParentID == other.ParentID &&
		slices.Equal(chain.Predecessors, other.Predecessors) && slices.Equal(chain.Subagents, other.Subagents)
}

type OwnedSideChainStore interface {
	OwnedSideChain(context.Context, string, string) (OwnedSideChain, error)
	DeleteOwnedSideChainTx(context.Context, OwnedSideChain, bool) error
}
