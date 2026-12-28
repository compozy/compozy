package swarm

import (
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	roleNeeds = "needs"
	needsList = "needs"
)

// Codes of the rows that need the operator. A pause uses its own code.
const (
	needQuestion    = "question"
	needStopped     = "member_stopped"
	needUndelivered = "undelivered"
	needQuiet       = "quiet"
	needOther       = "other"
)

func needsBlock(rows []contracts.PanelRow, locale panelLanguage) contracts.PanelBlock {
	return panel.List(contracts.PanelBlock{ID: needsList, Role: roleNeeds, Groups: []contracts.PanelRowGroup{{
		ID: needsList, Title: locale.text("swarm_needs_you"),
		Count: len(rows), Rows: rows[:min(len(rows), panelFeedLimit)],
	}}})
}

// openNeeds includes dismissed rows because a dismissal does not resolve the request.
func openNeeds(r *statusResult) []contracts.PanelRow {
	var rows []contracts.PanelRow
	for _, q := range r.questions {
		rows = append(rows, questionRow(r, q))
	}
	for i := range r.Members {
		if m := &r.Members[i]; m.State == stateLive && needsRecovery(m) {
			rows = append(rows, stoppedRow(r, m))
		}
	}
	for i := range r.Members {
		if m := &r.Members[i]; m.State == stateAddFailed {
			rows = append(rows, failedAddRow(m, r.LeadSessionID, r.locale))
		}
	}
	if row, ok := pauseRow(r); ok {
		rows = append(rows, row)
	}
	for _, message := range r.undelivered {
		rows = append(rows, undeliveredRow(r, message))
	}
	if r.Stalled {
		stop := stopPanelAction(r)
		stop.ID += "-stall"
		rows = append(rows, contracts.PanelRow{
			ID: "stall", Code: needQuiet, Since: r.stalledSince,
			Title: r.locale.text("swarm_all_stopped"), Actions: []contracts.PanelAction{stop},
		})
	}
	return rows
}

func questionRow(r *statusResult, q feedQuestion) contracts.PanelRow {
	number := strconv.Itoa(q.Seq)
	row := contracts.PanelRow{
		ID: number, Code: needQuestion, Since: q.Since, Subtitle: q.Author,
		Title: firstNonempty(q.headline, kindText(kindQuestion, r.locale)),
	}
	for i := range r.Members {
		if r.Members[i].Name == q.Author {
			row.SessionID = r.Members[i].SessionID
		}
	}
	// The answer is a composer, because the host accepts fields only from a form or a composer. The ID
	// has a "_", because the composer of each member has the ID "<swarm>-post-<name>".
	answer := messageComposer(r, q.Author, nil)
	answer.ID = r.SwarmID + "-post_answer-" + number
	answer.Submit.Action.ID = answer.ID
	answer.Submit.Action.Input[fieldReplyTo] = panelJSON(q.Seq)
	row.Detail = []contracts.PanelBlock{answer}
	return row
}

// needsRecovery is true when the member cannot continue without the operator. A stop by a person
// or by the lead is a decision, and a member without open work does not hold the swarm.
func needsRecovery(m *memberSummary) bool {
	if m.attentionSeen || m.attentionAcknowledged || (m.Activity == activityStopped && m.OperatorStopped) {
		return false
	}
	if m.Assignment != nil && m.Assignment.State != taskOpen {
		return false
	}
	if m.Activity == activityFailed {
		return true
	}
	if m.Cause == nil || m.Assignment == nil {
		return false
	}
	return !m.Cause.stoppedByCaller()
}

func stoppedRow(r *statusResult, m *memberSummary) contracts.PanelRow {
	cause := m.Cause
	if cause == nil {
		cause = &stopCause{Code: causeUnknown}
	}
	row := contracts.PanelRow{
		ID: "stopped-" + m.Name, Code: needStopped, SessionID: m.SessionID, Since: m.LastTurnAt,
		Title:    r.locale.format("swarm_member_stopped", map[string]any{paramMember: m.Name}),
		Subtitle: causeText(cause, r.locale),
		Cause:    panelCause(m),
	}
	// A paused swarm holds the message, so the member cannot start again now.
	if r.State == stateOpen {
		row.Actions = []contracts.PanelAction{retryPanelAction(r, m.Name, cause.Code)}
	}
	return row
}

