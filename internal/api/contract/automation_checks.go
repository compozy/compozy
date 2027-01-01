package contract

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"time"

	automationpkg "github.com/compozy/compozy/internal/automation"
)

type AutomationPrecheckResponse struct {
	Result      string `json:"result"`
	Checked     string `json:"checked"`
	ChangeCount int    `json:"change_count"`
}

type AutomationTriggerTemplate struct {
	ID        string         `json:"id"`
	Source    string         `json:"source"`
	Needs     string         `json:"needs"`
	Fields    []string       `json:"fields"`
	Operators []string       `json:"operators"`
	Sample    jsontext.Value `json:"sample"`
}

type AutomationTriggerTemplatesResponse struct {
	Templates []AutomationTriggerTemplate `json:"templates"`
}

type AutomationDiscardedEvent struct {
	ID          string    `json:"id"`
	JobID       string    `json:"job_id,omitempty"`
	TriggerID   string    `json:"trigger_id,omitempty"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	RuleIndex   int       `json:"rule_index"`
	FailedRule  string    `json:"failed_rule"`
	ReplayRunID string    `json:"replay_run_id,omitempty"`
	At          time.Time `json:"at"`
}

type AutomationDiscardedEventsResponse struct {
	Events []AutomationDiscardedEvent `json:"events"`
}

func AutomationPrecheckPayload(result automationpkg.PrecheckTestResult) AutomationPrecheckResponse {
	return AutomationPrecheckResponse{Result: result.Result, Checked: result.Checked, ChangeCount: result.ChangeCount}
}

func AutomationTemplatePayloads(templates []automationpkg.TriggerTemplate) AutomationTriggerTemplatesResponse {
	out := make([]AutomationTriggerTemplate, len(templates))
	for i, item := range templates {
		out[i] = AutomationTriggerTemplate{
			ID:        item.ID,
			Source:    item.Source,
			Needs:     item.Needs,
			Fields:    item.Fields,
			Operators: item.Operators,
			Sample:    item.Sample,
		}
	}
	return AutomationTriggerTemplatesResponse{Templates: out}
}

// Keep replay bodies, source routing and delivery identifiers inside the daemon.
func AutomationDiscardedPayloads(events []automationpkg.DiscardedEvent) AutomationDiscardedEventsResponse {
	out := make([]AutomationDiscardedEvent, len(events))
	for i := range events {
		item := &events[i]
		out[i] = AutomationDiscardedEvent{
			ID: item.ID, JobID: item.JobID, TriggerID: item.TriggerID, Title: item.Title, Summary: item.Summary,
			RuleIndex: item.RuleIndex, FailedRule: item.FailedRule, ReplayRunID: item.ReplayRunID, At: item.At,
		}
	}
	return AutomationDiscardedEventsResponse{Events: out}
}

// Saving new arguments or a new URL also changes what the operator approved.
func PrecheckNeedsOperator(check *automationpkg.Precheck) bool {
	if check == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(check.Kind)) {
	case "script", "mcp":
		return true
	case "http":
		var args map[string]jsontext.Value
		if len(check.With) > 0 && json.Unmarshal(check.With, &args) != nil {
			return true
		}
		for key := range args {
			if strings.EqualFold(key, "vault_ref") {
				return true
			}
		}
	}
	return false
}
