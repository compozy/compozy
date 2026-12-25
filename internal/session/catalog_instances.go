package session

import (
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func applyCatalogInstances(rows []store.SessionInfo, signals store.SessionInstanceSignals) {
	if len(signals) == 0 {
		return
	}
	for i := range rows {
		row := &rows[i]
		if row.InstanceID != "" {
			row.CatalogInstance = signals.Match(row.ID, row.InstanceID, row.ProfileID, row.WorkspaceID, row.AgentName)
		}
	}
}

func overlayCatalogInstance(info *Info, signals store.SessionInstanceSignals) {
	if info == nil || len(signals) == 0 {
		return
	}
	signal := signals.Match(info.ID, info.InstanceID, info.ProfileID, info.WorkspaceID, info.AgentName)
	if signal == nil {
		return
	}
	info.InstanceID = signal.InstanceID
	info.CatalogInstance = signal
	info.BoardColumn = catalogInstanceColumn(info)
	// Preserve a live prompt even if the first activity event has not arrived yet.
	signal.Column = string(info.BoardColumn)
}

func catalogInstanceColumn(info *Info) BoardColumn {
	if info.CatalogInstance == nil {
		return ""
	}
	column := BoardColumn(info.CatalogInstance.Column)
	if column != BoardNeedsYou && (info.Prompting || info.Liveness != nil &&
		info.Liveness.Activity != nil && strings.TrimSpace(info.Liveness.Activity.TurnID) != "") {
		return BoardWorking
	}
	return column
}

func catalogInstanceBadge(info *Info) Badge {
	switch catalogInstanceColumn(info) {
	case BoardNeedsYou:
		return BadgeNeedsAttention
	case BoardWorking:
		return BadgeRunning
	case BoardWaiting:
		return BadgeWaiting
	default:
		return BadgeIdle
	}
}
