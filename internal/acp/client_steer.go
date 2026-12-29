package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/config"
)

type SteerResult struct {
	Attempt    SteerAttempt
	Completion <-chan error
}

type SteerAttempt string

const (
	SteerAttemptInjected         SteerAttempt = "injected"
	SteerAttemptPendingInjection SteerAttempt = "pending_injection"
	SteerAttemptUnsupported      SteerAttempt = "unsupported"
)

var ErrSteerTurnMismatch = errors.New("acp: steer target is no longer the active turn")

type wireSteerResponse struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

func (d *Driver) Steer(
	ctx context.Context,
	proc *AgentProcess,
	turnID, text string,
	attachments []PromptAttachment,
) (SteerResult, error) {
	if ctx == nil {
		return SteerResult{Attempt: SteerAttemptUnsupported}, errors.New("acp: steer context is required")
	}
	if proc == nil || proc.conn == nil {
		return SteerResult{Attempt: SteerAttemptUnsupported}, errProcessConnectionUninitialized
	}
	if strings.TrimSpace(text) == "" && len(attachments) == 0 {
		return SteerResult{Attempt: SteerAttemptUnsupported}, errors.New("acp: steer text or attachments are required")
	}
	active := proc.currentPrompt()
	if active == nil {
		return SteerResult{Attempt: SteerAttemptUnsupported}, ErrSteerTurnMismatch
	}
	active.steerMu.Lock()
	defer active.steerMu.Unlock()
	if active.finishing.Load() || proc.currentPrompt() != active || active.turnID != turnID {
		return SteerResult{Attempt: SteerAttemptUnsupported}, ErrSteerTurnMismatch
	}
	caps := proc.promptCaps()
	capability := caps.SteerCapability
	if capability != config.SteerCapabilityExtension && capability != config.SteerCapabilityConcurrentPrompt {
		return SteerResult{Attempt: SteerAttemptUnsupported}, nil
	}
	blocks, err := attachmentContentBlocks(attachments, caps)
	if err != nil {
		return SteerResult{Attempt: SteerAttemptUnsupported}, err
	}
	if strings.TrimSpace(text) != "" {
		blocks = append([]acpsdk.ContentBlock{acpsdk.TextBlock(text)}, blocks...)
	}
	request := acpsdk.PromptRequest{
		SessionId: acpsdk.SessionId(proc.SessionID),
		Prompt:    blocks,
	}
	if capability == config.SteerCapabilityConcurrentPrompt {
		return d.steerConcurrentPrompt(proc, active, request)
	}

	// Keep idle fallback host-owned so a provider cannot create an untracked detached turn.
	request.Meta = acpsdk.Meta{"steering": json.RawMessage(`{"idleBehavior":"promptRequired"}`)}
	response, err := proc.sendControlRequest[wireSteerResponse](ctx, steerExtensionMethod, request)
	if err != nil {
		return SteerResult{Attempt: SteerAttemptUnsupported}, fmt.Errorf("acp: steer extension: %w", err)
	}
	switch response.Outcome {
	case "injected":
		return SteerResult{Attempt: SteerAttemptInjected}, nil
	case "pending_injection":
		return SteerResult{Attempt: SteerAttemptPendingInjection}, nil
	case "promptRequired":
		return SteerResult{Attempt: SteerAttemptUnsupported}, ErrSteerTurnMismatch
	case "failed":
		return SteerResult{Attempt: SteerAttemptUnsupported}, nil
	default:
		return SteerResult{Attempt: SteerAttemptUnsupported}, fmt.Errorf(
			"acp: unsupported steering outcome %q", response.Outcome,
		)
	}
}
