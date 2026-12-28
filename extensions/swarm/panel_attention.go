package swarm

import (
	"github.com/compozy/compozy/sdk/go/contracts"
)

// swarmAttention has everything that waits for the operator. The host draws the session requests.
type swarmAttention struct {
	count    int
	sessions []string
	rows     []contracts.PanelRow
}

func operatorAttention(r *statusResult) swarmAttention {
	var a swarmAttention
	if r.State == stateFinished {
		return a
	}
	for i := range r.Members {
		m := &r.Members[i]
		if m.State == stateLive && m.SessionID != "" && m.pending > 0 && !m.attentionAcknowledged {
			a.sessions = append(a.sessions, m.SessionID)
			a.count += m.pending
		}
	}
	a.rows = needRows(r)
	a.count += len(a.rows)
	return a
}
