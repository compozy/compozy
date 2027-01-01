package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type permissionAttentionPayload struct {
	ToolInput json.RawMessage `json:"tool_input"`
	RequestID string          `json:"request_id"`
	ToolID    string          `json:"tool_id"`
	Options   []struct {
		Decision string `json:"decision"`
	} `json:"options"`
	ToolCall struct {
		Title     string            `json:"title"`
		Kind      string            `json:"kind"`
		Locations []json.RawMessage `json:"locations"`
	} `json:"tool_call"`
}

// PendingInteractionActorOperator identifies an explicit response without a more specific actor.
const PendingInteractionActorOperator = "operator"

func (m *Manager) applyAttentionAgentEvent(ctx context.Context, target *Session, event acp.AgentEvent) (bool, error) {
	if target == nil || event.Type != acp.EventTypePermission {
		return false, nil
	}
	target.interactionLifecycleMu.Lock()
	commit, handled, err := m.commitApplyAttentionAgentEvent(ctx, target, event)
	target.interactionLifecycleMu.Unlock()
	if err == nil && commit.Interaction != nil {
		m.publishAttentionCommit(ctx, target.ID, commit)
	}
	return handled, err
}

func (m *Manager) commitApplyAttentionAgentEvent(
	ctx context.Context,
	target *Session,
	event acp.AgentEvent,
) (store.SessionAttentionCommit, bool, error) {
	if target == nil || event.Type != acp.EventTypePermission {
		return store.SessionAttentionCommit{}, false, nil
	}
	requestID := strings.TrimSpace(event.RequestIDValue())
	if requestID == "" {
		return store.SessionAttentionCommit{}, false, errors.New("session: permission event request id is required")
	}
	if strings.TrimSpace(event.Decision) == "" {
		commit, err := m.applyPendingPermissionEvent(ctx, target, event, requestID)
		return commit, err == nil, err
	}
	interaction := pendingInteractionByProviderRequest(
		target.Info(),
		store.PendingInteractionKindPermission,
		requestID,
	)
	if interaction == nil || interaction.TurnID != event.TurnID ||
		(!event.Timestamp.IsZero() && event.Timestamp.Before(interaction.CreatedAt)) {
		return store.SessionAttentionCommit{}, false, nil
	}
	if event.Decision == string(acp.PermissionDecisionCanceled) && m.daemonShuttingDown() {
		commit, err := m.commitRestartInteraction(ctx, *interaction)
		return commit, err == nil, err
	}
	resolvedBy := strings.TrimSpace(event.ResolvedByValue())
	if resolvedBy == "" {
		resolvedBy = runtimeChangedEvidenceProviderKey
	}
	resolution := event.Decision
	status := store.PendingInteractionStatusResolved
	if resolvedBy == runtimeActivityKindTimeout {
		status = store.PendingInteractionStatusTimedOut
	}
	if event.Decision == string(acp.PermissionDecisionCanceled) {
		status = store.PendingInteractionStatusCanceled
		if resolvedBy == "timeout" {
			status = store.PendingInteractionStatusTimedOut
		}
		if resolvedBy == runtimeChangedEvidenceProviderKey &&
			target.Info().State != StateStopping && target.Info().State != StateStopped {
			status = store.PendingInteractionStatusTimedOut
			resolution = "expired-by-provider"
		}
	}
	commit, err := m.commitTransitionPendingInteraction(ctx, interaction.SessionID, store.PendingInteractionTransition{
		InteractionID: interaction.InteractionID,
		Status:        status,
		Resolution:    resolution,
		ResolvedBy:    resolvedBy,
		Resolver:      event.Resolver(),
		At:            event.Timestamp,
	})
	return commit, err == nil, err
}

func permissionInteractionPayload(event acp.AgentEvent) (store.PendingInteractionPayload, string) {
	payload := store.PendingInteractionPayload{Action: event.Action, Resource: event.Resource}
	title := strings.TrimSpace(event.Title)
	if len(event.Raw) == 0 {
		return payload, title
	}
	var raw permissionAttentionPayload
	if err := json.Unmarshal(event.Raw, &raw); err != nil {
		return payload, title
	}
	if title == "" {
		title = strings.TrimSpace(raw.ToolCall.Title)
	}
	payload.ToolID = strings.TrimSpace(raw.ToolID)
	payload.ToolKind = strings.TrimSpace(raw.ToolCall.Kind)
	input := raw.ToolInput
	for _, option := range raw.Options {
		payload.Decisions = append(payload.Decisions, option.Decision)
		if option.Decision == string(acp.PermissionDecisionAllowSession) && payload.ToolID != "" {
			if reach, action := pendingReach(raw.ToolInput); reach != nil {
				payload.Reach, input = reach, action
			}
		}
	}
	payload.Input = pendingActionInput(input)
	// Without an input, the title is the only description of the action.
	if len(payload.Input.Fields) == 0 && len(title) > store.PendingInteractionTitleMaxBytes ||
		len(raw.ToolCall.Locations) > 1 {
		payload.Input.Complete = false
	}
	return payload, title
}

