package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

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
