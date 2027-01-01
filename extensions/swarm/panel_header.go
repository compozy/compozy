package swarm

import (
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	panelSpanMention       = "mention"
	panelSpanTab           = "tab"
	panelToneNeutral       = "neutral"
	panelToneDestructive   = "destructive"
	panelToneSuccess       = "success"
	panelToneIdle          = "idle"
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
		State: panelSwarmState(r), StartedAt: r.createdAt, EndedAt: r.finishedAt,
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
			ID: "wake-delivery", Role: roleDelivery,
			Spans: []contracts.PanelSpan{
				{Type: panelSpanTab, ID: "messages", Text: wakeDeliveryLabel(issues, r.locale)},
			},
			Hint: wakeDeliveryHint(r),
		}))
	}
	if r.State == stateFinished {
		header.Metrics = append(
			header.Metrics,
			panelMetric(r.locale.text("swarm_assignments"), r.Assignments.Total),
		)
		header.Subtitle = firstNonempty(feedExcerpt(messageLine(r.finalSummary), 160), header.Subtitle)
		withRunResult(&header, r)
		return panel.Header(header)
	}
	header.Text = stateSentence(r, count)
	withPanelControls(&header, r)
	return panel.Header(header)
}

// panelPartHeader names the swarm of a part. The read of a tab has the result, the links and the other facts.
func panelPartHeader(r *statusResult) contracts.PanelBlock {
	return panel.Header(contracts.PanelBlock{
		ID: r.SwarmID, Title: r.Title, State: panelSwarmState(r), StartedAt: r.createdAt, EndedAt: r.finishedAt,
	})
}

func withRunResult(header *contracts.PanelBlock, r *statusResult) {
	header.Text = r.locale.text("swarm_no_result_sentence")
	if r.Result == nil {
		return
	}
	header.Text = firstNonempty(r.Result.Sentence, header.Text)
	header.Outcome, header.Proof = string(r.Result.Outcome), r.Result.Proof
	for _, link := range r.Result.Links {
		header.Links = append(header.Links, contracts.PanelLink{Label: link.Label, URL: link.URL})
	}
}

func panelSwarmState(r *statusResult) *contracts.PanelState {
	state := &contracts.PanelState{Code: r.State}
	switch {
	case r.ReadOnly:
		state.Code, state.Word, state.Tone = stateReadOnly, r.locale.text("swarm_read_only"), panelToneAttention
	case r.State == stateFinished:
		state.Word, state.Tone = r.locale.text(outcomeText(r.Result)), panelToneSuccess
		if r.Result != nil && r.Result.Outcome == outcomeCancelled {
			state.Tone = panelToneIdle
		}
	case r.State == statePaused:
		pause := r.currentPause()
		state.Code, state.Word, state.Tone = pause.Code, r.locale.text(pause.Word), panelToneIdle
	case r.Stalled:
		state.Code, state.Word, state.Tone = "stalled", r.locale.text("swarm_stalled"), panelToneAttention
	default:
		state.Word, state.Tone = r.locale.text("swarm_working"), panelToneNeutral
	}
	return state
}

func outcomeText(result *runResult) string {
	if result == nil || result.Outcome == "" {
		return "swarm_finished"
	}
	return "swarm_outcome_" + string(result.Outcome)
}

// panelUsage is not complete while a member has no token report.
func panelUsage(r *statusResult) contracts.PanelBlock {
	label := r.locale.tokens(r.Usage.TotalTokens)
	if r.Limits.SpendTokens != nil {
		label = r.locale.format(
			"swarm_limited_tokens",
			map[string]any{"used": r.Usage.TotalTokens, "limit": *r.Limits.SpendTokens},
		)
	}
	if !r.Usage.Complete {
		label += r.locale.text("swarm_partial")
	}
	if r.Limits.SpendTokens == nil {
		return panel.Text(contracts.PanelBlock{Role: roleUsage, Text: label, Complete: new(r.Usage.Complete)})
	}
	used := min(r.Usage.TotalTokens, *r.Limits.SpendTokens)
	return panel.Progress(contracts.PanelBlock{
		Role:     roleUsage,
		Label:    label,
		Complete: new(r.Usage.Complete),
		Total:    float64(*r.Limits.SpendTokens),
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

// wakeDeliveryHint names only the problems that exist.
func wakeDeliveryHint(r *statusResult) string {
	var parts []string
	for _, part := range []struct {
		key   string
		count int
	}{{"swarm_delivery_refused", r.Wakes.Refused}, {"swarm_delivery_lost", r.Wakes.Lost}} {
		switch part.count {
		case 0:
		case 1:
			parts = append(parts, r.locale.text(part.key+"_one"))
		default:
			parts = append(parts, r.locale.format(part.key+"_many", map[string]any{paramCount: part.count}))
		}
	}
	return r.locale.format("swarm_delivery_issues", map[string]any{"parts": strings.Join(parts, " · ")})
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
	header.Menu = []contracts.PanelAction{stopPanelAction(r), finishPanelAction(r)}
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

// finishPanelAction needs no text. The extension writes the summary and derives the outcome.
func finishPanelAction(r *statusResult) contracts.PanelAction {
	action := swarmAction(r, "finish", r.locale.text("swarm_finish"))
	action.Tone = panelToneDestructive
	action.Input[fieldDeriveOutcome] = panelJSON(true)
	action.Confirm = &contracts.PanelConfirmation{
		Title:       r.locale.text("swarm_finish_title"),
		Body:        r.locale.text("swarm_finish_body"),
		ActionLabel: action.Label,
	}
	return action
}

func limitsPanelForm(r *statusResult) contracts.PanelBlock {
	const numberField = "number"
	action := swarmAction(r, "limits", r.locale.text("swarm_save_limits"))
	action.Fields = []string{fieldLiveMembers, fieldSpendTokens, fieldHelpers}
	fields := []contracts.PanelField{
		{
			ID:      fieldLiveMembers,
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
			ID:      fieldHelpers,
			Label:   r.locale.text("swarm_allow_helpers"),
			Type:    "toggle",
			Default: panelJSON(r.Limits.Helpers),
		},
	}
	block := contracts.PanelBlock{
		ID:     action.ID,
		Role:   roleLimits,
		Title:  r.locale.text("swarm_limits"),
		Submit: &contracts.PanelSubmit{Action: action},
		Fields: fields,
	}
	if r.instanceLed {
		block.Fields = block.Fields[:1]
		block.Submit.Action.Fields = block.Submit.Action.Fields[:1]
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
