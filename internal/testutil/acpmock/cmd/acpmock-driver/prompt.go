package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/acpwire"
)

// Record text block identity without copying attachment contents to diagnostics.
func promptTextDigests(blocks []acpsdk.ContentBlock) []string {
	var digests []string
	for _, block := range blocks {
		var value string
		switch {
		case block.Resource != nil && block.Resource.Resource.TextResourceContents != nil:
			value = block.Resource.Resource.TextResourceContents.Text
		case block.Text != nil:
			value = block.Text.Text
		default:
			continue
		}
		digests = append(digests, fmt.Sprintf("%x", sha256.Sum256([]byte(value))))
	}
	return digests
}

func (a *mockAgent) Prompt(ctx context.Context, params acpsdk.PromptRequest) (acpsdk.PromptResponse, error) {
	sessionID := strings.TrimSpace(string(params.SessionId))
	if sessionID == "" {
		return acpsdk.PromptResponse{}, errors.New("sessionId is required")
	}
	a.ensurePromptSession(sessionID)
	if err := a.writeProtocolDiagnostics(acpsdk.AgentMethodSessionPrompt, sessionID, "", ""); err != nil {
		return acpsdk.PromptResponse{}, err
	}
	if err := a.verifyProviderRoute(ctx); err != nil {
		return acpsdk.PromptResponse{}, err
	}

	promptMeta, err := decodePromptMeta(params.Meta)
	if err != nil {
		return acpsdk.PromptResponse{}, err
	}

	prompt := extractPromptText(params.Prompt)
	turn, promptIndex, err := a.selectTurn(sessionID, prompt, promptMeta)
	if err != nil {
		return acpsdk.PromptResponse{}, err
	}

	record := acpmock.DiagnosticsRecord{
		AgentName:         a.agent.Name,
		SessionID:         sessionID,
		PromptIndex:       promptIndex,
		Prompt:            prompt,
		PromptTextDigests: promptTextDigests(params.Prompt),
		PromptMeta:        promptMeta,
		TurnName:          strings.TrimSpace(turn.Name),
		Match:             turn.Match.Normalize(),
		Steps:             make([]acpmock.DiagnosticsStep, 0, len(turn.Steps)),
	}

	cancelled, err := a.executePromptSteps(ctx, sessionID, prompt, turn.Steps, &record)
	if err != nil {
		return acpsdk.PromptResponse{}, err
	}
	if cancelled {
		return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonCancelled}, nil
	}

	if err := a.writeDiagnostics(record); err != nil {
		return acpsdk.PromptResponse{}, err
	}
	if err := a.sendUsageUpdates(ctx, sessionID, turn.UsageUpdates); err != nil {
		return acpsdk.PromptResponse{}, err
	}
	reason := stopReason(turn.StopReason)
	if usage := promptResponseUsage(turn); usage != nil {
		return acpwire.PromptResponse(reason, *usage)
	}
	return acpsdk.PromptResponse{StopReason: reason}, nil
}

func (a *mockAgent) executePromptSteps(
	ctx context.Context,
	sessionID string,
	prompt string,
	steps []acpmock.Step,
	record *acpmock.DiagnosticsRecord,
) (bool, error) {
	promptCtx, cancelPrompt := context.WithCancel(ctx)
	defer cancelPrompt()

	for _, step := range steps {
		if err := expandAutomationEventKey(prompt, &step); err != nil {
			return false, err
		}
		stepCtx, cancelStep, cancelID := a.stepContext(promptCtx, sessionID, step)
		entry, execErr := a.executeStep(stepCtx, acpsdk.SessionId(sessionID), step)
		if cancelStep != nil {
			a.clearPromptCancel(sessionID, cancelID)
			cancelStep()
		}
		if execErr != nil {
			if entry.Kind == "" {
				entry.Kind = acpmock.StepKind("error")
			}
			if strings.TrimSpace(entry.Error) == "" {
				entry.Error = execErr.Error()
			}
			record.Steps = append(record.Steps, entry)
			if diagErr := a.writeDiagnostics(*record); diagErr != nil {
				return false, diagErr
			}
			if errors.Is(execErr, context.Canceled) {
				return true, nil
			}
			return false, execErr
		}
		record.Steps = append(record.Steps, entry)
	}
	return false, nil
}

