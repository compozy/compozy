package swarm

import "github.com/compozy/compozy/sdk/go/contracts"

// Codes of the current reason that a paused swarm does not run.
const (
	pauseClosing         = "closing"
	pauseLeadArchived    = "lead_archived"
	pauseLeadUnavailable = "lead_unavailable"
	pauseLimit           = "limit"
	pauseReady           = "paused"
)

type recoveryAction string

const (
	recoverCloseAgain recoveryAction = "close_again"
	recoverUnarchive  recoveryAction = "unarchive_lead"
	recoverClose      recoveryAction = "close"
	recoverRaiseLimit recoveryAction = "raise_limit"
	recoverResume     recoveryAction = "resume"
)

type pauseFacts struct {
	storedCause   string
	closing       bool
	leadArchived  bool
	leadAvailable bool
	limitReached  bool
}

type pauseState struct {
	Code    string
	Text    string // The catalog key of the sentence.
	Actions []recoveryAction
}

// currentPause checks the facts in the order of reopenSwarm, so "Resume" shows only where resume succeeds.
func currentPause(f pauseFacts) pauseState {
	switch {
	case f.closing:
		return pauseState{pauseClosing, "swarm_pause_closing", []recoveryAction{recoverCloseAgain}}
	case f.leadArchived:
		return pauseState{pauseLeadArchived, "swarm_pause_lead_archived",
			[]recoveryAction{recoverUnarchive, recoverClose}}
	case !f.leadAvailable:
		return pauseState{pauseLeadUnavailable, "swarm_pause_lead_unavailable", []recoveryAction{recoverClose}}
	case f.limitReached:
		return pauseState{pauseLimit, "swarm_pause_limit", []recoveryAction{recoverRaiseLimit}}
	}
	text := "swarm_pause_manual"
	switch f.storedCause {
	case pauseOperatorStopped:
		text = "swarm_pause_lead_stopped"
	case "stop":
		text = "swarm_pause_stopped"
	}
	return pauseState{pauseReady, text, []recoveryAction{recoverResume}}
}

func (r *statusResult) pauseFacts(catalog map[string]contracts.AnnotatedSessionSummary) pauseFacts {
	lead := catalog[r.LeadSessionID]
	return pauseFacts{
		storedCause:   r.PauseCause,
		closing:       r.finalSummary != "",
		leadArchived:  lead.Archived,
		leadAvailable: isSwarmLead(r.SwarmID, lead.Annotation),
		limitReached:  r.Limits.SpendTokens != nil && r.Usage.TotalTokens >= *r.Limits.SpendTokens,
	}
}
