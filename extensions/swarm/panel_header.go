package swarm

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	panelSpanMention       = "mention"
	panelSpanTab           = "tab"
	panelSpanSession       = "session"
	panelToneNeutral       = "neutral"
	panelToneDestructive   = "destructive"
	panelLabelFinished     = "Finished"
	panelCollectionPrepend = "prepend"
	panelText              = "text"
)

func panelHeader(r statusResult, count int, history []contracts.PanelFilter) contracts.PanelBlock {
	header := contracts.PanelBlock{
		ID: r.SwarmID, Title: r.Title, Subtitle: firstNonempty(r.ObjectiveLine, r.Objective), Filters: history,
		State: panelSwarmState(r),
		Metrics: []contracts.PanelMetric{
			panelMetric("Needs you", count), panelMetric("Working", r.Counts.Working),
			panelMetric("Standing by", r.Counts.StandingBy), panelMetric(panelLabelFinished, r.Assignments.Finished),
		},
	}
	activity := r.lastMessageAt
	for _, member := range r.Members {
		if panelTime(member.lastTurnAt).After(panelTime(activity)) {
			activity = member.lastTurnAt
		}
	}
	header.Blocks = []contracts.PanelBlock{panelUsage(r), panel.Text(contracts.PanelBlock{
		Spans: []contracts.PanelSpan{
			{Type: panelText, Text: "Last activity "},
			{Type: "time", Text: firstNonempty(activity, r.createdAt)},
		},
	})}
	if issues := r.Wakes.Lost + r.Wakes.Refused; issues > 0 {
		header.Blocks = append(header.Blocks, panel.Text(contracts.PanelBlock{
			ID:    "wake-delivery",
			Spans: []contracts.PanelSpan{{Type: panelSpanTab, ID: "messages", Text: wakeDeliveryLabel(issues)}},
			Hint: fmt.Sprintf(
				"%d unconfirmed · %d refused. Messages remain in the feed.",
				r.Wakes.Lost,
				r.Wakes.Refused,
			),
		}))
	}
	if r.State == stateFinished {
		header.Metrics = append(header.Metrics, panelMetric("Assignments", r.Assignments.Total))
		header.Subtitle = firstNonempty(r.finalSummary, header.Subtitle)
		return panel.Header(header)
	}
	withPanelControls(&header, r)
	return panel.Header(header)
}

func panelSwarmState(r statusResult) *contracts.PanelState {
	switch {
	case r.ReadOnly:
		return &contracts.PanelState{Word: "Read-only", Tone: panelToneAttention}
	case r.State == stateFinished:
		return &contracts.PanelState{Word: panelLabelFinished, Tone: "success"}
	case r.State == statePaused:
		word := "Paused"
		switch r.PauseCause {
		case spendLimitCause:
			word = "Paused · Spend limit reached"
		case pauseOperatorStopped:
			word = "Paused · Lead stopped"
		case leadArchivedCause:
			word = "Paused · Lead archived"
		case leadUnavailableCause:
			word = "Paused · Lead unavailable"
		case "finish":
			word = "Finishing"
		}
		return &contracts.PanelState{Word: word, Tone: "idle"}
	case r.Stalled:
		return &contracts.PanelState{Word: "Stalled", Tone: panelToneAttention}
	default:
		return &contracts.PanelState{Word: "Working", Tone: panelToneNeutral}
	}
}

func panelUsage(r statusResult) contracts.PanelBlock {
	label := fmt.Sprintf("%d tokens", r.Usage.TotalTokens)
	if r.Limits.SpendTokens != nil {
		label = fmt.Sprintf("%d of %d tokens", r.Usage.TotalTokens, *r.Limits.SpendTokens)
	}
	if r.Usage.costCurrency != "" {
		label += fmt.Sprintf(" · %s %.2f", r.Usage.costCurrency, r.Usage.cost)
		if r.Usage.costEstimate {
			label += " estimated"
		}
	}
	if !r.Usage.Complete {
		label += " · Partial"
	}
	if r.Limits.SpendTokens == nil {
		return panel.Text(contracts.PanelBlock{Text: label})
	}
	used := min(r.Usage.TotalTokens, *r.Limits.SpendTokens)
	return panel.Progress(contracts.PanelBlock{
		Label: label, Total: float64(*r.Limits.SpendTokens),
		Segments: []contracts.PanelSegment{{Value: float64(used), Tone: panelToneNeutral, Label: "Used"}},
	})
}

