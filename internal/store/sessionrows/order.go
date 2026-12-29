package sessionrows

import (
	"cmp"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	sortRecent    = "recent"
	sortCreated   = "created"
	sortName      = "name"
	sortManual    = "manual"
	sortActivity  = "last_activity"
	sortPinned    = "pinned"
	sortAttention = "attention"
	sortNavigator = "navigator"
)

type pageKey struct {
	rank, position              int
	text, id                    string
	primary, secondary, created time.Time
}

func cursorKey(sort string, position *store.SessionCatalogPosition) pageKey {
	key := pageKey{id: strings.TrimSpace(position.ID), created: position.CreatedAt}
	switch sort {
	case sortManual:
		key.rank, key.position = *position.ManualFolderRank, *position.ManualPosition
	case sortName:
		key.text = *position.Name
	case sortPinned:
		key.rank, key.text = *position.PinPosition, position.PinRootID
	case sortNavigator:
		key.rank, key.primary = *position.NavigatorBand, position.PrimaryAt
	case sortAttention:
		key.rank = int(position.AttentionRank)
		key.primary, key.secondary = position.PrimaryAt, position.SecondaryAt
	case sortActivity:
		key.primary, key.secondary = position.PrimaryAt, position.SecondaryAt
	case sortRecent:
		key.primary = position.PrimaryAt
	}
	return key
}

func (m *matcher) key(row *store.SessionCatalogRow) pageKey {
	key := pageKey{id: row.ID, created: row.CreatedAt}
	switch m.query.Sort {
	case sortRecent:
		key.primary = row.UpdatedAt
	case sortManual:
		key.rank, key.position = row.FolderRank, row.Position
	case sortName:
		title := strings.Trim(row.Name, " ")
		if title == "" || title == row.ID || title == strings.Trim(row.AgentName, " ") {
			title = "New session"
		}
		key.text = store.LowerSessionCatalogSearchText(title)
	case sortActivity, sortPinned:
		m.activityKey(row, &key)
	case sortAttention, sortNavigator:
		key.rank = m.rank(row)
		key.primary = row.UpdatedAt
		if a := row.Attention; a != nil && a.AttentionChangedAt != nil {
			key.primary = *a.AttentionChangedAt
		}
		if m.query.Sort == sortAttention {
			key.secondary = row.UpdatedAt
		}
	}
	return key
}

func (m *matcher) activityKey(row *store.SessionCatalogRow, key *pageKey) {
	key.primary, key.secondary = row.UpdatedAt, row.UpdatedAt
	if l := row.Liveness; l != nil && l.LastUpdateAt != nil {
		key.primary = *l.LastUpdateAt
	}
	if m.query.Sort == sortPinned {
		pin := m.s.index.pins[row.ID]
		key.rank, key.text = pin.Position, pin.RootID
		if pin.RootID != row.ID {
			key.position = 1
		}
	} else if signal, ok := m.signal(row); ok && signal.ReportAt != nil && signal.ReportAt.After(key.primary) {
		key.primary = *signal.ReportAt
	}
}

func (m *matcher) rank(row *store.SessionCatalogRow) int {
	badge := row.Badge
	if signal, ok := m.signal(row); ok {
		switch signal.Column {
		case store.SessionBoardNeedsYou:
			badge = badgeNeedsAttention
		case store.SessionBoardWorking:
			badge = badgeRunning
		default:
			badge = badgeIdle
		}
	}
	switch {
	case needsYou(badge):
		return int(store.SessionCatalogAttentionRankNeedsYou)
	case badge == badgeDone:
		return int(store.SessionCatalogAttentionRankFinished)
	case m.query.Sort == sortNavigator && badge != badgeRunning:
		return 3
	default:
		return int(store.SessionCatalogAttentionRankNone)
	}
}

func (m *matcher) compare(a, b *pageKey) int {
	if order := cmp.Compare(a.rank, b.rank); order != 0 {
		return order
	}
	if order := strings.Compare(a.text, b.text); order != 0 {
		return order
	}
	if order := cmp.Compare(a.position, b.position); order != 0 {
		return order
	}
	if order := b.primary.Compare(a.primary); order != 0 {
		return order
	}
	if m.query.Sort == sortNavigator {
		return strings.Compare(a.id, b.id)
	}
	if order := b.secondary.Compare(a.secondary); order != 0 {
		return order
	}
	if order := b.created.Compare(a.created); order != 0 {
		return order
	}
	return strings.Compare(b.id, a.id)
}

func (m *matcher) after(key, anchor *pageKey) bool {
	if m.query.Sort == sortPinned {
		return key.rank > anchor.rank || key.rank == anchor.rank && key.text > anchor.text
	}
	return m.compare(key, anchor) > 0
}