func (m *Manager) applyClarifyAttentionEvent(
	ctx context.Context,
	target *Session,
	event toolspkg.ClarifyEvent,
	askingScope toolspkg.Scope,
	deliverAnswer func(),
) (bool, bool, error) {
	target.interactionLifecycleMu.Lock()
	commit, queued, err := m.commitApplyClarifyAttentionEvent(ctx, target, event, askingScope)
	recorded := commit.Interaction != nil
	if err == nil && !recorded && event.Status == toolspkg.ClarifyStatusPending {
		recorded = pendingInteractionByProviderRequest(
			target.Info(), store.PendingInteractionKindClarify, strings.TrimSpace(event.Request.RequestID),
		) != nil
	}
	if deliverAnswer != nil && err == nil && commit.Interaction != nil &&
		commit.Interaction.Status == store.PendingInteractionStatusResolved {
		deliverAnswer()
	}
	target.interactionLifecycleMu.Unlock()
	if err == nil && commit.Interaction != nil {
		m.publishAttentionCommit(ctx, target.ID, commit)
		if event.Status == toolspkg.ClarifyStatusResolved &&
			commit.Interaction.Status != store.PendingInteractionStatusResolved {
			return recorded, false, toolspkg.ErrClarifyCanceled
		}
	}
	return recorded, queued, err
}

func (m *Manager) commitApplyClarifyAttentionEvent(
	ctx context.Context,
	target *Session,
	event toolspkg.ClarifyEvent,
	askingScope toolspkg.Scope,
) (store.SessionAttentionCommit, bool, error) {
	requestID := strings.TrimSpace(event.Request.RequestID)
	if event.Status == toolspkg.ClarifyStatusPending {
		commit, err := m.commitPendingClarification(ctx, target, event, requestID)
		return commit, false, err
	}
	info := target.Info()
	trackedAnswer := event.Status == toolspkg.ClarifyStatusResolved &&
		askingScope.RunID != "" && askingScope.Generation > 0
	interaction := pendingInteractionByProviderRequest(
		info,
		store.PendingInteractionKindClarify,
		requestID,
	)
	if interaction == nil {
		if trackedAnswer {
			return store.SessionAttentionCommit{}, false, toolspkg.ErrClarifyCanceled
		}
		return store.SessionAttentionCommit{}, false, nil
	}
	status, err := clarifyInteractionStatus(event.Status)
	if err != nil {
		return store.SessionAttentionCommit{}, false, err
	}
	transition := store.PendingInteractionTransition{
		InteractionID: interaction.InteractionID,
		Status:        status,
		At:            event.At,
		ResolvedBy:    event.ResolvedBy,
		Resolver:      event.Resolver,
	}
	if status == store.PendingInteractionStatusResolved {
		question := event.Request.AsQuestion()
		transition.Resolution = event.Answer.Resolution(question)
		transition.ResolvedBy = event.ResolvedBy
		// The stored resolution is display text; the winning indices are the
		// structured answer a competing answer must recover.
		transition.AnswerIndices = clarifyAnswerIndices(event.Answer)
		transition.AnswerText = clarifyAnswerText(event.Answer)
		transition.Answer = storedClarifyAnswer(*event.Answer)
		if trackedAnswer {
			if info.State == StateStopping || info.State == StateStopped {
				return store.SessionAttentionCommit{}, false, toolspkg.ErrClarifyCanceled
			}
			run, active := m.activePromptRunSnapshot(target.ID)
			sameRun := active && run.RunID == askingScope.RunID && run.Generation == askingScope.Generation
			if event.Request.Mode == toolspkg.ClarifyModeNonblocking || !sameRun {
				transition.ContinuationInput, err = m.prepareInteractionContinuation(
					ctx,
					*interaction,
					transition.Resolution,
				)
				if err != nil {
					return store.SessionAttentionCommit{}, false, err
				}
			}
		}
	}
	commit, err := m.commitTransitionPendingInteraction(ctx, interaction.SessionID, transition)
	queued := err == nil && transition.ContinuationInput != nil &&
		(commit.Outcome == store.PendingInteractionStatusResolved ||
			commit.Outcome == store.PendingInteractionOutcomeResolvedAfterRestart)
	return commit, queued, err
}