func panelMetric(label string, value any) contracts.PanelMetric {
	return contracts.PanelMetric{Label: label, Value: panelJSON(value)}
}

func panelJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		slog.Error("Could not encode swarm panel value", "error", err)
		return nil
	}
	return raw
}

func panelTime(value string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return at
}

func wakeDeliveryLabel(count int) string {
	if count == 1 {
		return "1 wake issue"
	}
	return strconv.Itoa(count) + " wake issues"
}

func withPanelControls(header *contracts.PanelBlock, r statusResult) {
	if r.ReadOnly {
		header.Subtitle = readOnlySwarmNotice
		if r.SwarmID != "" && r.State != stateFinished {
			header.Menu = []contracts.PanelAction{stopPanelAction(r)}
		}
		return
	}
	if r.finalSummary != "" {
		stop := stopPanelAction(r)
		stop.Label = "Stop sessions"
		header.Menu = []contracts.PanelAction{stop}
		return
	}
	toggle := "pause"
	label := "Pause swarm"
	if r.State == statePaused {
		toggle, label = "resume", "Resume swarm"
	}
	if r.PauseCause != spendLimitCause || r.Limits.SpendTokens == nil ||
		r.Usage.TotalTokens < *r.Limits.SpendTokens {
		header.Actions = []contracts.PanelAction{swarmAction(r, toggle, label)}
	}
	header.Menu = []contracts.PanelAction{stopPanelAction(r)}
	header.Blocks = append(header.Blocks, finishPanelForm(r), limitsPanelForm(r))
}

func swarmAction(r statusResult, tool, label string) contracts.PanelAction {
	return contracts.PanelAction{
		ID: r.SwarmID + "-" + tool, Label: label, Tool: "ext__swarm__" + tool,
		Input: map[string]json.RawMessage{"swarm_id": panelJSON(r.SwarmID)},
	}
}

func stopPanelAction(r statusResult) contracts.PanelAction {
	action := swarmAction(r, "stop", "Stop swarm")
	action.Confirm = &contracts.PanelConfirmation{
		Title: "Stop the swarm?", Body: "Every member stops now. The swarm pauses. You can resume it.",
		ActionLabel: action.Label,
	}
	return action
}

func finishPanelForm(r statusResult) contracts.PanelBlock {
	action := swarmAction(r, "finish", "Finish swarm")
	action.Tone = panelToneDestructive
	action.Fields = []string{fieldSummary}
	action.Confirm = &contracts.PanelConfirmation{
		Title: "Finish the swarm?",
		Body: "Every member is retired. Messages and captures stay readable. " +
			"Work that is not landed stays in its working copy.",
		ActionLabel: action.Label,
	}
	return panel.Form(contracts.PanelBlock{
		ID: action.ID, Title: action.Label, Tone: action.Tone, Submit: &contracts.PanelSubmit{Action: action},
		Fields: []contracts.PanelField{{ID: fieldSummary, Label: "Final summary", Type: panelText, Required: true}},
	})
}

func limitsPanelForm(r statusResult) contracts.PanelBlock {
	action := swarmAction(r, "limits", "Save limits")
	action.Fields = []string{"live_members", fieldSpendTokens, "helpers"}
	fields := []contracts.PanelField{
		{ID: "live_members", Label: "Live members (1–64)", Type: "number", Default: panelJSON(r.Limits.LiveMembers)},
		{ID: fieldSpendTokens, Label: "Spend limit (tokens)", Type: "number"},
		{ID: "helpers", Label: "Allow members to add helpers", Type: "toggle", Default: panelJSON(r.Limits.Helpers)},
	}
	block := contracts.PanelBlock{
		ID: action.ID, Title: "Limits", Submit: &contracts.PanelSubmit{Action: action}, Fields: fields,
	}
	if r.Limits.SpendTokens != nil {
		block.Fields[1].Default = panelJSON(*r.Limits.SpendTokens)
		removeLimit := swarmAction(r, "limits", "Remove spend limit")
		removeLimit.ID += "-remove-spend"
		removeLimit.Input[fieldSpendTokens] = panelJSON(nil)
		block.Blocks = []contracts.PanelBlock{panel.Action(contracts.PanelBlock{Action: &removeLimit})}
	}
	return panel.Form(block)
}
