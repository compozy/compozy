package session

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func sessionCatalogPosition(info *store.SessionInfo, sortKey string) store.SessionCatalogPosition {
	position := store.SessionCatalogPosition{
		PrimaryAt:   info.UpdatedAt.UTC(),
		SecondaryAt: info.CreatedAt.UTC(),
		CreatedAt:   info.CreatedAt.UTC(),
		ID:          strings.TrimSpace(info.ID),
	}
	if sortKey == ListSortName {
		position.Name = new(
			store.LowerSessionCatalogSearchText(
				sessionCatalogDisplayTitle(&Info{ID: position.ID, Name: info.Name, AgentName: info.AgentName}),
			),
		)
		position.PrimaryAt = info.CreatedAt.UTC()
	}
	if sortKey == ListSortCreated {
		position.PrimaryAt = info.CreatedAt.UTC()
	}
	if sortKey == ListSortLastActivity || sortKey == ListSortPinned {
		position.SecondaryAt = info.UpdatedAt.UTC()
		position.PrimaryAt = catalogLastActivity(info)
	}
	if sortKey == ListSortAttention {
		position.AttentionRank = sessionCatalogAttentionRank(info)
		if attention := info.Attention; attention != nil && attention.AttentionChangedAt != nil &&
			!attention.AttentionChangedAt.IsZero() {
			position.PrimaryAt = attention.AttentionChangedAt.UTC()
		}
		position.SecondaryAt = info.UpdatedAt.UTC()
	}
	if sortKey == ListSortPinned && info.PinScope != nil {
		position.PinPosition = new(info.PinScope.Position)
		position.PinRootID = strings.TrimSpace(info.PinScope.RootID)
	}
	if sortKey == ListSortNavigator {
		band := 3
		badge := sessionCatalogBadge(info)
		switch ClassForBadge(badge) {
		case AttentionNeedsYou:
			band = 0
		case AttentionFinished:
			band = 1
		default:
			if badge == BadgeRunning {
				band = 2
			}
		}
		position.NavigatorBand = &band
		if attention := info.Attention; attention != nil && attention.AttentionChangedAt != nil {
			position.PrimaryAt = attention.AttentionChangedAt.UTC()
		}
	}
	return position
}

// A wake alone does not represent work. Only a report can advance the session activity key.
func catalogLastActivity(info *store.SessionInfo) time.Time {
	at := info.UpdatedAt
	if l := info.Liveness; l != nil && l.LastUpdateAt != nil && !l.LastUpdateAt.IsZero() {
		at = *l.LastUpdateAt
	}
	if s := info.CatalogInstance; s != nil && s.ReportAt != nil && s.ReportAt.After(at) {
		at = *s.ReportAt
	}
	return at.UTC()
}

// Sorting borrows the badge inputs without cloning the row's lineage, policy or runtime options.
func sessionCatalogBadge(row *store.SessionInfo) Badge {
	info := Info{
		CatalogInstance:        row.CatalogInstance,
		State:                  State(strings.TrimSpace(row.State)),
		StopVerificationFailed: row.StopVerificationFailed,
		Failure:                row.Failure,
		Liveness:               row.Liveness,
		RuntimeRecovery:        row.RuntimeRecoveryValue(),
	}
	if attention := row.Attention; attention != nil {
		info.BlockerState = attention.BlockerState
		info.PendingCredentialCount = attention.PendingCredentialCount
		info.PendingPermissionCount = attention.PendingPermissionCount
		info.PendingClarifyCount = attention.PendingClarifyCount
		info.EndedEarlyTurnID = attention.EndedEarlyTurnID
		info.LaterReturnedAt = attention.LaterReturnedAt
		info.FailureSeenAt = attention.FailureSeenAt
		info.LastSettledRevision = attention.LastSettledRevision
		info.LastSeenRevision = attention.LastSeenRevision
	}
	return BadgeForInfo(&info)
}

func sessionCatalogAttentionRank(info *store.SessionInfo) store.SessionCatalogAttentionRank {
	switch ClassForBadge(sessionCatalogBadge(info)) {
	case AttentionNeedsYou:
		return store.SessionCatalogAttentionRankNeedsYou
	case AttentionFinished:
		return store.SessionCatalogAttentionRankFinished
	default:
		return store.SessionCatalogAttentionRankNone
	}
}

// compareSessionCatalogKeyedPosition orders the sorts with a dedicated key: manual and pinned.
func compareSessionCatalogKeyedPosition(left, right store.SessionCatalogPosition) (int, bool) {
	if left.ManualFolderRank != nil && right.ManualFolderRank != nil &&
		left.ManualPosition != nil && right.ManualPosition != nil {
		return compareSessionCatalogManualPosition(left, right), true
	}
	if left.PinPosition != nil && right.PinPosition != nil {
		return compareSessionCatalogPinnedPosition(left, right), true
	}
	return 0, false
}

func compareSessionCatalogPosition(left store.SessionCatalogPosition, right store.SessionCatalogPosition) int {
	if order, keyed := compareSessionCatalogKeyedPosition(left, right); keyed {
		return order
	}
	if left.Name != nil && right.Name != nil {
		if order := strings.Compare(*left.Name, *right.Name); order != 0 {
			return order
		}
	}
	if left.NavigatorBand != nil && right.NavigatorBand != nil {
		if *left.NavigatorBand != *right.NavigatorBand {
			return *left.NavigatorBand - *right.NavigatorBand
		}
		if !left.PrimaryAt.Equal(right.PrimaryAt) {
			if left.PrimaryAt.After(right.PrimaryAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(left.ID, right.ID)
	}
	if left.AttentionRank != right.AttentionRank {
		return int(left.AttentionRank - right.AttentionRank)
	}
	if !left.PrimaryAt.Equal(right.PrimaryAt) {
		if left.PrimaryAt.After(right.PrimaryAt) {
			return -1
		}
		return 1
	}
	if !left.SecondaryAt.Equal(right.SecondaryAt) {
		if left.SecondaryAt.After(right.SecondaryAt) {
			return -1
		}
		return 1
	}
	if !left.CreatedAt.Equal(right.CreatedAt) {
		if left.CreatedAt.After(right.CreatedAt) {
			return -1
		}
		return 1
	}
	return compareStringsDescending(left.ID, right.ID)
}

func compareStringsDescending(left string, right string) int {
	return strings.Compare(strings.TrimSpace(right), strings.TrimSpace(left))
}
