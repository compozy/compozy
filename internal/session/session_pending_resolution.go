package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

var errPendingInteractionNotOrphaned = errors.New("session: pending interaction turn is still live")

// ApprovalResult reports the canonical outcome of one permission decision.
type ApprovalResult struct {
	Outcome          string
	InteractionID    string
	RequestID        string
	Decision         string
	ResolvedDecision string
}

// PendingInteractionResolution reports one canonical orphan-resolution attempt.
type PendingInteractionResolution struct {
	Answer        *store.PendingClarifyAnswer
	Outcome       string
	InteractionID string
	RequestID     string
	Resolution    string
	// Winner is the structured answer persisted with the resolution. A competing
	// answer observes this answer, never its own.
	Winner toolspkg.ClarifyAnswer
}

// ApprovePermission resolves either a live provider request or its restart-orphaned record.
func (m *Manager) ApprovePermission(
	ctx context.Context,
	id string,
	req acp.ApproveRequest,
) (ApprovalResult, error) {
	if ctx == nil {
		return ApprovalResult{}, errors.New("session: approval context is required")
	}
	if err := AuthorizeSessionApproval(ctx, actingSessionID(ctx), id, m.Status, m.workspaceAccessPolicy()); err != nil {
		return ApprovalResult{}, err
	}
	req, err := m.bindApprovalActor(ctx, req)
	if err != nil {
		return ApprovalResult{}, err
	}
	target := strings.TrimSpace(id)
	if target == "" {
		return ApprovalResult{}, errors.New("session: session id is required")
	}
	identity := strings.TrimSpace(req.RequestID)
	if identity == "" {
		identity = strings.TrimSpace(req.TurnID)
	}
	if result, handled, err := m.approveStoredPermission(ctx, target, identity, req.Decision); handled {
		return result, err
	}

	active, ok := m.Get(target)
	if !ok {
		meta, err := m.readMetaWithContext(ctx, target)
		if err != nil {
			return ApprovalResult{}, err
		}
		return ApprovalResult{}, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, meta.State)
	}
	if err := active.ApprovePermission(ctx, req); err != nil {
		mappedErr := approvalError(target, err)
		if m.attentionStore == nil ||
			(!errors.Is(mappedErr, ErrPendingPermissionNotFound) &&
				!errors.Is(mappedErr, ErrPendingPermissionConflict)) {
			return ApprovalResult{}, mappedErr
		}
		winner, lookupErr := m.interactionForResolution(
			ctx,
			target,
			store.PendingInteractionKindPermission,
			identity,
		)
		if lookupErr != nil {
			if errors.Is(lookupErr, store.ErrPendingInteractionNotFound) {
				return ApprovalResult{}, mappedErr
			}
			return ApprovalResult{}, lookupErr
		}
		if winner.Status == store.PendingInteractionStatusPending {
			return ApprovalResult{}, mappedErr
		}
		return m.resolveOrphanedPermission(ctx, winner, req.Decision)
	}
	return ApprovalResult{
		Outcome:   store.PendingInteractionOutcomeApplied,
		RequestID: identity,
		Decision:  strings.TrimSpace(req.Decision),
	}, nil
}

func (m *Manager) approveStoredPermission(
	ctx context.Context,
	target, identity, decision string,
) (ApprovalResult, bool, error) {
	if m.attentionStore == nil {
		return ApprovalResult{}, false, nil
	}
	interaction, err := m.interactionForResolution(ctx, target, store.PendingInteractionKindPermission, identity)
	if errors.Is(err, store.ErrPendingInteractionNotFound) {
		return ApprovalResult{}, false, nil
	}
	if err != nil {
		return ApprovalResult{}, true, err
	}
	if err := permissionResolutionError(interaction, m.now()); err != nil {
		if interaction.Status == store.PendingInteractionStatusOrphaned && errors.Is(err, ErrPendingPermissionExpired) {
			commit, settleErr := m.transitionPendingInteraction(
				ctx,
				interaction.SessionID,
				terminalInteractionTransition(interaction, m.now().UTC(), "expired"),
			)
			if settleErr != nil {
				return ApprovalResult{}, true, settleErr
			}
			if commit.Interaction != nil && commit.Interaction.Status == store.PendingInteractionStatusResolved {
				result, winnerErr := m.resolveOrphanedPermission(ctx, *commit.Interaction, decision)
				return result, true, winnerErr
			}
		}
		return ApprovalResult{}, true, err
	}
	if interaction.Status == store.PendingInteractionStatusPending {
		return ApprovalResult{}, false, nil
	}
	result, err := m.resolveOrphanedPermission(ctx, interaction, decision)
	return result, true, err
}

