package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

const (
	doctorCasesID      = "runtime.cases"
	doctorMovePhaseKey = "phase"
)

// doctorCaseFacts is the evidence of the case ledger item.
type doctorCaseFacts struct {
	BackfillComplete *bool `json:"backfill_complete"`
	RepairPending    int64 `json:"repair_pending"`
	Unrecoverable    int64 `json:"unrecoverable"`
	KeyConflicts     int64 `json:"key_conflicts"`
	SourceWarnings   []struct {
		Code    string `json:"code"`
		Profile string `json:"profile"`
		Agent   string `json:"agent"`
		Source  string `json:"source"`
	} `json:"source_warnings"`
}

// humanDoctorText gives the title and the message of an item for a person. The daemon writes both in English,
// so the case ledger is written again from its evidence. Without that evidence the daemon text stays.
func humanDoctorText(item *contract.DiagnosticItem) (title, message string) {
	if item.Code == contract.CodeAgentMoveUnfinished || item.ID == "runtime.agent_moves" {
		title = humanLabel(item.Title)
		if phase, ok := item.Evidence[doctorMovePhaseKey].(string); ok && phase != "" {
			title += " (" + phase + ")"
		}
		return title, humanLabel(item.Message)
	}
	if strings.HasPrefix(item.ID, "runtime.credentials.") {
		return item.Title, humanLabel(item.Message)
	}
	if strings.HasPrefix(item.ID, "runtime.action_review.") ||
		strings.HasPrefix(item.ID, "runtime.background.") ||
		strings.HasPrefix(item.ID, "runtime.uncertain_operations.") ||
		strings.HasPrefix(item.ID, "runtime.follow_up_sources.") ||
		strings.HasPrefix(item.ID, "runtime.memory_index.") {
		title = humanLabel(item.Title)
		if id, ok := item.Evidence["instance_id"].(string); ok && id != "" {
			title += " (" + id + ")"
		}
		return title, humanLabel(item.Message)
	}
	if item.Code == contract.CodeNativeAppPermission || item.Code == contract.CodeAutomationPrecheckFailed ||
		item.ID == "runtime.checkpoints" || item.ID == "runtime.monthly_budget" {
		return humanLabel(item.Title), humanLabel(item.Message)
	}
	if item.ID != doctorCasesID {
		return item.Title, item.Message
	}
	return humanCaseLedgerText(item)
}

func humanCaseLedgerText(item *contract.DiagnosticItem) (title, message string) {
	raw, err := json.Marshal(item.Evidence)
	if err != nil {
		return humanLabel(item.Title), item.Message
	}
	var facts doctorCaseFacts
	if err := json.Unmarshal(raw, &facts); err != nil || facts.BackfillComplete == nil {
		return humanLabel(item.Title), item.Message
	}
	backfill := "The history of old cases is still loading."
	if *facts.BackfillComplete {
		backfill = "The history of old cases is complete."
	}
	parts := []string{
		humanLabel(backfill),
		fmt.Sprintf(humanLabel("Cases that wait for repair: %d."), facts.RepairPending),
		fmt.Sprintf(humanLabel("Cases with a record that cannot be recovered: %d."), facts.Unrecoverable),
		fmt.Sprintf(humanLabel("Cases with a recorded key conflict: %d."), facts.KeyConflicts),
	}
	for _, group := range []struct{ code, text string }{
		{"case_key_invalid", "Sources that send an invalid case_key: %s."},
		{"case_key_conflict", "Sources that send a conflicting case_key: %s."},
	} {
		var names []string
		for _, warning := range facts.SourceWarnings {
			if warning.Code == group.code {
				names = append(names, fmt.Sprintf(
					humanLabel("%s/%s (profile %s)"), warning.Agent, warning.Source, warning.Profile,
				))
			}
		}
		if len(names) > 0 {
			parts = append(parts, fmt.Sprintf(humanLabel(group.text), strings.Join(names, ", ")))
		}
	}
	return humanLabel(item.Title), strings.Join(parts, " ")
}
