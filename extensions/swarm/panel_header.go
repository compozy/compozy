package swarm

import (
	"encoding/json"
	"log/slog"
	"slices"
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
	panelCollectionPrepend = "prepend"
	panelText              = "text"
)

func readOnlyPanelText(locale panelLanguage) string {
	return locale.text("swarm_read_only_notice")
}

func panelHeader(r *statusResult, count int, history []contracts.PanelFilter) contracts.PanelBlock {
	subtitle := r.ObjectiveLine
	if subtitle == "" && r.Objective != nil {
		subtitle = *r.Objective
	}
	header := contracts.PanelBlock{
		ID: r.SwarmID, Title: r.Title, Subtitle: subtitle, Filters: history,
		State: panelSwarmState(r),
		Metrics: []contracts.PanelMetric{
			panelMetric(
				r.locale.text("swarm_needs_you"),
				count,
			),
			panelMetric(r.locale.text("swarm_working"), r.Counts.Working),
			panelMetric(
				r.locale.text("swarm_standing_by"),
				r.Counts.StandingBy,
			),
			panelMetric(r.locale.text("swarm_finished"), r.Assignments.Finished),
		},
	}
	activity := r.lastMessageAt
	for _, member := range r.Members {
		if panelTime(member.LastTurnAt).After(panelTime(activity)) {
			activity = member.LastTurnAt
		}
	}
	header.Blocks = []contracts.PanelBlock{panelUsage(r), panel.Text(contracts.PanelBlock{
		Spans: []contracts.PanelSpan{
			{Type: panelText, Text: r.locale.text("swarm_last_activity")},
			{Type: "time", Text: firstNonempty(activity, r.createdAt)},
		},
	})}
	if issues := r.Wakes.Lost + r.Wakes.Refused; issues > 0 {
		header.Blocks = append(header.Blocks, panel.Text(contracts.PanelBlock{
			ID: "wake-delivery",
			Spans: []contracts.PanelSpan{
				{Type: panelSpanTab, ID: "messages", Text: wakeDeliveryLabel(issues, r.locale)},
			},
			Hint: r.locale.format(
				"swarm_delivery_issues",
				map[string]any{"lost": r.Wakes.Lost, "refused": r.Wakes.Refused},
			),
		}))
	}
	if r.State == stateFinished {
		header.Metrics = append(
			header.Metrics,
			panelMetric(r.locale.text("swarm_assignments"), r.Assignments.Total),
		)
		header.Subtitle = firstNonempty(r.finalSummary, header.Subtitle)
		return panel.Header(header)
	}
	header.Text = stateSentence(r, count)
	withPanelControls(&header, r)
	return panel.Header(header)
}

func panelSwarmState(r *statusResult) *contracts.PanelState {
	switch {
	case r.ReadOnly:
		return &contracts.PanelState{Word: r.locale.text("swarm_read_only"), Tone: panelToneAttention}
	case r.State == stateFinished:
		return &contracts.PanelState{Word: r.locale.text("swarm_finished"), Tone: "success"}
	case r.State == statePaused:
		word := r.locale.text("swarm_paused")
		switch r.PauseCause {
		case spendLimitCause:
			word = r.locale.text("swarm_paused_spend")
		case pauseOperatorStopped:
			word = r.locale.text("swarm_paused_stopped")
		case leadArchivedCause:
			word = r.locale.text("swarm_paused_archived")
		case leadUnavailableCause:
			word = r.locale.text("swarm_paused_unavailable")
		case "finish":
			word = r.locale.text("swarm_finishing")
		}
		return &contracts.PanelState{Word: word, Tone: "idle"}
	case r.Stalled:
		return &contracts.PanelState{Word: r.locale.text("swarm_stalled"), Tone: panelToneAttention}
	default:
		return &contracts.PanelState{Word: r.locale.text("swarm_working"), Tone: panelToneNeutral}
	}
}

