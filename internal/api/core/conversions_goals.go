package core

import (
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
)

// GoalSnapshotPayloadFromSession maps the session-domain projection to the canonical public contract.
func GoalSnapshotPayloadFromSession(snapshot *session.GoalSnapshot) (*contract.GoalSnapshot, error) {
	if snapshot == nil {
		return nil, nil
	}
	contextPayload, err := goalContextPayload(snapshot.Context)
	if err != nil {
		return nil, err
	}
	status, err := goalStatusPayload(snapshot.Status)
	if err != nil {
		return nil, err
	}
	payload := &contract.GoalSnapshot{
		GoalSessionID: snapshot.GoalSessionID, InstanceID: snapshot.InstanceID,
		WorktreeID: snapshot.WorktreeID, Branch: snapshot.Branch,
		LinkState: snapshot.LinkState, SharedFolder: snapshot.SharedFolder,
		RunID: snapshot.RunID, NodeID: snapshot.NodeID, Objective: snapshot.Objective,
		OriginSessionID: snapshot.OriginSessionID, BoundSessionID: snapshot.BoundSessionID,
		Status: status, RunStatus: contract.LoopRunStatus(snapshot.RunStatus),
		TurnsUsed: snapshot.TurnsUsed, TurnLimit: snapshot.TurnLimit, Live: snapshot.Live,
		ContractSummary: snapshot.ContractSummary, Context: contextPayload, PauseRequested: snapshot.PauseRequested,
	}
	if snapshot.Cause != nil {
		value := contract.GoalReasonCode(*snapshot.Cause)
		payload.Cause = &value
	}
	if snapshot.LastVerdict != nil {
		payload.LastVerdict, err = goalVerdictPayload(*snapshot.LastVerdict)
		if err != nil {
			return nil, err
		}
	}
	return payload, nil
}

func goalSnapshotPayload(snapshot *session.GoalSnapshot) (*contract.GoalSnapshot, error) {
	return GoalSnapshotPayloadFromSession(snapshot)
}

func goalContextPayload(value session.GoalContextSnapshot) (contract.GoalContextSnapshot, error) {
	state := contract.GoalContextState(value.State)
	switch state {
	case contract.GoalContextKnown:
		if value.Used == nil || value.Size == nil || value.Ratio == nil || value.ReportedAt == nil ||
			*value.Used < 0 || *value.Size <= 0 || *value.Ratio < 0 || *value.Ratio > 1 {
			return contract.GoalContextSnapshot{}, goalContractValidationError(
				"known Goal context requires valid usage metrics",
			)
		}
	case contract.GoalContextUnknown, contract.GoalContextPending:
		if value.Used != nil || value.Size != nil || value.Ratio != nil || value.ReportedAt != nil {
			return contract.GoalContextSnapshot{}, goalContractValidationError(
				"unknown or pending Goal context cannot expose usage metrics",
			)
		}
	default:
		return contract.GoalContextSnapshot{}, goalContractValidationError(
			fmt.Sprintf("Goal context state is invalid: %q", value.State),
		)
	}
	if value.NudgeRatio < 0 || value.NudgeRatio > 1 {
		return contract.GoalContextSnapshot{}, goalContractValidationError(
			"Goal context nudge ratio must be between 0 and 1",
		)
	}
	return contract.GoalContextSnapshot{
		State: state, Used: value.Used, Size: value.Size, Ratio: value.Ratio,
		NudgeRatio: value.NudgeRatio, ReportedAt: value.ReportedAt, Diagnostic: value.Diagnostic,
	}, nil
}

func goalVerdictPayload(value session.GoalVerdictSummary) (*contract.GoalVerdictSummary, error) {
	outcome, err := goalVerdictOutcomePayload(value.Outcome)
	if err != nil {
		return nil, err
	}
	issues := make([]contract.GoalBlockingIssue, 0, len(value.BlockingIssues))
	for _, issue := range value.BlockingIssues {
		issues = append(issues, contract.GoalBlockingIssue{ID: issue.ID, Note: issue.Note})
	}
	return &contract.GoalVerdictSummary{
		Outcome: outcome, BlockingIssues: issues,
		EvidenceRef: value.EvidenceRef, EvaluatedAt: value.EvaluatedAt,
	}, nil
}

// GoalTurnPagePayloadFromSession maps a session-domain audit page to the canonical public contract.
func GoalTurnPagePayloadFromSession(page session.GoalTurnPage) (contract.GoalTurnPage, error) {
	turns := make([]contract.GoalTurn, 0, len(page.Turns))
	for _, turn := range page.Turns {
		payload, err := goalTurnPayload(turn)
		if err != nil {
			return contract.GoalTurnPage{}, err
		}
		turns = append(turns, payload)
	}
	return contract.GoalTurnPage{Turns: turns, NextAfterSeq: page.NextAfterSeq}, nil
}

func goalTurnPagePayload(page session.GoalTurnPage) (contract.GoalTurnPage, error) {
	return GoalTurnPagePayloadFromSession(page)
}

