package store

import (
	"context"
	"errors"
	"slices"
	"time"
)

var ErrSessionSideParentArchived = errors.New("session: side chat parent is archived")

var (
	ErrSessionSideUnavailable   = errors.New("session: side chat store is unavailable")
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
	Helpers      []string
}

// MemberIDs includes daemon helpers after their parents without counting them as delegates.
func (chain OwnedSideChain) MemberIDs() []string {
	return slices.Concat([]string{chain.OwnerID}, chain.Predecessors, chain.Subagents, chain.Helpers)
}

func (chain OwnedSideChain) Equal(other OwnedSideChain) bool {
	return chain.OwnerID == other.OwnerID && chain.WorkspaceID == other.WorkspaceID &&
		chain.ProfileID == other.ProfileID && chain.ParentID == other.ParentID &&
		slices.Equal(chain.Predecessors, other.Predecessors) && slices.Equal(chain.Subagents, other.Subagents) &&
		slices.Equal(chain.Helpers, other.Helpers)
}

type OwnedSideChainStore interface {
	OwnedSideChain(context.Context, string, string) (OwnedSideChain, error)
	DeleteOwnedSideChainTx(context.Context, OwnedSideChain, bool) error
}

type SessionSidePromotion struct {
	FormerParentSessionID     string    `json:"former_parent_session_id"`
	PromotedAt                time.Time `json:"promoted_at"`
	GenerationAtPromotion     int64     `json:"generation_at_promotion"`
	NoticeDeliveredGeneration int64     `json:"notice_delivered_generation,omitzero"`
}

func (p *SessionSidePromotion) Clone() *SessionSidePromotion {
	if p == nil {
		return nil
	}
	return new(*p)
}

type SidePromotionRecord struct {
	Promotion SessionSidePromotion
	Members   []SessionInfo
}

type SessionSidePromotionStore interface {
	PromoteSessionSideTx(context.Context, OwnedSideChain, int64) (SidePromotionRecord, error)
	SessionSidePromotions(context.Context, string) ([]SidePromotionRecord, error)
}
