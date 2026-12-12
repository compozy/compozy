package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// prepareSurfaceAction admits a surface action and returns its conversation
// lock release. Non-surface prompts return a no-op release.
func (m *Manager) prepareSurfaceAction(
	ctx context.Context,
	id string,
	opts SendPromptOpts,
) (func(), error) {
	if opts.SurfaceAction == nil {
		return func() {}, nil
	}
	if !humanPromptCaller(opts.Caller) || opts.Caller.AppIngress {
		return nil, errors.New("session: surface actions require a human caller")
	}
	if opts.AllowCommands || opts.InstanceTarget != nil {
		return nil, errors.New("session: surface actions cannot target commands or agent instances")
	}
	release, err := m.lockSurfaces(ctx, id)
	if err != nil {
		return nil, err
	}
	return release, nil
}

func validateCommandIngress(allowCommands bool, caller PromptCaller) error {
	if !allowCommands {
		return nil
	}
	if err := caller.Validate(); err != nil {
		return fmt.Errorf("session: authorize slash commands: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(caller.Kind), "human") {
		return errors.New("session: slash commands require human operator ingress")
	}
	return nil
}

// agentBusyInputMode keeps another session from canceling the target's active turn.
func agentBusyInputMode(mode BusyInputMode) BusyInputMode {
	if mode == BusyInputModeInterrupt {
		return BusyInputModeSteer
	}
	return mode
}

func (m *Manager) normalizeBusyInputMode(mode BusyInputMode) (BusyInputMode, error) {
	value := strings.TrimSpace(string(mode))
	if value == "" {
		value = m.busyInputDefaultMode()
	}
	switch BusyInputMode(value) {
	case BusyInputModeQueue, BusyInputModeInterrupt, BusyInputModeSteer:
		return BusyInputMode(value), nil
	default:
		return "", fmt.Errorf("session: invalid busy input mode %q", value)
	}
}

func (m *Manager) currentInputGeneration(ctx context.Context, sessionID string) (int64, error) {
	if m.inputQueue == nil {
		return 0, nil
	}
	return m.inputQueue.CurrentGeneration(ctx, sessionID)
}

func queueEntryEvidence(entryID string, generation int64, status string, mode string, position int) map[string]any {
	evidence := map[string]any{
		promptEvidenceQueueEntryIDKey:    entryID,
		promptEvidenceQueueGenerationKey: generation,
		"queue_status":                   status,
		"mode":                           mode,
	}
	if position > 0 {
		evidence["queue_position"] = position
	}
	return evidence
}
