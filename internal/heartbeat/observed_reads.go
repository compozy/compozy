package heartbeat

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
)

const (
	checkInCallUnknown = "unknown"
	checkInToolError   = "tool_error"
)

type readIdentity struct {
	tool, digest string
}

// The ledger is in call sequence order. A success clears only earlier failures of the same input.
func observedReads(calls []agentinstance.CheckInToolCall) (bool, []agentinstance.CheckInToolCall) {
	var seen bool
	var failures []agentinstance.CheckInToolCall
	resolved := make(map[readIdentity]bool)
	for _, call := range slices.Backward(calls) {
		if call.Access != "read" || call.Decision != checkInCallAllowed {
			continue
		}
		key := readIdentity{call.ToolID, call.InputDigest}
		switch call.Outcome {
		case "ok":
			seen = true
			if key.digest != "" {
				resolved[key] = true
			}
		case "error", "cancelled", "running", checkInCallUnknown: //nolint:misspell // Persisted enum.
			seen = true
			if !resolved[key] {
				failures = append(failures, call)
			}
		}
	}
	slices.Reverse(failures)
	return seen, failures
}

// SameObservedFailures compares all failed inputs before the report groups rows by tool and reason.
func SameObservedFailures(previous, current []agentinstance.CheckInToolCall) bool {
	keys := func(calls []agentinstance.CheckInToolCall) map[readIdentity]bool {
		_, failures := observedReads(calls)
		set := make(map[readIdentity]bool, len(failures))
		for _, call := range failures {
			if call.InputDigest == "" {
				return nil
			}
			set[readIdentity{call.ToolID, call.InputDigest}] = true
		}
		return set
	}
	prior := keys(previous)
	return len(prior) > 0 && maps.Equal(prior, keys(current))
}

func auditObservedReads(calls []agentinstance.CheckInToolCall, out TriageOutcome) TriageOutcome {
	seen, failures := observedReads(calls)
	if !seen {
		return out
	}
	if len(failures) == 0 {
		out.ReadStatus = "ok"
		return out
	}
	out.ReadStatus = ReasonIncompleteRead
	grouped := make(map[[2]string]bool)
	for _, call := range failures {
		reason := "call_incomplete"
		if call.Outcome == "error" {
			reason = checkInToolError
		}
		key := [2]string{call.ToolID, reason}
		if !grouped[key] {
			grouped[key] = true
			out.UnsatisfiedReads = append(out.UnsatisfiedReads, model.UnsatisfiedRead{
				ReadID: call.ToolID, CallSeq: call.Seq, Observed: true, Reason: reason,
			})
		}
	}
	if out.Report != nil && out.Report.Kind == agentinstance.ReportKindProposal {
		return out
	}
	out.Result, out.Reason = string(WakeResultFailed), ReasonIncompleteRead
	var err error
	out.Detail, out.Report, err = ObservedFailureReport(out.UnsatisfiedReads)
	if err != nil {
		return auditFailure(out)
	}
	return out
}

// ObservedFailureReport also applies when proposal deduplication removes the last proposal.
func ObservedFailureReport(reads []model.UnsatisfiedRead) (string, *agentinstance.ReportInput, error) {
	names := make([]string, 0, len(reads))
	for _, read := range reads {
		if !slices.Contains(names, read.ReadID) {
			names = append(names, read.ReadID)
		}
	}
	detail := "The check could not read from " + strings.Join(names, ", ") + "."
	payload, err := json.Marshal(struct {
		ReadStatus  string                  `json:"read_status"`
		Reason      string                  `json:"reason"`
		Detail      string                  `json:"detail"`
		Unsatisfied []model.UnsatisfiedRead `json:"unsatisfied_reads"`
	}{ReasonIncompleteRead, ReasonIncompleteRead, detail, reads})
	if err != nil {
		return "", nil, err
	}
	return detail, &agentinstance.ReportInput{Kind: reportKindFailure, Payload: payload}, nil
}
