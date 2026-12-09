package observe

import "time"

const (
	freshnessStatusCurrent = "current"
	freshnessStatusEmpty   = "empty"
	freshnessStatusStale   = "stale"
)

// OverviewFreshness exposes the recency and stale-warning state of an overview snapshot.
type OverviewFreshness struct {
	ObservedAt       time.Time `json:"observed_at"`
	LatestActivityAt time.Time `json:"latest_activity_at"`
	AgeMilli         int64     `json:"age_ms"`
	StaleAfterMilli  int64     `json:"stale_after_ms"`
	HasLiveWork      bool      `json:"has_live_work"`
	Status           string    `json:"status"`
	Stale            bool      `json:"stale"`
}

// classifyOverviewFreshness derives the overview freshness status using one
// shared empty/stale rule.
func classifyOverviewFreshness(
	latest time.Time,
	hasLiveWork bool,
	age, staleAfter time.Duration,
) (status string, stale bool) {
	switch {
	case latest.IsZero():
		return freshnessStatusEmpty, false
	case hasLiveWork && staleAfter > 0 && age > staleAfter:
		return freshnessStatusStale, true
	default:
		return freshnessStatusCurrent, false
	}
}
