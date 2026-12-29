package sessionrows

import (
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const (
	badgeStopped        = "stopped"
	badgeRunning        = "running"
	badgeIdle           = "idle"
	badgeDone           = "done"
	badgeNeedsAttention = "needs-attention"
)

func needsYou(badge string) bool {
	switch badge {
	case badgeNeedsAttention, "waiting-for-auth", "waiting-for-input", "failed":
		return true
	default:
		return false
	}
}

func (m *matcher) signal(row *store.SessionCatalogRow) (store.SessionInstanceSignal, bool) {
	signal, ok := m.query.InstanceSignals[row.ID]
	if !ok || row.InstanceID == "" || signal.InstanceID != row.InstanceID ||
		signal.ProfileID != row.ProfileID || signal.WorkspaceID != row.WorkspaceID || signal.AgentName != row.AgentName {
		return store.SessionInstanceSignal{}, false
	}
	if signal.Column != store.SessionBoardNeedsYou && row.Liveness != nil &&
		row.Liveness.Activity != nil && strings.Trim(row.Liveness.Activity.TurnID, " ") != "" {
		signal.Column = store.SessionBoardWorking
	}
	return signal, true
}

func (m *matcher) badge(row *store.SessionCatalogRow) string {
	if len(m.query.InstanceSignals) == 0 {
		return row.Badge
	}
	signal, _ := m.signal(row)
	switch signal.Column {
	case store.SessionBoardNeedsYou:
		return badgeNeedsAttention
	case store.SessionBoardWorking:
		return badgeRunning
	case store.SessionBoardWaiting:
		return "waiting"
	case store.SessionBoardDone:
		return badgeIdle
	default:
		return row.Badge
	}
}

func (m *matcher) column(row *store.SessionCatalogRow) string {
	if len(m.query.InstanceSignals) != 0 {
		if signal, ok := m.signal(row); ok {
			return signal.Column
		}
	}
	if needsYou(row.Badge) {
		return store.SessionBoardNeedsYou
	}
	switch row.Badge {
	case badgeRunning, "hung", "unhealthy":
		return store.SessionBoardWorking
	case "waiting":
		return store.SessionBoardWaiting
	}
	repo, ok := m.query.RepositoryKeys[row.WorkspaceID]
	if !ok {
		return store.SessionBoardDone
	}
	open := row.Branch != "" && slices.Contains(row.OpenPRRepos, repo) &&
		!slices.Contains(m.query.DefaultBranches[row.WorkspaceID], row.Branch)
	settled := row.Badge == badgeIdle || row.Badge == badgeDone
	linked := (settled || row.Badge == badgeStopped) && slices.Contains(row.OpenLinkRepos, repo)
	if !open && !linked {
		return store.SessionBoardDone
	}
	if settled && row.PendingInput {
		return store.SessionBoardWorking
	}
	return store.SessionBoardInReview
}
