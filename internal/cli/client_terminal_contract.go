package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

func terminalExecRequestContract(request TerminalExecRequest) contract.TerminalExecRequest {
	return contract.TerminalExecRequest{
		Restartable: request.Restartable, Ready: (*contract.TerminalReadyCheck)(request.Ready),
		Credentials: slices.Clone(request.Credentials),
		Worktree:    strings.TrimSpace(request.Worktree),
		Command:     request.Command,
		Args:        slices.Clone(request.Args),
		Cwd:         request.Cwd,
		Env:         maps.Clone(request.Env),
		YieldMs:     request.YieldMs,
		Visible:     request.Visible,
		Output: contract.TerminalOutputShape{
			MaxBytes: request.Output.MaxBytes,
			Strategy: request.Output.Strategy,
			Grep:     request.Output.Grep,
		},
	}
}

func terminalExecResultFromContract(response contract.TerminalExecResponse) (terminalpkg.ExecResult, error) {
	if strings.TrimSpace(response.CommandID) == "" {
		return terminalpkg.ExecResult{}, cliErrorf("terminal exec response is missing command_id")
	}
	signal, err := terminalSignalFromContract(response.Signal)
	if err != nil {
		return terminalpkg.ExecResult{}, err
	}
	var terminalID *terminalpkg.ID
	if response.TerminalID != nil {
		terminalID, err = terminalIDFromContract(response.TerminalID)
		if err != nil {
			return terminalpkg.ExecResult{}, err
		}
	} else if response.StillRunning {
		return terminalpkg.ExecResult{}, cliErrorf("terminal response is missing terminal_id for a running command")
	}
	spill, err := terminalSpillFromContractStrict(response.Spill)
	if err != nil {
		return terminalpkg.ExecResult{}, err
	}
	return terminalpkg.ExecResult{
		ExitCode: response.ExitCode, Signal: signal, Output: response.Output,
		Truncated: response.Truncated, Untrusted: response.Untrusted, Spill: spill,
		DurationMs: response.DurationMs, CommandID: response.CommandID,
		StillRunning: response.StillRunning, TerminalID: terminalID,
		InputPending: response.InputPending, BackgroundProcessesStopped: response.BackgroundProcessesStopped,
		BackgroundCleanupFailed: response.BackgroundCleanupFailed,
	}, nil
}

func terminalSignalFromContract(signal *contract.TerminalSignal) (*string, error) {
	if signal == nil {
		return nil, nil
	}
	if !slices.Contains(contract.TerminalSignalValues(), string(*signal)) {
		return nil, cliErrorf("terminal response contains unsupported signal %q", *signal)
	}
	return new(string(*signal)), nil
}

func terminalIDFromContract(id *contract.TerminalID) (*terminalpkg.ID, error) {
	if id == nil {
		return nil, cliErrorf("terminal response is missing terminal_id")
	}
	value := strings.TrimSpace(string(*id))
	if value == "" {
		return nil, cliErrorf("terminal response contains an empty terminal_id")
	}
	return new(terminalpkg.ID(value)), nil
}

func terminalSpillFromContractStrict(spill *contract.TerminalSpillPayload) (*terminalpkg.SpillRef, error) {
	if spill == nil {
		return nil, nil
	}
	if strings.TrimSpace(spill.ArtifactID) == "" {
		return nil, cliErrorf("terminal response contains an empty spill artifact_id")
	}
	if spill.Bytes < 0 {
		return nil, cliErrorf("terminal response contains a negative spill byte count")
	}
	return &terminalpkg.SpillRef{ArtifactID: spill.ArtifactID, Bytes: spill.Bytes}, nil
}

