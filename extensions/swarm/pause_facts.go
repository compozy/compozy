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

const pausedWordKey = "swarm_paused"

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
	limitUnknown  bool // A failed usage read cannot tell if the use is below the limit.
}

// pauseState has all that the panel shows about a pause, so its parts do not disagree.
type pauseState struct {
	Code    string
	Word    string // The catalog key of the state word.
	Text    string // The catalog key of the sentence.
	Actions []recoveryAction
}

// currentPause checks the facts in the order of reopenSwarm, so "Resume" shows only where resume succeeds.
func currentPause(f pauseFacts) pauseState {
	switch {
	case f.closing:
		return pauseState{pauseClosing, "swarm_finishing", "swarm_pause_closing",
			[]recoveryAction{recoverCloseAgain}}
	case f.leadArchived:
		return pauseState{pauseLeadArchived, "swarm_paused_archived", "swarm_pause_lead_archived",
			[]recoveryAction{recoverUnarchive, recoverClose}}
	case !f.leadAvailable:
		return pauseState{pauseLeadUnavailable, "swarm_paused_unavailable", "swarm_pause_lead_unavailable",
			[]recoveryAction{recoverClose}}
	case f.storedCause == agentDailyLimit || f.storedCause == agentDailyRecovery:
		return pauseState{agentDailyLimit, pausedWordKey, "swarm_pause_daily_budget", nil}
	case f.limitReached:
		return pauseState{pauseLimit, "swarm_paused_spend", "swarm_pause_limit", []recoveryAction{recoverRaiseLimit}}
	case f.limitUnknown:
		return pauseState{pauseReady, pausedWordKey, "swarm_pause_usage_unknown", nil}
	}
	word, text := pausedWordKey, "swarm_pause_manual"
	switch f.storedCause {
	case pauseOperatorStopped:
		word, text = "swarm_paused_stopped", "swarm_pause_lead_stopped"
	case pauseStopped:
		text = "swarm_pause_stopped"
	}
	return pauseState{pauseReady, word, text, []recoveryAction{recoverResume}}
}

// leadPresence is the state of the lead session in the host catalog.
type leadPresence struct {
	archived  bool
	available bool
}

func (r *statusResult) applyLeadPresence(catalog map[string]contracts.AnnotatedSessionSummary) {
	if catalog == nil {
		return
	}
	lead := catalog[r.LeadSessionID]
	r.lead = &leadPresence{archived: lead.Archived, available: isSwarmLead(r.SwarmID, lead.Annotation)}
}

// currentPause reads the limit and the use when a caller asks, because the use arrives after the catalog.
// Without a catalog, the stored cause is the only fact about the lead.
func (r *statusResult) currentPause() pauseState {
	lead := r.lead
	if lead == nil {
		lead = &leadPresence{
			archived: r.PauseCause == leadArchivedCause, available: r.PauseCause != leadUnavailableCause,
		}
	}
	limited := r.Limits.SpendTokens != nil
	return currentPause(pauseFacts{
		storedCause:   r.PauseCause,
		closing:       r.finalSummary != "",
		leadArchived:  lead.archived,
		leadAvailable: lead.available,
		limitReached:  limited && r.Usage.TotalTokens >= *r.Limits.SpendTokens,
		limitUnknown:  limited && r.usageUnknown,
	})
}
