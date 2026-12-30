package heartbeat

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
)

type RequiredReadSpec = model.RequiredReadSpec
type ReadEvidence = agentinstance.ReadEvidence

const (
	ReasonIncompleteRead = "incomplete_read"
	reportKindFailure    = "failure"
	reportKindActivity   = "activity"
	checkInCallAllowed   = "allowed"
)

func IsTriageDiagnostic(reason string) bool {
	return reason == string(WakeReasonTriageUnsupported) || reason == ReasonTriageConfigUnavailable
}

type callReader interface {
	CheckInToolCalls(context.Context, string, string) ([]agentinstance.CheckInToolCall, error)
}

func (s *CheckService) auditReads(
	ctx context.Context,
	target *CheckTarget,
	occurrence string,
	out TriageOutcome,
) TriageOutcome {
	switch out.Result {
	case string(WakeResultQuiet), string(WakeResultReported), "proposal", reportKindActivity:
	case string(WakeResultSkipped):
		out.ReadStatus = string(WakeResultSkipped)
		return out
	default:
		out.ReadStatus = string(WakeResultFailed)
		return out
	}
	if len(target.RequiredReads) == 0 && !target.Preview && target.Scheduled == nil {
		return out
	}
	reader, ok := s.store.(callReader)
	if !ok {
		return auditFailure(out)
	}
	calls, err := reader.CheckInToolCalls(ctx, target.Instance.ID, occurrence)
	if err != nil {
		return auditFailure(out)
	}
	if len(target.RequiredReads) == 0 {
		out.ReadStatus = observedReadStatus(calls)
		return out
	}
	out = VerifyRequiredReads(target.RequiredReads, calls, out)
	if len(out.UnsatisfiedReads) > 0 {
		slog.WarnContext(ctx, "instance.check.required_read_failed", "instance_id", target.Instance.ID,
			"occurrence_id", occurrence, "unsatisfied_reads", len(out.UnsatisfiedReads), "preview", target.Preview)
	}
	return out
}

func observedReadStatus(calls []agentinstance.CheckInToolCall) string {
	status := ""
	for _, call := range calls {
		if call.Access != "read" || call.Decision != checkInCallAllowed {
			continue
		}
		if call.Outcome != "ok" {
			return string(WakeResultFailed)
		}
		status = "ok"
	}
	return status
}

func auditFailure(out TriageOutcome) TriageOutcome {
	failure := failedTriage("triage_failed")
	failure.ReadStatus = string(WakeResultFailed)
	failure.ToolsStatus, failure.DeniedCalls = out.ToolsStatus, out.DeniedCalls
	return failure
}

// VerifyRequiredReads checks model evidence against successful gateway calls.
func VerifyRequiredReads(
	rules []RequiredReadSpec,
	calls []agentinstance.CheckInToolCall,
	out TriageOutcome,
) TriageOutcome {
	out.ReadStatus = "ok"
	for _, rule := range rules {
		reason := unsatisfiedReason(rule, calls, out.ReadEvidence)
		if reason != "" {
			out.UnsatisfiedReads = append(out.UnsatisfiedReads, model.UnsatisfiedRead{ReadID: rule.ID, Reason: reason})
		}
	}
	if len(out.UnsatisfiedReads) == 0 {
		return out
	}
	out.Result, out.Reason, out.ReadStatus = string(WakeResultFailed), ReasonIncompleteRead, ReasonIncompleteRead
	detail := "The check did not verify all required reads."
	if out.Report != nil && out.Report.Kind == agentinstance.ReportKindProposal {
		var report struct {
			Proposals []TriageProposal `json:"proposals"`
		}
		if err := json.Unmarshal(out.Report.Payload, &report); err == nil {
			review := proposalReview{}
			for _, p := range report.Proposals {
				review.drop(p, ReasonIncompleteRead)
			}
			out.Detail = strings.TrimSpace(out.Detail + "\n" + strings.Join(review.history, "\n"))
		}
	}
	out.Detail = strings.TrimSpace(detail + "\n" + out.Detail)
	payload, err := json.Marshal(struct {
		Reason      string                  `json:"reason"`
		Detail      string                  `json:"detail"`
		Unsatisfied []model.UnsatisfiedRead `json:"unsatisfied_reads"`
	}{out.Reason, detail, out.UnsatisfiedReads})
	if err != nil {
		return auditFailure(out)
	}
	out.Report = &agentinstance.ReportInput{Kind: reportKindFailure, Payload: payload}
	return out
}

func unsatisfiedReason(rule RequiredReadSpec, calls []agentinstance.CheckInToolCall, evidence []ReadEvidence) string {
	const (
		missing = iota
		writeOnly
		wrongArgs
		denied
		failed
		partial
	)
	best := missing
	for _, call := range calls {
		switch {
		case !rule.MatchesTool(call.ToolID):
			continue
		case call.Access != "read":
			best = max(best, writeOnly)
		case !slices.Contains(call.MatchedReadIDs, rule.ID):
			best = max(best, wrongArgs)
		case call.Decision != checkInCallAllowed:
			best = max(best, denied)
		case call.Outcome != "ok":
			best = max(best, failed)
		case rule.RequireComplete != nil && !*rule.RequireComplete:
			return ""
		default:
			if slices.ContainsFunc(evidence, func(e ReadEvidence) bool {
				return e.ReadID == rule.ID && e.ToolID == call.ToolID && e.CallSeq == call.Seq && e.Complete
			}) {
				return ""
			}
			best = partial
		}
	}
	return [...]string{
		"missing_call", "read_access_required", "expected_args_mismatch", "call_denied", "tool_error", "coverage_incomplete",
	}[best]
}

func validReadEvidence(entries []ReadEvidence) bool {
	if len(entries) > 64 {
		return false
	}
	for _, e := range entries {
		if e.CallSeq < 1 || strings.TrimSpace(e.ReadID) == "" || strings.TrimSpace(e.ToolID) == "" ||
			strings.TrimSpace(e.ResourceRef) == "" || strings.TrimSpace(e.Summary) == "" ||
			len(e.ReadID) > 128 || len(e.ToolID) > 256 || len(e.ResourceRef) > 512 ||
			len(e.BaselineRef) > 512 || len([]rune(e.Summary)) > TriageBodyMaxRunes {
			return false
		}
	}
	return true
}
