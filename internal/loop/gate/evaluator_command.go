package gate

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
)

func (e *Evaluator) evaluateCommand(
	ctx context.Context,
	gate Gate,
	criterion dsl.GateCriterion,
	in GateInput,
) CriterionResult {
	if e.commands == nil {
		return CriterionResult{
			ID:      criterion.ID,
			Type:    criterion.Type,
			Outcome: VerdictOutcomeError,
			BlockingIssues: []BlockingIssue{{
				ID:   blockerCommandFailed,
				Note: "command runner is not configured",
			}},
		}
	}
	expect := strings.TrimSpace(criterion.Expect)
	if expect == "" {
		expect = commandExpectExitZero
	}
	expect = normalizeCommandExpectation(expect)
	req := CommandRequest{
		LoopRunID:   in.LoopRunID,
		WorkspaceID: in.ToolScope.WorkspaceID,
		ProfileID:   in.ToolScope.ProfileID,
		GateID:      gate.ID,
		CriterionID: criterion.ID,
		Command:     criterion.Check,
		Expect:      expect,
		Contains:    strings.TrimSpace(criterion.Contains),
	}
	result, err := e.commands.RunCommand(ctx, req)
	if err != nil {
		if gateTimedOut(ctx) {
			timedOut := timeoutResult(gate, criterion, err)
			timedOut.Stdout, timedOut.Stderr = result.Stdout, result.Stderr
			return timedOut
		}
		return CriterionResult{
			ID:      criterion.ID,
			Type:    criterion.Type,
			Outcome: VerdictOutcomeError,
			BlockingIssues: []BlockingIssue{{
				ID:   blockerCommandFailed,
				Note: err.Error(),
			}},
		}
	}
	exitCode := result.ExitCode
	criterionResult := CriterionResult{
		ID:       criterion.ID,
		Type:     criterion.Type,
		ExitCode: &exitCode,
		Stdout:   result.Stdout,
		Stderr:   result.Stderr,
		Warnings: commandOutputWarnings(result),
	}
	passed, warning := commandExpectationPassed(req, result)
	if !passed {
		criterionResult.Outcome = VerdictOutcomeRejected
		if warning != nil {
			criterionResult.Warnings = append(criterionResult.Warnings, *warning)
		}
		criterionResult.BlockingIssues = []BlockingIssue{{
			ID:   blockerCommandExpectation,
			Note: commandFailureNote(req, result),
		}}
		return criterionResult
	}
	if criterion.Metric != nil {
		if result.StdoutTruncated {
			// The kept end can look like one JSON object although the complete output is not.
			return invalidMetricScoreResult(
				criterion.ID,
				criterion.Type,
				"command metric stdout is over the output limit; print exactly one JSON object",
			)
		}
		score, scoreErr := ParseCommandMetricScore(result.Stdout)
		if scoreErr != nil {
			return invalidMetricScoreResult(criterion.ID, criterion.Type, scoreErr.Error())
		}
		criterionResult.Score = score
	}
	criterionResult.Outcome = VerdictOutcomeApproved
	criterionResult.Passed = true
	return criterionResult
}

func commandExpectationPassed(req CommandRequest, result CommandResult) (bool, *DiagnosticWarning) {
	switch req.Expect {
	case commandExpectExitZero:
		return result.ExitCode == 0, nil
	case commandExpectExitNonZero:
		return result.ExitCode != 0, nil
	case commandExpectStdoutContains:
		if req.Contains == "" {
			return false, &DiagnosticWarning{
				Code:    "command_contains_missing",
				Message: "stdout_contains expectation requires contains",
			}
		}
		return result.StdoutContained || strings.Contains(result.Stdout, req.Contains), nil
	default:
		return false, &DiagnosticWarning{
			Code:    "command_expect_unknown",
			Message: fmt.Sprintf("command expectation %q is unsupported", req.Expect),
		}
	}
}

func commandOutputWarnings(result CommandResult) []DiagnosticWarning {
	streams := make([]string, 0, 2)
	if result.StdoutTruncated {
		streams = append(streams, "stdout")
	}
	if result.StderrTruncated {
		streams = append(streams, "stderr")
	}
	if len(streams) == 0 {
		return nil
	}
	return []DiagnosticWarning{{
		Code:    "command_output_truncated",
		Message: fmt.Sprintf("the result keeps only the last lines of %s", strings.Join(streams, " and ")),
	}}
}

func normalizeCommandExpectation(expect string) string {
	switch strings.TrimSpace(expect) {
	case "exit 0":
		return commandExpectExitZero
	case "exit != 0":
		return commandExpectExitNonZero
	default:
		return expect
	}
}

func commandFailureNote(req CommandRequest, result CommandResult) string {
	switch req.Expect {
	case commandExpectExitZero:
		return fmt.Sprintf("command exited with code %d", result.ExitCode)
	case commandExpectExitNonZero:
		return "command exited successfully"
	case commandExpectStdoutContains:
		return fmt.Sprintf("stdout did not contain %q", req.Contains)
	default:
		return fmt.Sprintf("unsupported command expectation %q", req.Expect)
	}
}