func terminalInputRequestsFromContract(response contract.TerminalInputRequestsResponse) (TerminalInputRequests, error) {
	if response.Pending == nil || response.Resolved == nil {
		return TerminalInputRequests{}, cliErrorf("terminal input response is missing pending or resolved")
	}
	pending := make([]terminalpkg.PendingInputRequest, 0, len(response.Pending))
	for _, item := range response.Pending {
		requester, err := terminalInputActorFromContract(item.Requester)
		if err != nil {
			return TerminalInputRequests{}, err
		}
		if !terminalInputIdentityComplete(item.ID, item.TerminalID, item.ProfileID) {
			return TerminalInputRequests{}, cliErrorf("terminal pending input response contains an incomplete identity")
		}
		pending = append(pending, terminalpkg.PendingInputRequest{
			ID: terminalpkg.InputRequestID(item.ID), TerminalID: terminalpkg.ID(item.TerminalID),
			WorkspaceID: item.WorkspaceID, ProfileID: item.ProfileID, ProfileName: item.ProfileName,
			Reason: item.Reason, PromptExcerpt: item.PromptExcerpt, Redacted: item.Redacted,
			RequestedAt: item.RequestedAt, Requester: requester,
			Source: terminalpkg.InputSource(item.Source), ExpiresAt: item.ExpiresAt,
			SessionID: item.SessionID, HomeSessionID: item.HomeSessionID,
		})
	}
	resolved := make([]terminalpkg.ResolvedInputRequest, 0, len(response.Resolved))
	for _, item := range response.Resolved {
		requester, err := terminalInputActorFromContract(item.Requester)
		if err != nil {
			return TerminalInputRequests{}, err
		}
		resolvedBy, err := terminalInputActorFromContract(item.ResolvedBy)
		if err != nil {
			return TerminalInputRequests{}, err
		}
		outcome, err := terminalpkg.ParseInputResolutionOutcome(string(item.Outcome))
		if err != nil {
			return TerminalInputRequests{}, terminalResolutionError(string(item.Outcome), err)
		}
		if !terminalInputIdentityComplete(item.ID, item.TerminalID, item.ProfileID) {
			return TerminalInputRequests{}, cliErrorf(
				"terminal resolved input response contains an incomplete identity",
			)
		}
		resolved = append(resolved, terminalpkg.ResolvedInputRequest{
			ID: terminalpkg.InputRequestID(item.ID), TerminalID: terminalpkg.ID(item.TerminalID),
			WorkspaceID: item.WorkspaceID, ProfileID: item.ProfileID, ProfileName: item.ProfileName,
			Requester: requester, Outcome: outcome, ResolvedBy: resolvedBy, Reason: item.Reason,
			Redacted: item.Redacted, Length: item.Length, RequestedAt: item.RequestedAt,
			ResolvedAt: item.ResolvedAt,
		})
	}
	return TerminalInputRequests{Pending: pending, Resolved: resolved}, nil
}

func terminalResolutionError(value string, cause error) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		const unknown = "terminal: unknown input resolution outcome %q"
		detail := cause.Error()
		if format == OutputHuman && detail == fmt.Sprintf(unknown, value) {
			detail = fmt.Sprintf(format.label(unknown), value)
		}
		return format.label("decode terminal resolved input outcome") + ": " + detail
	}}
}

func terminalInputIdentityComplete(id string, terminalID contract.TerminalID, profileID string) bool {
	return strings.TrimSpace(id) != "" && strings.TrimSpace(string(terminalID)) != "" &&
		strings.TrimSpace(profileID) != ""
}

func terminalInputActorFromContract(
	actor contract.TerminalInputActorPayload,
) (terminalpkg.InputActorProjection, error) {
	if !slices.Contains(contract.TerminalActorKindValues(), string(actor.Kind)) {
		return terminalpkg.InputActorProjection{}, cliErrorf(
			"terminal input response contains unsupported actor kind %q",
			actor.Kind,
		)
	}
	if strings.TrimSpace(actor.ID) == "" {
		return terminalpkg.InputActorProjection{}, cliErrorf("terminal input response contains an empty actor id")
	}
	return terminalpkg.InputActorProjection{Kind: terminalpkg.ActorKind(actor.Kind), ID: actor.ID}, nil
}

func terminalRecordingRequest(action string) (contract.TerminalRecordingRequest, error) {
	if !slices.Contains(contract.TerminalRecordingActionValues(), action) {
		return contract.TerminalRecordingRequest{}, cliErrorf("unsupported terminal recording action %q", action)
	}
	return contract.TerminalRecordingRequest{Action: contract.TerminalRecordingAction(action)}, nil
}

func terminalRecordingFromContract(payload contract.TerminalRecordingPayload) (terminalpkg.RecordingRef, error) {
	if strings.TrimSpace(payload.ID) == "" || strings.TrimSpace(string(payload.TerminalID)) == "" ||
		strings.TrimSpace(payload.ProfileID) == "" {
		return terminalpkg.RecordingRef{}, cliErrorf("terminal recording response contains an incomplete identity")
	}
	if !slices.Contains(contract.TerminalRecordingStateValues(), string(payload.State)) {
		return terminalpkg.RecordingRef{}, cliErrorf("terminal recording response contains unsupported state %q",
			payload.State,
		)
	}
	if payload.Bytes < 0 {
		return terminalpkg.RecordingRef{}, cliErrorf("terminal recording response contains a negative byte count")
	}
	return terminalpkg.RecordingRef{
		ID: payload.ID, State: string(payload.State), TerminalID: terminalpkg.ID(payload.TerminalID),
		ProfileID: payload.ProfileID, Digest: payload.Digest, StartedAt: payload.StartedAt,
		StoppedAt: payload.StoppedAt, Bytes: payload.Bytes, ExpiresAt: payload.ExpiresAt,
	}, nil
}