// retryPanelAction sends the operator message that starts the next turn of a member.
func retryPanelAction(r *statusResult, name, cause string) contracts.PanelAction {
	action := swarmAction(r, "post", r.locale.text("swarm_try_again"))
	action.ID += "_retry-" + name // A name has no "_", so no composer of a member has this ID.
	action.Input[fieldText] = panelJSON(
		r.locale.format("swarm_try_again_message", map[string]any{paramMember: name}))
	action.Input[fieldVia] = panelJSON(viaPanel)
	// After a sign-in error, the operator opens the session first.
	if cause != causeSignIn {
		action.Tone = "primary"
	}
	return action
}

func causeText(cause *stopCause, locale panelLanguage) string {
	if cause.Code == causeRateLimited && cause.Until != nil {
		return locale.format("swarm_cause_rate_limited_until",
			map[string]any{"time": cause.Until.UTC().Format("15:04 UTC")})
	}
	return locale.text("swarm_cause_" + cause.Code)
}

func failedAddRow(m *memberSummary, leadSession string, locale panelLanguage) contracts.PanelRow {
	row := contracts.PanelRow{
		ID: "add-" + m.Name, Code: needOther, SessionID: leadSession,
		Title: locale.format("swarm_add_failed",
			map[string]any{paramMember: m.Name, "reason": addFailure(m.ProviderError).Error()}),
	}
	if m.addStartedMS > 0 {
		row.Since = time.UnixMilli(m.addStartedMS).UTC().Format(time.RFC3339Nano)
	}
	return row
}

// pauseRow returns the pause cause that only the operator can remove. A manual pause has none.
func pauseRow(r *statusResult) (contracts.PanelRow, bool) {
	if r.State != statePaused {
		return contracts.PanelRow{}, false
	}
	pause := r.currentPause()
	row := contracts.PanelRow{ID: "pause-" + pause.Code, Code: pause.Code, Title: r.locale.text(pause.Text)}
	switch pause.Code {
	case pauseReady:
		return row, false
	case pauseLimit:
		row.Since = r.spendSince
	case pauseLeadArchived:
		row.SessionID = r.LeadSessionID
		row.Subtitle = r.locale.format("swarm_bring_lead_back",
			map[string]any{"command": "compozy session unarchive " + r.LeadSessionID})
	}
	for _, recovery := range pause.Actions {
		switch recovery {
		case recoverClose:
			row.Actions = append(row.Actions, closePanelAction(r, "close", "swarm_close"))
		case recoverCloseAgain:
			row.Actions = append(row.Actions, closePanelAction(r, "close-again", "swarm_close_again"))
		}
	}
	return row, true
}

// closePanelAction finishes the swarm without a text. The extension writes the summary.
func closePanelAction(r *statusResult, suffix, label string) contracts.PanelAction {
	action := swarmAction(r, "finish", r.locale.text(label))
	action.ID += "-" + suffix
	action.Tone = panelToneDestructive
	action.Input[fieldDeriveOutcome] = panelJSON(true)
	action.Confirm = &contracts.PanelConfirmation{
		Title: r.locale.text("swarm_finish_title"), Body: r.locale.text("swarm_finish_body"), ActionLabel: action.Label,
	}
	return action
}

func undeliveredRow(r *statusResult, message undeliveredMessage) contracts.PanelRow {
	byState := make(map[string][]string)
	row := contracts.PanelRow{
		ID: "undelivered-" + strconv.FormatInt(message.seq, 10), Code: needUndelivered, Since: message.at,
		Title: firstNonempty(message.headline, kindText(kindNote, r.locale)),
	}
	for _, receipt := range message.receipts {
		byState[receipt.State] = append(byState[receipt.State], receipt.Name)
		if receipt.State != receiptNotNotified || row.Cause != nil {
			continue
		}
		row.Cause = &contracts.PanelCause{Code: receipt.Cause}
		for i := range r.Members {
			if r.Members[i].Name == receipt.Name {
				row.SessionID = r.Members[i].SessionID
			}
		}
	}
	var reasons []string
	for _, state := range []string{receiptNotNotified, receiptNotDelivered} {
		if names := byState[state]; len(names) > 0 {
			reasons = append(reasons, receiptText(state, r.locale)+": "+strings.Join(names, ", "))
		}
	}
	row.Subtitle = strings.Join(reasons, " · ")
	return row
}

func receiptText(state string, locale panelLanguage) string {
	return locale.text("swarm_receipt_" + state)
}
