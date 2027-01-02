package heartbeat

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/agentinstance"
)

type briefingSummary = agentinstance.CheckSummary

func briefingReply(reply string, digest CheckDigest) (TriageOutcome, bool) {
	text, err := unwrapTriageFence(strings.TrimSpace(reply))
	if err != nil {
		return invalidTriageReply(reply, err), true
	}
	var envelope Briefing
	if text == triageQuietReply {
		envelope.Quiet = true
		envelope.Items = []BriefingItem{}
		envelope.Summary = &briefingSummary{Title: "Scheduled briefing", Body: "No items matched for this briefing."}
	} else {
		err := json.Unmarshal([]byte(text), &envelope, json.RejectUnknownMembers(true))
		if err != nil || envelope.Summary == nil {
			// An actionable response still uses the proposal decoder.
			return TriageOutcome{}, false
		}
	}
	summary := envelope.Summary
	if !envelope.validItems() || strings.TrimSpace(summary.Title) == "" || strings.TrimSpace(summary.Body) == "" ||
		utf8.RuneCountInString(summary.Title) > TriageTitleMaxRunes ||
		utf8.RuneCountInString(summary.Body) > TriageBodyMaxRunes ||
		len(summary.ItemKeys) > len(digest.Items) {
		return invalidTriageReply(reply, ErrTriageOutputInvalid), true
	}
	for _, key := range summary.ItemKeys {
		if !slices.ContainsFunc(digest.Items, func(item DigestItem) bool { return item.Key == key }) {
			return invalidTriageReply(reply, ErrTriageOutputInvalid), true
		}
	}
	payload, err := json.Marshal(struct {
		Briefing
		Reason   string   `json:"reason"`
		Detail   string   `json:"detail"`
		Title    string   `json:"title"`
		ItemKeys []string `json:"item_keys,omitempty"`
	}{envelope, "scheduled_briefing", summary.Body, summary.Title, summary.ItemKeys})
	if err != nil || len(payload) > dayCardBytes-512 {
		return invalidTriageReply(reply, ErrTriageOutputInvalid), true
	}
	return TriageOutcome{
		Result: string(WakeResultReported),
		Reason: "scheduled_briefing",
		Detail: summary.Body,
		Report: &agentinstance.ReportInput{Kind: reportKindActivity, Payload: payload},
	}, true
}
