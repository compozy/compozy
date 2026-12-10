package execution

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

const terminalCommandDurabilityTimeout = 30 * time.Second

// SessionStopper performs the physical session stop required before settling a terminal command.
type SessionStopper interface {
	StopExecutionSession(ctx context.Context, sessionID string, reason StopReason) error
}

// TerminalCommandSettlement returns the durable outcome of consuming one terminal command.
type TerminalCommandSettlement struct {
	Command   TerminalCommand
	Execution Execution
}

// TerminalCommandStore persists durable terminal intents and stop-receipt phases in
// loop_execution_terminal_commands.
type TerminalCommandStore interface {
	ReserveTerminalCommand(ctx context.Context, command TerminalCommand) (TerminalCommand, bool, error)
	AdvanceTerminalCommandPhase(
		ctx context.Context,
		command TerminalCommand,
		phase TerminalCommandPhase,
		updatedAt time.Time,
	) (TerminalCommand, error)
	ReleaseTerminalCommand(ctx context.Context, command TerminalCommand) error
	ConsumeTerminalCommand(ctx context.Context, command TerminalCommand) (TerminalCommandSettlement, error)
	ListTerminalCommands(ctx context.Context) ([]TerminalCommand, error)
}

// PendingTerminalCommand is the non-sensitive boot-recovery projection of one durable terminal intent.
type PendingTerminalCommand struct {
	ExecutionID  string
	LoopRunID    string
	SessionID    string
	Phase        TerminalCommandPhase
	StopRequired bool
}

// TerminalRecoveryDisposition classifies daemon-observed session state during boot stop-receipt replay.
type TerminalRecoveryDisposition string

const (
	TerminalRecoveryResumeStop   TerminalRecoveryDisposition = "resume_stop"
	TerminalRecoveryStopObserved TerminalRecoveryDisposition = "stop_observed"
	TerminalRecoveryAmbiguous    TerminalRecoveryDisposition = "ambiguous"
)

// TerminalRecoveryEvidence carries daemon-observed session state for one pending terminal command.
type TerminalRecoveryEvidence struct {
	ExecutionID string
	SessionID   string
	State       string
	Disposition TerminalRecoveryDisposition
}

func (e TerminalRecoveryEvidence) validate() error {
	if strings.TrimSpace(e.ExecutionID) == "" {
		return fmt.Errorf("%w: terminal recovery execution id is required", ErrValidation)
	}
	if err := validateReferenceSize(e.ExecutionID, "terminal_recovery.execution_id"); err != nil {
		return err
	}
	if err := validateReferenceSize(e.SessionID, "terminal_recovery.session_id"); err != nil {
		return err
	}
	if err := validateReferenceSize(e.State, "terminal_recovery.session_state"); err != nil {
		return err
	}
	switch e.Disposition {
	case TerminalRecoveryResumeStop, TerminalRecoveryStopObserved, TerminalRecoveryAmbiguous:
		return nil
	default:
		return fmt.Errorf("%w: invalid terminal recovery disposition %q", ErrValidation, e.Disposition)
	}
}

// ExecuteTerminalCommand reserves a durable terminal intent, performs any required session stop
// through admitted -> stop_requested -> stop_confirmed, consumes the intent atomically, and
// publishes post-commit lifecycle hooks.
func (s *Service) ExecuteTerminalCommand(
	ctx context.Context,
	candidate TerminalCommand,
) (TerminalCommandSettlement, error) {
	if s.terminalCommands == nil {
		return TerminalCommandSettlement{}, fmt.Errorf("%w: terminal command store is unavailable", ErrValidation)
	}
	command, inserted, err := s.terminalCommands.ReserveTerminalCommand(ctx, candidate)
	if err != nil {
		return TerminalCommandSettlement{}, err
	}
	if !command.SameIntent(candidate) {
		return TerminalCommandSettlement{}, fmt.Errorf(
			"%w: execution %q already has a different terminal intent",
			ErrTerminalCommandInProgress,
			candidate.ExecutionID(),
		)
	}
	if command.StopRequired() {
		if s.sessionStopper == nil {
			if inserted {
				return TerminalCommandSettlement{}, errors.Join(
					fmt.Errorf("%w: execution session stopper is unavailable", ErrValidation),
					s.releaseTerminalCommandAfterFailure(ctx, command),
				)
			}
			return TerminalCommandSettlement{}, fmt.Errorf(
				"%w: execution session stopper is unavailable",
				ErrValidation,
			)
		}
		command, err = s.stopAdmittedTerminalCommand(ctx, command, false)
		if err != nil {
			return TerminalCommandSettlement{}, err
		}
	}
	settlementCtx := ctx
	settlementCancel := func() {}
	if command.Phase() == TerminalCommandPhaseStopConfirmed {
		settlementCtx, settlementCancel = terminalCommandDurabilityContext(ctx)
	}
	defer settlementCancel()
	settlement, err := s.terminalCommands.ConsumeTerminalCommand(settlementCtx, command)
	if err != nil {
		return TerminalCommandSettlement{}, err
	}
	s.publishTerminalCommandSettlement(settlementCtx, &settlement)
	return settlement, nil
}

