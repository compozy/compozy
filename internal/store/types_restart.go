package store

import "time"

type DaemonRestart struct {
	ID, Kind, Cause                           string
	FromVersion, ToVersion                    string
	StoppedAt, ReadyAt, SettledAt, LastSeenAt time.Time
	LiveTerminals                             int
}

type DaemonRestartItem struct {
	RestartID, Kind, ItemID           string
	SessionID, WorkspaceID, ProfileID string
	Outcome, Reason                   string
	UpdatedAt                         time.Time
}

type RestartCounts struct {
	Continued  int64 `json:"continued"`
	Relaunched int64 `json:"relaunched"`
	Reopened   int64 `json:"reopened"`
	Ended      int64 `json:"ended"`
	NeedsYou   int64 `json:"needs_you"`
	Pending    int64 `json:"pending"`
}
