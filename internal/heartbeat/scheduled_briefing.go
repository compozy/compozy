package heartbeat

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/agentinstance"
)

type briefingSummary struct {
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	ItemKeys []string `json:"item_keys,omitempty"`
}

func briefingReply(reply string, digest CheckDigest) (TriageOutcome, bool) {
	text, err := unwrapTriageFence(strings.TrimSpace(reply))
	if err != nil {
		return invalidTriageReply(reply, err), true
	}
	var envelope struct {
		Summary *briefingSummary `json:"summary"`
	}
	if text == triageQuietReply {
		envelope.Summary = &briefingSummary{Title: "Scheduled briefing", Body: "No items matched for this briefing."}
	} else {
		err := json.Unmarshal([]byte(text), &envelope, json.RejectUnknownMembers(true))
		if err != nil || envelope.Summary == nil {
			// An actionable response still uses the proposal decoder.
			return TriageOutcome{}, false
		}
	}
	summary := envelope.Summary
	if strings.TrimSpace(summary.Title) == "" || strings.TrimSpace(summary.Body) == "" ||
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
		Reason   string   `json:"reason"`
		Detail   string   `json:"detail"`
		Title    string   `json:"title"`
		ItemKeys []string `json:"item_keys,omitempty"`
	}{"scheduled_briefing", summary.Body, summary.Title, summary.ItemKeys})
	if err != nil {
		return invalidTriageReply(reply, err), true
	}
	return TriageOutcome{
		Result: "reported",
		Reason: "scheduled_briefing",
		Detail: summary.Body,
		Report: &agentinstance.ReportInput{Kind: "activity", Payload: payload},
	}, true
}