// bindApprovalActor validates the request and makes a trusted acting session the decision's actor on every
// transport; an empty actor would otherwise be recorded as operator engagement and reset the lineage's
// unattended counter. An always-on actor's "always" answer is narrowed to once so it leaves no durable grant.
func (m *Manager) bindApprovalActor(ctx context.Context, req acp.ApproveRequest) (acp.ApproveRequest, error) {
	if err := req.Validate(); err != nil {
		return acp.ApproveRequest{}, err
	}
	req.ResolvedBy, req.Resolver = resolvedByFromContext(ctx, req.ResolvedBy), m.interactionResolver(ctx)
	decision, err := AlwaysOnApprovalDecision(ctx, actingSessionID(ctx), req.Decision, m.Status)
	if err != nil {
		return acp.ApproveRequest{}, err
	}
	req.Decision = decision
	return req, nil
}

func approvalError(sessionID string, err error) error {
	switch {
	case errors.Is(err, ErrSessionNotActive):
		return err
	case errors.Is(err, acp.ErrPendingPermissionExpired):
		return ErrPendingPermissionExpired
	case errors.Is(err, acp.ErrPendingPermissionNotFound):
		return fmt.Errorf("%w: %s", ErrPendingPermissionNotFound, sessionID)
	case errors.Is(err, acp.ErrPendingPermissionConflict):
		return fmt.Errorf("%w: %s", ErrPendingPermissionConflict, sessionID)
	case errors.Is(err, acp.ErrPermissionDecisionUnsupported):
		return fmt.Errorf("%w: %s", ErrInvalidPermissionDecision, sessionID)
	default:
		return err
	}
}

func (m *Manager) resolveOrphanedPermission(
	ctx context.Context,
	interaction store.PendingInteraction,
	decision string,
) (ApprovalResult, error) {
	if err := permissionResolutionError(interaction, m.now()); err != nil {
		return ApprovalResult{}, err
	}
	if interaction.Status == store.PendingInteractionStatusOrphaned {
		return ApprovalResult{}, ErrPendingPermissionCanceled
	}
	result, err := m.resolveOrphanedInteraction(
		ctx,
		interaction,
		decision,
		resolvedByFromContext(ctx, "operator:control"),
		nil,
		"",
		nil,
	)
	if err != nil {
		return ApprovalResult{}, err
	}
	return ApprovalResult{
		Outcome:          result.Outcome,
		InteractionID:    result.InteractionID,
		RequestID:        result.RequestID,
		Decision:         strings.TrimSpace(decision),
		ResolvedDecision: result.Resolution,
	}, nil
}

// An empty workspace identifies User scope and must match exactly.
func matchesClarificationScope(scope toolspkg.Scope, meta *store.SessionMeta) bool {
	return scope.Operator && (scope.ProfileID == "" || scope.ProfileID == meta.ProfileID) &&
		strings.TrimSpace(scope.WorkspaceID) == strings.TrimSpace(meta.WorkspaceID) &&
		(strings.TrimSpace(scope.AgentName) == "" || strings.TrimSpace(scope.AgentName) == meta.AgentName)
}