func (m *Manager) commitPendingClarification(
	ctx context.Context,
	target *Session,
	event toolspkg.ClarifyEvent,
	requestID string,
) (store.SessionAttentionCommit, error) {
	info := target.Info()
	if info.State == StateStopping || info.State == StateStopped {
		return store.SessionAttentionCommit{}, nil
	}
	if pendingInteractionByProviderRequest(info, store.PendingInteractionKindClarify, requestID) != nil {
		return store.SessionAttentionCommit{}, nil
	}
	turnID := target.CurrentTurnID()
	if turnID == "" {
		turnID = "clarify:" + requestID
	}
	commit, err := m.commitCreatePendingInteraction(ctx, store.PendingInteractionCreate{
		SessionID:         target.ID,
		Kind:              store.PendingInteractionKindClarify,
		ProviderRequestID: requestID,
		TurnID:            turnID,
		Title:             event.Request.Question,
		Payload:           clarifyStoredPayload(event.Request),
		CreatedAt:         event.At,
		ExpiresAt:         clarifyDeadline(event.Request.Deadline),
	})
	if errors.Is(err, store.ErrPendingInteractionConflict) {
		return store.SessionAttentionCommit{}, m.refreshPendingInteractions(ctx, target.ID)
	}
	return commit, err
}

func clarifyDeadline(deadline time.Time) *time.Time {
	if deadline.IsZero() {
		return nil
	}
	return new(deadline)
}

// clarifyAnswerIndices returns the indices a winning answer marked on a
// multiple question. A single-choice or text-only answer marks no set, so the
// stored payload keeps no indices for it.
func clarifyAnswerIndices(answer *toolspkg.ClarifyAnswer) []int {
	if answer == nil || len(answer.ChoiceIndices) == 0 {
		return nil
	}
	indices := make([]int, 0, len(answer.ChoiceIndices))
	for _, index := range answer.ChoiceIndices {
		if index < 0 {
			continue
		}
		indices = append(indices, index)
	}
	return indices
}

// clarifyAnswerText returns the winning answer's free-text companion.
func clarifyAnswerText(answer *toolspkg.ClarifyAnswer) string {
	if answer == nil {
		return ""
	}
	return strings.TrimSpace(answer.Text)
}

func clarifyInteractionStatus(status toolspkg.ClarifyStatus) (string, error) {
	switch status {
	case toolspkg.ClarifyStatusResolved:
		return store.PendingInteractionStatusResolved, nil
	case toolspkg.ClarifyStatusTimedOut:
		return store.PendingInteractionStatusTimedOut, nil
	case toolspkg.ClarifyStatusCanceled:
		return store.PendingInteractionStatusCanceled, nil
	default:
		return "", fmt.Errorf("session: unsupported clarification attention status %q", status)
	}
}

func pendingInteractionByProviderRequest(info *Info, kind string, requestID string) *store.PendingInteraction {
	if info == nil {
		return nil
	}
	for index := range info.PendingInteractions {
		interaction := &info.PendingInteractions[index]
		if interaction.Kind == kind && interaction.ProviderRequestID == requestID &&
			(interaction.Status == store.PendingInteractionStatusPending ||
				interaction.Status == store.PendingInteractionStatusOrphaned) {
			return new(*interaction)
		}
	}
	return nil
}

// pendingReach divides the input of a combined question into its place and its action.
func pendingReach(raw json.RawMessage) (*store.PendingReach, json.RawMessage) {
	var input struct {
		Agent         string          `json:"agent"`
		Place         string          `json:"place"`
		ComputerID    string          `json:"target_computer_id"`
		ComputerName  string          `json:"target_computer_name"`
		WorkspaceID   string          `json:"target_workspace_id"`
		WorkspaceName string          `json:"target_workspace_name"`
		SessionID     string          `json:"target_session_id"`
		SessionTitle  string          `json:"target_session_title"`
		Profile       string          `json:"target_profile"`
		AllProfiles   bool            `json:"all_profiles"`
		Action        json.RawMessage `json:"action"`
	}
	if err := json.Unmarshal(raw, &input); err != nil || input.Place == "" {
		return nil, nil
	}
	place := map[string]string{
		"label":           input.Place,
		"computer_id":     input.ComputerID,
		"computer_name":   input.ComputerName,
		"workspace_id":    input.WorkspaceID,
		"workspace_name":  input.WorkspaceName,
		sessionIDFieldKey: input.SessionID,
		"session_title":   input.SessionTitle,
		"profile_id":      input.Profile,
	}
	if input.AllProfiles {
		place["all_profiles"] = strconv.FormatBool(input.AllProfiles)
	}
	return &store.PendingReach{Agent: input.Agent, Place: place}, input.Action
}

// pendingActionInput keeps an input that is not an object under its own name, so no action is lost.
func pendingActionInput(raw json.RawMessage) *store.PendingActionInput {
	if len(raw) == 0 {
		return &store.PendingActionInput{Complete: true}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return &store.PendingActionInput{}
	}
	switch typed := value.(type) {
	case nil:
		return &store.PendingActionInput{Complete: true}
	case map[string]any:
		return &store.PendingActionInput{Fields: typed, Complete: true}
	default:
		return &store.PendingActionInput{Fields: map[string]any{"input": value}, Complete: true}
	}
}
