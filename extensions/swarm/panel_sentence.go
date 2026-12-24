package swarm

import "slices"

// stateSentence says in one line how the swarm is. The first match wins. A finished swarm has its result
// instead, and the read-only store is not trusted.
func stateSentence(r *statusResult, pending int) string {
	switch {
	case r.State == stateFinished || r.ReadOnly:
		return ""
	case r.State == statePaused:
		return r.locale.text(r.currentPause().Text)
	case pending == 1:
		return r.locale.text("swarm_one_item_needs_you")
	case pending > 1:
		return r.locale.format("swarm_items_need_you", map[string]any{paramCount: pending})
	}
	if cycle := firstWaitCycle(r.Members); len(cycle) == 2 {
		return r.locale.format("swarm_pair_waits", map[string]any{"first": cycle[0], "second": cycle[1]})
	} else if len(cycle) > 2 {
		return r.locale.format("swarm_cycle_waits", map[string]any{paramCount: len(cycle)})
	}
	var members, open, working bool
	for i := range r.Members {
		m := &r.Members[i]
		if m.State != stateLive && m.State != stateAdding {
			continue
		}
		working = working || m.State == stateAdding || m.Activity == activityWorking || m.Activity == "starting"
		if m.Kind == roleLead {
			continue
		}
		members = true
		open = open || m.Assignment != nil && m.Assignment.State != stateFinished
	}
	switch {
	case open && !working:
		return r.locale.text("swarm_all_stopped")
	case !members && !slices.ContainsFunc(r.Members, wasMember):
		return r.locale.text("swarm_lead_plans")
	default:
		return r.locale.text("swarm_no_attention")
	}
}

func wasMember(m memberSummary) bool {
	return m.Kind != roleLead && m.State != stateAddFailed
}

func firstWaitCycle(members []memberSummary) []string {
	cycles := waitCycles(members)
	for i := range members {
		if cycle := cycles[members[i].Name]; len(cycle) > 0 {
			return cycle
		}
	}
	return nil
}