// ListPendingTerminalCommands returns non-sensitive pending terminal intents for boot replay
// before claims start.
func (s *Service) ListPendingTerminalCommands(
	ctx context.Context,
	principal actor.Context,
) ([]PendingTerminalCommand, error) {
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	if s.terminalCommands == nil {
		return nil, fmt.Errorf("%w: terminal command store is unavailable", ErrValidation)
	}
	commands, err := s.terminalCommands.ListTerminalCommands(ctx)
	if err != nil {
		return nil, err
	}
	pending := make([]PendingTerminalCommand, 0, len(commands))
	for _, command := range commands {
		pending = append(pending, PendingTerminalCommand{
			ExecutionID:  command.ExecutionID(),
			LoopRunID:    command.LoopRunID(),
			SessionID:    command.Fence().SessionID(),
			Phase:        command.Phase(),
			StopRequired: command.StopRequired(),
		})
	}
	return pending, nil
}

// RecoverTerminalCommandOnBoot replays one pending stop-receipt / terminal intent on boot
// before generic active-execution recovery or claims begin.
func (s *Service) RecoverTerminalCommandOnBoot(
	ctx context.Context,
	evidence TerminalRecoveryEvidence,
	principal actor.Context,
) (*Execution, error) {
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	if s.terminalCommands == nil {
		return nil, fmt.Errorf("%w: terminal command store is unavailable", ErrValidation)
	}
	if err := evidence.validate(); err != nil {
		return nil, err
	}
	command, err := s.loadTerminalCommandForBoot(ctx, strings.TrimSpace(evidence.ExecutionID))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(evidence.SessionID) != command.Fence().SessionID() {
		return nil, fmt.Errorf(
			"%w: session evidence for execution %q does not match its terminal command",
			ErrInvalidStatusTransition,
			command.ExecutionID(),
		)
	}
	if command.StopRequired() && command.Phase() != TerminalCommandPhaseStopConfirmed {
		switch evidence.Disposition {
		case TerminalRecoveryResumeStop:
			if s.sessionStopper == nil {
				return nil, fmt.Errorf("%w: execution session stopper is unavailable", ErrValidation)
			}
			command, err = s.stopAdmittedTerminalCommand(ctx, command, true)
		case TerminalRecoveryStopObserved:
			command, err = s.markObservedStopConfirmed(ctx, command)
		case TerminalRecoveryAmbiguous:
			return nil, fmt.Errorf(
				"%w: session state %q is ambiguous for terminal execution %q",
				ErrTerminalCommandInProgress,
				evidence.State,
				command.ExecutionID(),
			)
		}
		if err != nil {
			return nil, err
		}
	} else if !command.StopRequired() && evidence.Disposition != TerminalRecoveryStopObserved {
		return nil, fmt.Errorf(
			"%w: terminal execution %q without a stop requires observed-stop recovery",
			ErrValidation,
			command.ExecutionID(),
		)
	}
	settlementCtx, cancel := terminalCommandDurabilityContext(ctx)
	defer cancel()
	settlement, err := s.terminalCommands.ConsumeTerminalCommand(settlementCtx, command)
	if err != nil {
		return nil, err
	}
	s.publishTerminalCommandSettlement(settlementCtx, &settlement)
	return &settlement.Execution, nil
}

func (s *Service) loadTerminalCommandForBoot(ctx context.Context, executionID string) (TerminalCommand, error) {
	commands, err := s.terminalCommands.ListTerminalCommands(ctx)
	if err != nil {
		return TerminalCommand{}, err
	}
	for _, command := range commands {
		if command.ExecutionID() == executionID {
			return command, nil
		}
	}
	return TerminalCommand{}, fmt.Errorf("%w: no pending terminal command for execution %q", ErrNotFound, executionID)
}