func expandAutomationEventKey(prompt string, step *acpmock.Step) error {
	const placeholder = "{{automation_event_key}}"
	if step.Kind != acpmock.StepKindAssistant || !strings.Contains(step.Text, placeholder) {
		return nil
	}
	_, tail, found := strings.Cut(prompt, `"key":"automation_event:`)
	id, _, complete := strings.Cut(tail, `"`)
	if !found || !complete || id == "" {
		return errors.New("acpmock: the prompt has no automation event key")
	}
	step.Text = strings.ReplaceAll(step.Text, placeholder, "automation_event:"+id)
	return nil
}

func (a *mockAgent) ensurePromptSession(sessionID string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	session := a.sessions[sessionID]
	if session == nil {
		session = a.newSessionState()
		a.sessions[sessionID] = session
	}
	session.steerAccepted = make(chan struct{})
}

func (a *mockAgent) stepContext(
	promptCtx context.Context,
	sessionID string,
	step acpmock.Step,
) (context.Context, context.CancelFunc, uint64) {
	if !stepAcceptsExternalCancel(step) {
		return promptCtx, nil, 0
	}
	stepCtx, cancelStep := context.WithCancel(promptCtx)
	cancelID := a.registerPromptCancel(sessionID, cancelStep)
	return stepCtx, cancelStep, cancelID
}

func stepAcceptsExternalCancel(step acpmock.Step) bool {
	switch step.Kind {
	case acpmock.StepKindCommand, acpmock.StepKindNativeToolCall:
		return true
	case acpmock.StepKindDriverControl:
		return step.DriverControl.Action == acpmock.DriverControlBlockUntilCancel
	default:
		return false
	}
}

func (a *mockAgent) registerPromptCancel(sessionID string, cancel context.CancelFunc) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()

	session := a.sessions[sessionID]
	if session == nil {
		session = a.newSessionState()
		a.sessions[sessionID] = session
	}
	a.nextCancel++
	cancelID := a.nextCancel
	session.activePromptCancel = cancel
	session.activePromptCancelID = cancelID
	return cancelID
}

func (a *mockAgent) clearPromptCancel(sessionID string, cancelID uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if session := a.sessions[sessionID]; session != nil && session.activePromptCancelID == cancelID {
		session.activePromptCancel = nil
		session.activePromptCancelID = 0
	}
}

func (a *mockAgent) selectTurn(
	sessionID string,
	prompt string,
	promptMeta acp.PromptMeta,
) (acpmock.TurnFixture, int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	session := a.sessions[sessionID]
	if session == nil {
		session = a.newSessionState()
		a.sessions[sessionID] = session
	}
	promptIndex := session.PromptCount + 1
	turn, err := a.agent.SelectTurn(prompt, promptMeta)
	if err != nil {
		return acpmock.TurnFixture{}, promptIndex, err
	}
	session.PromptCount = promptIndex
	return turn, promptIndex, nil
}

