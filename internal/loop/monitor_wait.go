package loop

import (
	"encoding/json"
	"fmt"
	"time"
)

// ParkedMonitorWait is one monitor-backed wait rebuilt after boot. The rendered
// monitor spec persists with the wait, so re-arming needs no definition replay.
type ParkedMonitorWait struct {
	WorkspaceID      string
	ProfileID        string
	LoopRunID        string
	LoopName         string
	Generation       int
	NodeID           string
	ItemIndex        int
	IssuedEpoch      int64
	Spec             json.RawMessage
	NextEscalationAt *time.Time
	CreatedAt        time.Time
}

// MonitorWaitIdentity returns the stable provenance identity of one watcher.
func (w ParkedMonitorWait) MonitorWaitIdentity() string {
	return fmt.Sprintf(
		"%s/%d/%s/%d/%d",
		w.LoopRunID, w.Generation, w.NodeID, w.ItemIndex, w.IssuedEpoch,
	)
}