func panelUsage(r *statusResult) contracts.PanelBlock {
	label := r.locale.tokens(r.Usage.TotalTokens)
	if r.Limits.SpendTokens != nil {
		label = r.locale.format(
			"swarm_limited_tokens",
			map[string]any{"used": r.Usage.TotalTokens, "limit": *r.Limits.SpendTokens},
		)
	}
	if r.Usage.costCurrency != "" {
		label += " · " + r.Usage.costCurrency + " " + panel.FormatCost(string(r.locale), r.Usage.cost)
		if r.Usage.costEstimate {
			label += r.locale.text("swarm_estimated")
		}
	}
	if !r.Usage.Complete {
		label += r.locale.text("swarm_partial")
	}
	if r.Limits.SpendTokens == nil {
		return panel.Text(contracts.PanelBlock{Text: label})
	}
	used := min(r.Usage.TotalTokens, *r.Limits.SpendTokens)
	return panel.Progress(contracts.PanelBlock{
		Label: label,
		Total: float64(*r.Limits.SpendTokens),
		Segments: []contracts.PanelSegment{
			{Value: float64(used), Tone: panelToneNeutral, Label: r.locale.text("swarm_used")},
		},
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

func wakeDeliveryLabel(count int, locale panelLanguage) string {
	if count == 1 {
		return locale.text("swarm_wake_issue")
	}
	return locale.format("swarm_wake_issues", map[string]any{paramCount: count})
}

func withPanelControls(header *contracts.PanelBlock, r *statusResult) {
	if r.ReadOnly {
		header.Subtitle = readOnlyPanelText(r.locale)
		if r.SwarmID != "" && r.State != stateFinished {
			header.Menu = []contracts.PanelAction{stopPanelAction(r)}
		}
		return
	}
	if r.finalSummary != "" {
		stop := stopPanelAction(r)
		stop.Label = r.locale.text("swarm_stop_sessions")
		header.Menu = []contracts.PanelAction{stop}
		return
	}
	switch {
	case r.State != statePaused:
		header.Actions = []contracts.PanelAction{swarmAction(r, "pause", r.locale.text("swarm_pause"))}
	case slices.Contains(r.currentPause().Actions, recoverResume):
		header.Actions = []contracts.PanelAction{swarmAction(r, "resume", r.locale.text("swarm_resume"))}
	}
	header.Menu = []contracts.PanelAction{stopPanelAction(r)}
	header.Blocks = append(header.Blocks, finishPanelForm(r), limitsPanelForm(r))
}

func swarmAction(r *statusResult, tool, label string) contracts.PanelAction {
	return contracts.PanelAction{
		ID: r.SwarmID + "-" + tool, Label: label, Tool: "ext__swarm__" + tool,
		Input: map[string]json.RawMessage{"swarm_id": panelJSON(r.SwarmID)},
	}
}

func stopPanelAction(r *statusResult) contracts.PanelAction {
	action := swarmAction(r, "stop", r.locale.text("swarm_stop"))
	action.Confirm = &contracts.PanelConfirmation{
		Title:       r.locale.text("swarm_stop_title"),
		Body:        r.locale.text("swarm_stop_body"),
		ActionLabel: action.Label,
	}
	return action
}

func finishPanelForm(r *statusResult) contracts.PanelBlock {
	action := swarmAction(r, "finish", r.locale.text("swarm_finish"))
	action.Tone = panelToneDestructive
	action.Fields = []string{fieldSummary}
	action.Confirm = &contracts.PanelConfirmation{
		Title:       r.locale.text("swarm_finish_title"),
		Body:        r.locale.text("swarm_finish_body"),
		ActionLabel: action.Label,
	}
	return panel.Form(contracts.PanelBlock{
		ID:     action.ID,
		Title:  action.Label,
		Tone:   action.Tone,
		Submit: &contracts.PanelSubmit{Action: action},
		Fields: []contracts.PanelField{
			{ID: fieldSummary, Label: r.locale.text("swarm_summary"), Type: panelText, Required: true},
		},
	})
}

func limitsPanelForm(r *statusResult) contracts.PanelBlock {
	const numberField = "number"
	action := swarmAction(r, "limits", r.locale.text("swarm_save_limits"))
	action.Fields = []string{"live_members", fieldSpendTokens, "helpers"}
	fields := []contracts.PanelField{
		{
			ID:      "live_members",
			Label:   r.locale.text("swarm_live_members"),
			Type:    numberField,
			Default: panelJSON(r.Limits.LiveMembers),
		},
		{
			ID:    fieldSpendTokens,
			Label: r.locale.text("swarm_spend_limit"),
			Type:  numberField,
		},
		{
			ID:      "helpers",
			Label:   r.locale.text("swarm_allow_helpers"),
			Type:    "toggle",
			Default: panelJSON(r.Limits.Helpers),
		},
	}
	block := contracts.PanelBlock{
		ID:     action.ID,
		Title:  r.locale.text("swarm_limits"),
		Submit: &contracts.PanelSubmit{Action: action},
		Fields: fields,
	}
	if r.Limits.SpendTokens != nil {
		block.Fields[1].Default = panelJSON(*r.Limits.SpendTokens)
		removeLimit := swarmAction(r, "limits", r.locale.text("swarm_remove_spend"))
		removeLimit.ID += "-remove-spend"
		removeLimit.Input[fieldSpendTokens] = panelJSON(nil)
		block.Blocks = []contracts.PanelBlock{panel.Action(contracts.PanelBlock{Action: &removeLimit})}
	}
	return panel.Form(block)
}