func (s *Service) stopAdmittedTerminalCommand(
	ctx context.Context,
	command TerminalCommand,
	resumeStopRequested bool,
) (TerminalCommand, error) {
	switch command.Phase() {
	case TerminalCommandPhaseAdmitted:
		var err error
		command, err = s.terminalCommands.AdvanceTerminalCommandPhase(
			ctx,
			command,
			TerminalCommandPhaseStopRequested,
			s.now().UTC(),
		)
		if err != nil {
			return TerminalCommand{}, err
		}
	case TerminalCommandPhaseStopRequested:
		if !resumeStopRequested {
			return TerminalCommand{}, fmt.Errorf(
				"%w: stop is already in progress for execution %q",
				ErrTerminalCommandInProgress,
				command.ExecutionID(),
			)
		}
	case TerminalCommandPhaseStopConfirmed:
		return command, nil
	default:
		return TerminalCommand{}, fmt.Errorf(
			"%w: execution %q has terminal command phase %q",
			ErrValidation,
			command.ExecutionID(),
			command.Phase(),
		)
	}
	if err := s.sessionStopper.StopExecutionSession(
		ctx,
		command.Fence().SessionID(),
		command.StopReason(),
	); err != nil {
		return TerminalCommand{}, err
	}
	durabilityCtx, cancel := terminalCommandDurabilityContext(ctx)
	defer cancel()
	confirmed, err := s.terminalCommands.AdvanceTerminalCommandPhase(
		durabilityCtx,
		command,
		TerminalCommandPhaseStopConfirmed,
		s.now().UTC(),
	)
	if err != nil {
		return TerminalCommand{}, fmt.Errorf("execution: persist confirmed stop for %q: %w", command.ExecutionID(), err)
	}
	return confirmed, nil
}

func (s *Service) markObservedStopConfirmed(ctx context.Context, command TerminalCommand) (TerminalCommand, error) {
	if command.Phase() == TerminalCommandPhaseStopConfirmed {
		return command, nil
	}
	var err error
	if command.Phase() == TerminalCommandPhaseAdmitted {
		command, err = s.terminalCommands.AdvanceTerminalCommandPhase(
			ctx,
			command,
			TerminalCommandPhaseStopRequested,
			s.now().UTC(),
		)
		if err != nil {
			return TerminalCommand{}, err
		}
	}
	durabilityCtx, cancel := terminalCommandDurabilityContext(ctx)
	defer cancel()
	return s.terminalCommands.AdvanceTerminalCommandPhase(
		durabilityCtx,
		command,
		TerminalCommandPhaseStopConfirmed,
		s.now().UTC(),
	)
}

func (s *Service) releaseTerminalCommandAfterFailure(ctx context.Context, command TerminalCommand) error {
	durabilityCtx, cancel := terminalCommandDurabilityContext(ctx)
	defer cancel()
	if err := s.terminalCommands.ReleaseTerminalCommand(durabilityCtx, command); err != nil {
		return fmt.Errorf("execution: release failed terminal command for %q: %w", command.ExecutionID(), err)
	}
	return nil
}

func (s *Service) publishTerminalCommandSettlement(ctx context.Context, settlement *TerminalCommandSettlement) {
	if settlement == nil {
		return
	}
	at := s.now().UTC()
	principal := settlement.Command.Actor()
	switch settlement.Command.Kind() {
	case TerminalCommandCompleted:
		mutation := &TerminalMutation{
			previous:   settlement.Execution.Lease(),
			status:     StatusCompleted,
			result:     settlement.Command.ResultPayload(),
			tokensUsed: settlement.Execution.TokensUsed,
			at:         at,
			principal:  principal,
		}
		if err := s.publishTerminal(ctx, mutation); err != nil {
			s.logger.WarnContext(ctx, "execution: terminal command completed hook failed",
				"execution_id", settlement.Execution.ID, "error", err)
		}
	case TerminalCommandFailed:
		failure := Failure{Error: settlement.Execution.Error}
		if f := settlement.Command.FailureIntent(); f != nil {
			failure = *f
		}
		mutation := &TerminalMutation{
			previous:   settlement.Execution.Lease(),
			status:     StatusFailed,
			failure:    failure,
			tokensUsed: settlement.Execution.TokensUsed,
			at:         at,
			principal:  principal,
		}
		if err := s.publishTerminal(ctx, mutation); err != nil {
			s.logger.WarnContext(ctx, "execution: terminal command failed hook failed",
				"execution_id", settlement.Execution.ID, "error", err)
		}
		if audit := settlement.Command.RecoveryAudit(); audit != nil {
			s.publishLeaseRecovered(
				ctx,
				&settlement.Execution,
				audit.PreviousStatus,
				audit.PreviousSessionID,
				settlement.Command.Fence().LeaseUntil(),
				string(audit.Action),
				audit.Reason,
				at,
				principal,
			)
		}
	}
}

func terminalCommandDurabilityContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), terminalCommandDurabilityTimeout)
}