// ResolveOrphanedClarification atomically records and queues an answer after daemon restart.
func (m *Manager) ResolveOrphanedClarification(
	ctx context.Context,
	scope toolspkg.Scope,
	requestID string,
	request toolspkg.ClarifyAnswerRequest,
) (toolspkg.ClarifyAnswerResult, error) {
	if ctx == nil {
		return toolspkg.ClarifyAnswerResult{}, errors.New("session: clarification context is required")
	}
	if scope.RemoteCaller != nil {
		ctx = WithToolActor(ctx, scope)
	}
	if caller := ActingRemoteCaller(ctx); caller != nil {
		if err := authorizeRemoteApproval(caller, actingSessionID(ctx)); err != nil {
			return toolspkg.ClarifyAnswerResult{}, err
		}
	}
	sessionID := strings.TrimSpace(scope.SessionID)
	target := strings.TrimSpace(requestID)
	if sessionID == "" || target == "" {
		return toolspkg.ClarifyAnswerResult{}, fmt.Errorf("%w: %s", toolspkg.ErrClarifyNotFound, target)
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		return toolspkg.ClarifyAnswerResult{}, err
	}
	if !matchesClarificationScope(scope, &meta) {
		return toolspkg.ClarifyAnswerResult{}, fmt.Errorf("%w: %s", toolspkg.ErrClarifyNotFound, target)
	}
	interaction, err := m.interactionForResolution(ctx, sessionID, store.PendingInteractionKindClarify, target)
	if err != nil {
		return toolspkg.ClarifyAnswerResult{}, fmt.Errorf("%w: %s", toolspkg.ErrClarifyNotFound, target)
	}
	question := storedClarifyQuestion(interaction)
	answer, err := request.Normalize(question)
	if err != nil {
		return toolspkg.ClarifyAnswerResult{}, err
	}
	if result, handled, err := m.answerRestartQuestion(ctx, interaction, question, answer); handled {
		return result, err
	}
	if request.Cancel {
		return m.cancelOrphanedClarification(ctx, interaction)
	}
	resolution, err := m.resolveOrphanedInteraction(
		ctx,
		interaction,
		answer.Resolution(question),
		resolvedByFromContext(ctx, "operator:control"),
		clarifyAnswerIndices(&answer),
		clarifyAnswerText(&answer),
		storedClarifyAnswer(answer),
	)
	if errors.Is(err, errPendingInteractionNotOrphaned) {
		return toolspkg.ClarifyAnswerResult{}, fmt.Errorf("%w: %s", toolspkg.ErrClarifyNotFound, target)
	}
	if err != nil {
		return toolspkg.ClarifyAnswerResult{}, err
	}
	winner := restoredClarifyAnswer(resolution.Answer)
	if resolution.Answer == nil {
		winner = answerForStoredResolution(question, resolution.Resolution, toolspkg.ClarifyAnswer{})
	}
	if stored := resolution.Winner; len(stored.ChoiceIndices) > 0 || stored.Text != "" {
		// The persisted winner is authoritative: a competing answer observes the
		// set that won, not its own proposal.
		winner = stored
	}
	return toolspkg.ClarifyAnswerResult{
		ClarifyAnswer:  winner,
		Outcome:        resolution.Outcome,
		InteractionID:  resolution.InteractionID,
		RequestID:      resolution.RequestID,
		ResolvedAnswer: winner.Resolution(question),
	}, nil
}

// answerForStoredResolution returns the answer a caller observes for a resolved
// clarification. It is the fallback for rows stored before the durable payload
// carried the winning indices: a stored resolution is display text, so a
// multiple question recovers its winning set from the labels, and a single
// choice recovers its index. A row written by the current code keeps the
// structured winner instead, so the caller never observes a rebuilt answer.
func answerForStoredResolution(
	question toolspkg.ClarifyQuestion,
	resolution string,
	fallback toolspkg.ClarifyAnswer,
) toolspkg.ClarifyAnswer {
	value := strings.TrimSpace(resolution)
	if value == "" || value == strings.TrimSpace(fallback.Resolution(question)) {
		return fallback
	}
	if question.Multiple {
		if restored, ok := toolspkg.ClarifyAnswerFromResolution(question, value); ok {
			return restored
		}
		return toolspkg.ClarifyAnswer{ChoiceIndices: []int{}, Text: value}
	}
	for index, choice := range question.Choices {
		if strings.TrimSpace(choice) == value {
			return toolspkg.ClarifyAnswer{Choice: new(index), ChoiceIndices: []int{}}
		}
	}
	return toolspkg.ClarifyAnswer{ChoiceIndices: []int{}, Text: value}
}

func (m *Manager) resolveOrphanedInteraction(
	ctx context.Context,
	interaction store.PendingInteraction,
	resolution string,
	resolvedBy string,
	answerIndices []int,
	answerText string,
	answer *store.PendingClarifyAnswer,
) (PendingInteractionResolution, error) {
	if interaction.Status == store.PendingInteractionStatusPending {
		return PendingInteractionResolution{}, errPendingInteractionNotOrphaned
	}
	transition := store.PendingInteractionTransition{
		InteractionID: interaction.InteractionID,
		Status:        store.PendingInteractionStatusResolved,
		Resolution:    resolution,
		ResolvedBy:    resolvedBy,
		Resolver:      m.interactionResolver(ctx),
		At:            m.now().UTC(),
		AnswerIndices: answerIndices,
		AnswerText:    answerText,
		Answer:        answer,
	}
	if interaction.Status == store.PendingInteractionStatusOrphaned {
		insert, err := m.prepareInteractionContinuation(ctx, interaction, resolution)
		if err != nil {
			return PendingInteractionResolution{}, err
		}
		transition.ContinuationInput = insert
	}
	commit, err := m.transitionPendingInteraction(ctx, interaction.SessionID, transition)
	if errors.Is(err, store.ErrSessionInputQueueFull) {
		return PendingInteractionResolution{
			Outcome:       store.PendingInteractionOutcomeQueueFull,
			InteractionID: interaction.InteractionID,
			RequestID:     interaction.ProviderRequestID,
		}, nil
	}
	if err != nil {
		return PendingInteractionResolution{}, err
	}
	resolved := interaction
	if commit.Interaction != nil {
		resolved = *commit.Interaction
	}
	if resolved.Kind == store.PendingInteractionKindPermission {
		if err := permissionResolutionError(resolved, m.now()); err != nil {
			return PendingInteractionResolution{}, err
		}
	} else if resolved.Status == store.PendingInteractionStatusTimedOut ||
		resolved.Status == store.PendingInteractionStatusCanceled {
		return PendingInteractionResolution{}, fmt.Errorf(
			"%w: %s",
			toolspkg.ErrClarifyCanceled,
			resolved.ProviderRequestID,
		)
	}
	return PendingInteractionResolution{
		Outcome:       commit.Outcome,
		InteractionID: resolved.InteractionID,
		RequestID:     resolved.ProviderRequestID,
		Resolution:    resolved.Resolution,
		Winner:        storedClarifyWinner(resolved),
		Answer:        resolved.Payload.Answer,
	}, nil
}

