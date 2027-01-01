package sessionprocess

import (
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

// Markers or a shared process group alone do not prove descent.
func (scan *attributionScan) recordTerminalDescendants(groups map[int]Terminal, at time.Time) {
	if len(groups) == 0 {
		return
	}
	children := make(map[int][]*procutil.ScannedProcess)
	for _, p := range scan.byPID {
		if p.PPID > 1 && p.KernelToken != "" && !p.StartedAt.IsZero() {
			children[p.PPID] = append(children[p.PPID], p)
		}
	}
	seen := make(map[int]bool)
	for _, term := range groups {
		root := scan.byPID[term.PID]
		if !matchesTerminalLeader(term, root) {
			continue
		}
		queue := []*procutil.ScannedProcess{root}
		for len(queue) > 0 {
			p := queue[0]
			queue = queue[1:]
			if seen[p.PID] || p.PID == scan.selfPID || p.KernelToken == "" {
				continue
			}
			seen[p.PID] = true
			id := identity(*p)
			o := scan.next[id]
			if o.Owner.SessionID != "" && o.Owner.SessionID != term.Owner.SessionID {
				continue
			}
			if o.FirstSeen.IsZero() {
				o.FirstSeen = at
				o.Attribution = attributionLineage
			}
			o.Identity, o.Owner, o.PGID, o.KernelToken = id, term.Owner, p.PGID, p.KernelToken
			o.TerminalID, o.TerminalRun = term.ID, term.Run
			scan.next[id] = o
			for _, child := range children[p.PID] {
				if !child.StartedAt.Before(p.StartedAt) {
					queue = append(queue, child)
				}
			}
		}
	}
}

func matchesTerminalLeader(term Terminal, root *procutil.ScannedProcess) bool {
	return term.Run > 0 && root != nil && term.KernelToken != "" && term.KernelToken == root.KernelToken &&
		term.StartedAt.Equal(root.StartedAt)
}
