package fileutil

import "time"

const (
	// changeTimeMargin covers the clock tick of a local file system. A second write in the same tick
	// gives the same change time. A network file system takes the change time from the clock of its
	// server. The margin does not cover a server clock that is behind the local clock by more than
	// the margin, so a rewrite of the same size in that time can stay undetected.
	changeTimeMargin = 100 * time.Millisecond
	// coarseChangeTimeMargin covers file systems that store whole or even seconds only.
	coarseChangeTimeMargin = 2 * time.Second
)

// SettledBefore reports whether every write after taken gives the file a new change time. A platform
// without a change time gives the zero time, which never settles.
func SettledBefore(changed, taken time.Time) bool {
	margin := changeTimeMargin
	if changed.Nanosecond() == 0 {
		margin = coarseChangeTimeMargin
	}
	return !changed.IsZero() && changed.Add(margin).Before(taken)
}