func (a *mockAgent) executeStep(
	ctx context.Context,
	sessionID acpsdk.SessionId,
	step acpmock.Step,
) (acpmock.DiagnosticsStep, error) {
	switch step.Kind {
	case acpmock.StepKindAssistant:
		return a.emitTextChunks(ctx, sessionID, acpsdk.UpdateAgentMessageText, step)
	case acpmock.StepKindThought:
		return a.emitTextChunks(ctx, sessionID, acpsdk.UpdateAgentThoughtText, step)
	case acpmock.StepKindNativeToolCall:
		return a.callNativeTool(ctx, sessionID, step)
	case acpmock.StepKindToolCall:
		return a.emitToolCall(ctx, sessionID, step)
	case acpmock.StepKindPermission:
		return a.requestPermission(ctx, sessionID, step)
	case acpmock.StepKindCommand:
		return a.executeCommandCommand(ctx, sessionID, step)
	case acpmock.StepKindDriverControl:
		if step.DriverControl != nil && step.DriverControl.Action == acpmock.DriverControlWaitForSteer {
			a.mu.Lock()
			signal := a.sessions[string(sessionID)].steerAccepted
			a.mu.Unlock()
			entry := acpmock.DiagnosticsStep{Kind: step.Kind, DriverAction: step.DriverControl.Action}
			select {
			case <-ctx.Done():
				return entry, ctx.Err()
			case <-signal:
				return entry, nil
			}
		}
		return a.executeDriverControl(ctx, step)
	default:
		return acpmock.DiagnosticsStep{}, fmt.Errorf("unsupported step kind %s", step.Kind)
	}
}

func (a *mockAgent) emitTextChunks(
	ctx context.Context,
	sessionID acpsdk.SessionId,
	update func(string) acpsdk.SessionUpdate,
	step acpmock.Step,
) (acpmock.DiagnosticsStep, error) {
	if step.BurstCount > 0 {
		return a.emitTextBurst(ctx, sessionID, update, step)
	}
	chunks := normalizedChunks(step)
	for _, chunk := range chunks {
		if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: sessionID,
			Update:    update(chunk),
		}); err != nil {
			return acpmock.DiagnosticsStep{}, err
		}
		if err := pauseForDelivery(ctx); err != nil {
			return acpmock.DiagnosticsStep{}, err
		}
	}
	return acpmock.DiagnosticsStep{Kind: step.Kind, Text: strings.Join(chunks, "")}, nil
}

func (a *mockAgent) emitToolCall(
	ctx context.Context,
	sessionID acpsdk.SessionId,
	step acpmock.Step,
) (acpmock.DiagnosticsStep, error) {
	toolCallID := acpsdk.ToolCallId(strings.TrimSpace(step.ToolCallID))
	title := strings.TrimSpace(step.Title)

	startOpts := []acpsdk.ToolCallStartOpt{
		acpsdk.WithStartKind(toolKind(step.ToolKind, acpsdk.ToolKindOther)),
		acpsdk.WithStartStatus(acpsdk.ToolCallStatusPending),
	}
	if locations := toolLocations(step.Path); len(locations) > 0 {
		startOpts = append(startOpts, acpsdk.WithStartLocations(locations))
	}
	if json.Valid(step.RawInput) {
		startOpts = append(startOpts, acpsdk.WithStartRawInput(step.RawInput))
	}

	if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
		SessionId: sessionID,
		Update:    acpsdk.StartToolCall(toolCallID, title, startOpts...),
	}); err != nil {
		return acpmock.DiagnosticsStep{}, err
	}
	if err := pauseForDelivery(ctx); err != nil {
		return acpmock.DiagnosticsStep{}, err
	}

	finalStatus := strings.TrimSpace(step.Status)
	hasRawOutput := json.Valid(step.RawOutput)
	hasFinalUpdate := finalStatus != "" || strings.TrimSpace(step.ContentText) != "" || hasRawOutput
	if hasFinalUpdate {
		updateOpts := make([]acpsdk.ToolCallUpdateOpt, 0, 4)
		if finalStatus != "" {
			updateOpts = append(updateOpts, acpsdk.WithUpdateStatus(acpsdk.ToolCallStatus(finalStatus)))
		}
		if title != "" {
			updateOpts = append(updateOpts, acpsdk.WithUpdateTitle(title))
		}
		if text := strings.TrimSpace(step.ContentText); text != "" {
			updateOpts = append(updateOpts, acpsdk.WithUpdateContent(textToolContent(text)))
		}
		if hasRawOutput {
			updateOpts = append(updateOpts, acpsdk.WithUpdateRawOutput(step.RawOutput))
		}
		if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: sessionID,
			Update:    acpsdk.UpdateToolCall(toolCallID, updateOpts...),
		}); err != nil {
			return acpmock.DiagnosticsStep{}, err
		}
		if err := pauseForDelivery(ctx); err != nil {
			return acpmock.DiagnosticsStep{}, err
		}
	}

	return acpmock.DiagnosticsStep{
		Kind:       acpmock.StepKindToolCall,
		ToolCallID: string(toolCallID),
	}, nil
}