func goalTurnPayload(turn session.GoalTurn) (contract.GoalTurn, error) {
	if err := validateGoalTurnShape(turn); err != nil {
		return contract.GoalTurn{}, err
	}
	issues := goalBlockingIssuesPayload(turn.BlockingIssues)
	criteria, err := goalCriteriaPayload(turn.Criteria)
	if err != nil {
		return contract.GoalTurn{}, err
	}
	warnings := goalWarningsPayload(turn.Warnings)
	resultStatus, err := goalTurnResultStatusPayload(turn.ResultStatus)
	if err != nil {
		return contract.GoalTurn{}, err
	}
	verdictOutcome, err := optionalGoalVerdictOutcomePayload(turn.VerdictOutcome)
	if err != nil {
		return contract.GoalTurn{}, err
	}
	payload := contract.GoalTurn{
		Seq: turn.Seq, Generation: turn.Generation, NodeID: turn.NodeID, ItemIndex: turn.ItemIndex,
		Turn: turn.Turn, PromptAttempt: turn.PromptAttempt, SessionID: turn.SessionID,
		BindingHandle: turn.BindingHandle, BindingEpoch: turn.BindingEpoch, PromptID: turn.PromptID,
		ResultStatus: resultStatus, VerdictOutcome: verdictOutcome,
		BlockingIssues: issues, Criteria: criteria, Warnings: warnings,
		EvidenceRef: turn.EvidenceRef, PromptRef: turn.PromptRef,
		TokensUsed: turn.TokensUsed, ActorKind: turn.ActorKind, ActorID: turn.ActorID,
		StartedAt: turn.StartedAt, EndedAt: turn.EndedAt,
	}
	if turn.ReasonCode != nil {
		value := contract.GoalReasonCode(*turn.ReasonCode)
		payload.ReasonCode = &value
	}
	if turn.StopReason != nil {
		value := contract.ACPPromptStopReason(*turn.StopReason)
		payload.StopReason = &value
	}
	return payload, nil
}

func validateGoalTurnShape(turn session.GoalTurn) error {
	if turn.ResultStatus == nil {
		if turn.EndedAt != nil || turn.StopReason != nil || turn.ReasonCode != nil ||
			turn.VerdictOutcome != nil || len(turn.BlockingIssues) > 0 || len(turn.Criteria) > 0 ||
			len(turn.Warnings) > 0 || turn.EvidenceRef != nil || turn.TokensUsed != nil {
			return goalContractValidationError(
				"open Goal turn contains terminal fields",
			)
		}
	} else if turn.EndedAt == nil {
		return goalContractValidationError("terminal Goal turn has no ended_at")
	}
	return nil
}

func goalBlockingIssuesPayload(issues []session.GoalBlockingIssue) []contract.GoalBlockingIssue {
	payload := make([]contract.GoalBlockingIssue, 0, len(issues))
	for _, issue := range issues {
		payload = append(payload, contract.GoalBlockingIssue{ID: issue.ID, Note: issue.Note})
	}
	return payload
}

func goalCriteriaPayload(criteria []session.GoalCriterionResult) ([]contract.GoalCriterionResult, error) {
	payload := make([]contract.GoalCriterionResult, 0, len(criteria))
	for _, criterion := range criteria {
		outcome, err := goalVerdictOutcomePayload(criterion.Outcome)
		if err != nil {
			return nil, err
		}
		payload = append(payload, contract.GoalCriterionResult{
			ID: criterion.ID, Type: criterion.Type, Outcome: outcome,
			Passed: criterion.Passed, Broken: criterion.Broken, ExitCode: criterion.ExitCode,
			Stdout: criterion.Stdout, Stderr: criterion.Stderr, Score: criterion.Score,
			Evidence:       append([]byte(nil), criterion.Evidence...),
			BlockingIssues: goalBlockingIssuesPayload(criterion.BlockingIssues),
			Warnings:       goalWarningsPayload(criterion.Warnings),
			Payload:        append([]byte(nil), criterion.Payload...),
		})
	}
	return payload, nil
}

func goalWarningsPayload(warnings []session.GoalDiagnosticWarning) []contract.GoalDiagnosticWarning {
	payload := make([]contract.GoalDiagnosticWarning, 0, len(warnings))
	for _, warning := range warnings {
		payload = append(payload, contract.GoalDiagnosticWarning{Code: warning.Code, Message: warning.Message})
	}
	return payload
}

// goalStatusPayload validates persisted Goal states before exposing the closed public vocabulary.
func goalStatusPayload(value string) (contract.GoalStatus, error) {
	status := contract.GoalStatus(value)
	switch status {
	case contract.GoalStatusWaiting, contract.GoalStatusActive, contract.GoalStatusPaused, contract.GoalStatusBlocked,
		contract.GoalStatusUsageLimited, contract.GoalStatusBudgetLimited, contract.GoalStatusComplete:
		return status, nil
	default:
		return "", goalContractValidationError(fmt.Sprintf("Goal status is invalid: %q", value))
	}
}

func goalTurnResultStatusPayload(value *string) (*contract.GoalTurnResultStatus, error) {
	if value == nil {
		return nil, nil
	}
	status := contract.GoalTurnResultStatus(*value)
	switch status {
	case contract.GoalTurnResultCompleted, contract.GoalTurnResultInvalidResult,
		contract.GoalTurnResultFailed, contract.GoalTurnResultAmbiguous:
		return &status, nil
	default:
		return nil, goalContractValidationError(fmt.Sprintf("Goal turn result status is invalid: %q", *value))
	}
}

func optionalGoalVerdictOutcomePayload(value *string) (*contract.GoalVerdictOutcome, error) {
	if value == nil {
		return nil, nil
	}
	outcome, err := goalVerdictOutcomePayload(*value)
	if err != nil {
		return nil, err
	}
	return &outcome, nil
}

func goalVerdictOutcomePayload(value string) (contract.GoalVerdictOutcome, error) {
	outcome := contract.GoalVerdictOutcome(value)
	switch outcome {
	case contract.GoalVerdictApproved, contract.GoalVerdictRejected,
		contract.GoalVerdictAwaitingApproval, contract.GoalVerdictBlocked,
		contract.GoalVerdictError, contract.GoalVerdictTimeout, contract.GoalVerdictInvalidOutput:
		return outcome, nil
	default:
		return "", goalContractValidationError(fmt.Sprintf("Goal verdict outcome is invalid: %q", value))
	}
}
