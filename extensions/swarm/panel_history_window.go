package swarm

import "github.com/compozy/compozy/sdk/go/contracts"

const (
	activityWindowSize = 40
	progressWindowSize = 24
	graphWindowSize    = 128
)

// Window numbers are one-based positions in the block's chronological order.
// A zero first position follows the latest page.
func historyWindow(total int64, requested contracts.PanelRange, size int64) *contracts.PanelWindow {
	if total == 0 {
		return nil
	}
	if requested.From == 0 {
		requested = contracts.PanelRange{From: max(1, total-size+1), To: total}
	}
	first := min(requested.From, total)
	last := min(requested.To, total)
	return &contracts.PanelWindow{
		First: first, Last: first + min(size-1, last-first), Total: total, HasEarlier: first > 1,
	}
}
