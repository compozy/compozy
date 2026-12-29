package heartbeat

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

// Remove only the evidence envelope. The existing strict proposal and briefing decoders
// still reject ambiguous replies, mixed outcomes and unknown fields.
func extractReadEvidence(reply string) (string, []ReadEvidence, error) {
	text, err := unwrapTriageFence(strings.TrimSpace(reply))
	if err != nil || text == triageQuietReply {
		return text, nil, err
	}
	var obj map[string]jsontext.Value
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
		return "", nil, ErrTriageOutputInvalid
	}
	raw := obj["read_evidence"]
	delete(obj, "read_evidence")
	if value, ok := obj["summary"]; ok {
		var summary map[string]jsontext.Value
		if err := json.Unmarshal(value, &summary); err != nil {
			return "", nil, ErrTriageOutputInvalid
		}
		if nested, ok := summary["read_evidence"]; ok {
			if raw != nil {
				return "", nil, ErrTriageOutputInvalid
			}
			raw = nested
			delete(summary, "read_evidence")
			obj["summary"], err = json.Marshal(summary)
			if err != nil {
				return "", nil, err
			}
		}
	}
	var evidence []ReadEvidence
	if raw != nil {
		if err := json.Unmarshal(
			raw,
			&evidence,
			json.RejectUnknownMembers(true),
		); err != nil ||
			!validReadEvidence(evidence) {
			return "", nil, ErrTriageOutputInvalid
		}
	}
	for i := range evidence {
		e := &evidence[i]
		e.Summary = diagnostics.RedactAndBound(e.Summary, TriageBodyMaxRunes)
		e.ResourceRef = diagnostics.RedactAndBound(e.ResourceRef, 512)
		e.BaselineRef = diagnostics.RedactAndBound(e.BaselineRef, 512)
	}
	if quiet, ok := obj["quiet"]; ok {
		if len(obj) != 1 || string(quiet) != "true" {
			return "", nil, ErrTriageOutputInvalid
		}
		return triageQuietReply, evidence, nil
	}
	data, err := json.Marshal(obj)
	return string(data), evidence, err
}

// TriageEscalation accepts only a separate escalation result. Proposals never trigger another turn.
func TriageEscalation(reply string) ([]ReadEvidence, bool) {
	if !strings.Contains(reply, `"escalate"`) {
		return nil, false
	}
	base, evidence, err := extractReadEvidence(reply)
	if err != nil {
		return nil, false
	}
	var request struct {
		Escalate bool `json:"escalate"`
	}
	if err := json.Unmarshal([]byte(base), &request, json.RejectUnknownMembers(true)); err != nil {
		return nil, false
	}
	return evidence, request.Escalate
}