func (a *mockAgent) requestPermission(
	ctx context.Context,
	sessionID acpsdk.SessionId,
	step acpmock.Step,
) (acpmock.DiagnosticsStep, error) {
	title := strings.TrimSpace(step.Title)
	if title == "" {
		title = "permission request"
	}
	call := acpsdk.ToolCallUpdate{
		ToolCallId: acpsdk.ToolCallId(strings.TrimSpace(step.ToolCallID)),
		Title:      acpsdk.PatchSet(title),
		Kind:       acpsdk.PatchSet(toolKind(step.ToolKind, acpsdk.ToolKindOther)),
		Status:     acpsdk.PatchSet(toolStatus(step.Status, acpsdk.ToolCallStatusPending)),
	}
	if locations := toolLocations(step.Path); len(locations) > 0 {
		call.Locations = acpsdk.PatchSet(locations)
	}
	if json.Valid(step.RawInput) {
		call.RawInput = acpsdk.PatchSet(step.RawInput)
	}
	if json.Valid(step.RawOutput) {
		call.RawOutput = acpsdk.PatchSet(step.RawOutput)
	}
	response, err := a.conn.RequestPermission(ctx, acpsdk.RequestPermissionRequest{
		SessionId: sessionID,
		Options:   defaultPermissionOptions(),
		ToolCall:  call,
	})
	if err != nil {
		return acpmock.DiagnosticsStep{}, err
	}

	decision := selectedDecision(response)
	if expected := strings.TrimSpace(step.ExpectDecision); expected != "" && decision != expected {
		return acpmock.DiagnosticsStep{}, fmt.Errorf(
			"permission decision %s did not match expected %s",
			decision,
			expected,
		)
	}

	text := strings.TrimSpace(step.EmitText)
	if step.EmitDecision {
		text = decision
	} else if len(step.DecisionText) > 0 {
		text = step.DecisionText[decision]
	}
	if text != "" {
		if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: sessionID,
			Update:    acpsdk.UpdateAgentMessageText(text),
		}); err != nil {
			return acpmock.DiagnosticsStep{}, err
		}
		if err := pauseForDelivery(ctx); err != nil {
			return acpmock.DiagnosticsStep{}, err
		}
	}

	return acpmock.DiagnosticsStep{
		Kind:       acpmock.StepKindPermission,
		ToolCallID: strings.TrimSpace(step.ToolCallID),
		Decision:   decision,
	}, nil
}

func (a *mockAgent) sendUsageUpdates(ctx context.Context, sessionID string, updates []acpmock.UsageUpdate) error {
	for _, update := range updates {
		if update.Used < 0 || update.Size < 0 {
			if err := a.sendInvalidUsage(ctx, sessionID, update); err != nil {
				return err
			}
			continue
		}
		meta, err := acpsdk.NewMeta(update.Meta)
		if err != nil {
			return err
		}
		if err := a.conn.SessionUpdate(
			ctx,
			acpsdk.SessionNotification{
				SessionId: acpsdk.SessionId(sessionID),
				Update: acpsdk.SessionUpdate{
					UsageUpdate: &acpsdk.SessionUsageUpdate{
						SessionUpdate: "usage_update",
						Used:          uint64(update.Used),
						Size:          uint64(update.Size),
						Meta:          meta,
					},
				},
			},
		); err != nil {
			return err
		}
	}
	return nil
}