// storedClarifyWinner rebuilds the structured answer persisted with a resolved
// clarification. The persisted indices are the winning set; the persisted text is
// the winning free-text companion. A companion the durable budget dropped is
// reported as dropped, so a reader never mistakes it for a note the operator
// never gave.
func storedClarifyWinner(interaction store.PendingInteraction) toolspkg.ClarifyAnswer {
	indices := make([]int, 0, len(interaction.Payload.AnswerIndices))
	for _, index := range interaction.Payload.AnswerIndices {
		if index < 0 {
			continue
		}
		indices = append(indices, index)
	}
	text := strings.TrimSpace(interaction.Payload.AnswerText)
	if text == "" && interaction.Payload.AnswerTextTruncated {
		text = store.PendingInteractionAnswerTextTruncationMarker
	}
	return toolspkg.ClarifyAnswer{
		ChoiceIndices: indices,
		Text:          text,
	}
}

func (m *Manager) prepareInteractionContinuation(
	ctx context.Context,
	interaction store.PendingInteraction,
	resolution string,
) (*store.SessionInputQueueInsert, error) {
	if m.inputQueue == nil {
		return nil, errors.New("session: input queue is required")
	}
	generation, err := m.currentInputGeneration(ctx, interaction.SessionID)
	if err != nil {
		return nil, err
	}
	insert, err := m.inputQueue.PrepareQueue(inputqueue.InputRequest{
		SessionID:  interaction.SessionID,
		Text:       interactionResolutionPrompt(interaction, resolution),
		Generation: generation,
	})
	if err != nil {
		return nil, err
	}
	if key := remoteSenderKey(ctx); key != "" {
		insert.OriginSenderKey = key
		insert.MessageID = remoteproto.RemoteID(key, insert.ID)
	}
	if insert.Origin, err = m.interactionAnswerOrigin(ctx); err != nil {
		return nil, err
	}
	return new(insert), nil
}

func (m *Manager) interactionForResolution(
	ctx context.Context,
	sessionID string,
	kind string,
	identity string,
) (store.PendingInteraction, error) {
	statuses := []string{
		store.PendingInteractionStatusPending,
		store.PendingInteractionStatusOrphaned,
		store.PendingInteractionStatusResolved,
		store.PendingInteractionStatusTimedOut,
		store.PendingInteractionStatusCanceled,
	}
	interactions, err := m.PendingInteractions(ctx, sessionID, statuses)
	if err != nil {
		return store.PendingInteraction{}, err
	}
	target := strings.TrimSpace(identity)
	var terminal *store.PendingInteraction
	for index := range interactions {
		interaction := interactions[index]
		if interaction.Kind != kind {
			continue
		}
		if interaction.InteractionID == target {
			return interaction, nil
		}
		if interaction.ProviderRequestID != target && interaction.TurnID != target {
			continue
		}
		if interaction.Status == store.PendingInteractionStatusPending ||
			interaction.Status == store.PendingInteractionStatusOrphaned {
			return interaction, nil
		}
		cloned := interaction
		terminal = &cloned
	}
	if terminal != nil {
		return *terminal, nil
	}
	return store.PendingInteraction{}, fmt.Errorf("%w: %s", store.ErrPendingInteractionNotFound, target)
}

func interactionResolutionPrompt(interaction store.PendingInteraction, resolution string) string {
	if len(interaction.Payload.Questions) > 0 {
		return "Questionnaire responses\n" + strings.TrimSpace(resolution)
	}
	title := strings.TrimSpace(interaction.Title)
	if title == "" {
		title = strings.TrimSpace(interaction.Kind) + " request " + strings.TrimSpace(interaction.ProviderRequestID)
	}
	return title + "\nResponse: " + strings.TrimSpace(resolution)
}
