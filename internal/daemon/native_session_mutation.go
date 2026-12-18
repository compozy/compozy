package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

type sessionCreateWorktreeInput struct {
	Name string `json:"name,omitempty"`
}

type sessionCreateInput struct {
	Workspace   string                      `json:"workspace,omitempty"`
	Agent       string                      `json:"agent"`
	Name        string                      `json:"name,omitempty"`
	Worktree    string                      `json:"worktree,omitempty"`
	NewWorktree *sessionCreateWorktreeInput `json:"new_worktree,omitzero"`
}

type sessionPromptInput struct {
	Agent            string                                  `json:"agent,omitempty"`
	NotifyOnComplete bool                                    `json:"notify_on_complete,omitzero"`
	Workspace        string                                  `json:"workspace,omitempty"`
	SessionID        string                                  `json:"session_id"`
	Message          string                                  `json:"message"`
	Attachments      []string                                `json:"attachments,omitempty"`
	MessageID        string                                  `json:"message_id"`
	IdempotencyKey   string                                  `json:"idempotency_key"`
	Mode             string                                  `json:"mode,omitempty"`
	ExpectedTurnID   string                                  `json:"expected_turn_id,omitempty"`
	Wait             bool                                    `json:"wait,omitzero"`
	Runtime          *contract.PromptRuntimeSelectionPayload `json:"runtime,omitzero"`
	InReplyTo        string                                  `json:"in_reply_to,omitempty"`
	Supersede        bool                                    `json:"supersede,omitzero"`
}

type sessionRewindInput struct {
	Workspace           string `json:"workspace,omitempty"`
	SessionID           string `json:"session_id"`
	MessageID           string `json:"message_id"`
	IdempotencyKey      string `json:"idempotency_key"`
	ExpectedEpoch       *int64 `json:"expected_epoch"`
	ExpectedGeneration  *int64 `json:"expected_generation"`
	ExpectedMaxSequence *int64 `json:"expected_max_sequence"`
}

func (n *daemonNativeTools) sessionCreate(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if service := n.computersService(); service != nil && !service.LocalSettings().LocalRunAgents {
		return toolspkg.ToolResult{}, nativeHTTPStatusToolError(
			req.ToolID,
			admission.ErrLocalExecutionDisabled,
			http.StatusConflict,
		)
	}
	var input sessionCreateInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	agent, err := requiredNativeString(req.ToolID, "agent", input.Agent)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	acceptance, ok := n.deps.Sessions.(core.SessionAcceptanceManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: durable session acceptance is required")
	}
	if resolved.Scope == workspacepkg.ScopeUser && (input.Worktree != "" || input.NewWorktree != nil) {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, workspacepkg.ErrUserScopeWorktreeUnsupported)
	}
	worktreeTarget, err := n.resolveNativeSessionWorktree(ctx, workspaceID, scope.ProfileID, input)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	// The effective scope carries the caller session's bound profile (or the
	// operator's resolved profile), so agent-created sessions stay in the
	// caller's profile instead of falling back to default.
	opts := session.CreateOpts{
		Scope:     resolved.Scope,
		ProfileID: scope.ProfileID,
		AgentName: agent,
		Name:      strings.TrimSpace(input.Name),
		Workspace: workspaceID,
		Worktree:  worktreeTarget.ID,
		Type:      session.SessionTypeUser,
	}
	// The bound caller session is server-minted and not overridable through tool
	// input. Cross-workspace creates stay unlinked: provenance never crosses the
	// workspace isolation boundary.
	callerSessionID := strings.TrimSpace(scope.SessionID)
	callerWorkspaceID := strings.TrimSpace(scope.WorkspaceID)
	if callerSessionID != "" && callerWorkspaceID == workspaceID {
		opts.Lineage = &store.SessionLineage{ParentSessionID: callerSessionID}
	}
	opts.Origin = workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman}
	if callerSessionID != "" {
		creator, err := n.deps.Sessions.Status(ctx, callerSessionID)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		opts.Origin = workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAgentSession,
			ID:      creator.ID,
			Ceiling: creator.EffectiveWorkspaceAccess,
		}
	}
	info, err := acceptance.CreateAccepted(ctx, new(session.CreateAcceptedOpts{Session: opts}))
	if err != nil {
		failure := errors.Join(err, n.rollbackNativeSessionWorktree(ctx, worktreeTarget))
		if errors.Is(err, admission.ErrLocalExecutionDisabled) {
			failure = nativeHTTPStatusToolError(req.ToolID, failure, http.StatusConflict)
		}
		return toolspkg.ToolResult{}, failure
	}
	payload := core.SessionPayloadFromInfo(info)
	return sessionRecordViews.result(req.View, payload)
}

const (
	nativeSessionWorktreeRollbackTimeout = 30 * time.Second
	nativeSessionMessageIDKey            = "message_id"
)

type nativeSessionWorktreeTarget struct {
	ID          string
	WorkspaceID string
	Created     bool
}

func (n *daemonNativeTools) resolveNativeSessionWorktree(
	ctx context.Context,
	workspaceID string,
	profileID string,
	input sessionCreateInput,
) (nativeSessionWorktreeTarget, error) {
	ref := strings.TrimSpace(input.Worktree)
	if ref != "" && input.NewWorktree != nil {
		return nativeSessionWorktreeTarget{}, errors.New("daemon: worktree and new_worktree are mutually exclusive")
	}
	if input.NewWorktree == nil {
		return nativeSessionWorktreeTarget{ID: ref}, nil
	}
	if n.deps.Worktrees == nil {
		return nativeSessionWorktreeTarget{}, errors.New("daemon: worktree creation is unavailable")
	}
	item, err := n.deps.Worktrees.CreateReady(ctx, workspaceID, worktree.CreateOptions{
		ProfileID: profileID,
		Name:      strings.TrimSpace(input.NewWorktree.Name),
		Origin:    worktree.OriginManual,
	})
	if err != nil {
		return nativeSessionWorktreeTarget{}, err
	}
	return nativeSessionWorktreeTarget{ID: item.ID, WorkspaceID: workspaceID, Created: true}, nil
}

func (n *daemonNativeTools) rollbackNativeSessionWorktree(
	ctx context.Context,
	target nativeSessionWorktreeTarget,
) error {
	if !target.Created || n.deps.Worktrees == nil {
		return nil
	}
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), nativeSessionWorktreeRollbackTimeout)
	defer cancel()
	if _, err := n.deps.Worktrees.Remove(rollbackCtx, target.WorkspaceID, target.ID, true); err != nil {
		return fmt.Errorf("daemon: roll back materialized session worktree: %w", err)
	}
	return nil
}

func (n *daemonNativeTools) sessionPrompt(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionPromptInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if (strings.TrimSpace(input.SessionID) == "") == (strings.TrimSpace(input.Agent) == "") {
		return toolspkg.ToolResult{}, nativeInputError(
			req.ToolID,
			errors.New("provide exactly one of session_id or agent"),
		)
	}
	for {
		if err := ctx.Err(); err != nil {
			return toolspkg.ToolResult{}, err
		}
		target, err := n.resolveNamedInstanceMessage(ctx, scope, req.ToolID, &input)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		result, err := n.sendSessionPrompt(ctx, scope, req, input, target)
		if target != nil && errors.Is(err, store.ErrInstancePromptTargetChanged) {
			continue
		}
		if refusal, ok := errors.AsType[*session.RebindTimeoutError](err); ok &&
			core.StatusForSessionError(err) == http.StatusGatewayTimeout {
			message := refusal.Error()
			toolErr := toolspkg.NewToolError(
				toolspkg.ErrorCodeSessionRebindTimeout,
				req.ToolID,
				message,
				err,
			)
			toolErr.HTTPStatus = http.StatusGatewayTimeout
			toolErr.PublicMessage = message
			toolErr.Retryable = true
			toolErr.ProviderError = refusal.ProviderError()
			return result, toolErr
		}
		return result, err
	}
}

func (n *daemonNativeTools) sendSessionPrompt(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	input sessionPromptInput,
	target *store.InstancePromptTarget,
) (toolspkg.ToolResult, error) {
	ids, err := nativeSessionPromptIDs(req.ToolID, &input)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, message, messageID, idempotencyKey := ids.sessionID, ids.message, ids.messageID, ids.idempotencyKey
	mode := session.BusyInputMode(strings.TrimSpace(input.Mode))
	expectedTurnID := strings.TrimSpace(input.ExpectedTurnID)
	resolved, err := n.nativeSessionPromptWorkspace(ctx, scope, req.ToolID, input)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, sessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	attachments, err := n.resolveNativePromptAttachments(
		ctx,
		req.ToolID,
		workspaceID,
		nativeWorkspaceAttachmentRoots(&resolved),
		sessionID,
		input.Attachments,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	origin, err := n.sessionPromptOrigin(ctx, scope, req.ToolID, sessionID, input)
	if err != nil {
		origin, err = n.sessionPromptReplayOrigin(
			ctx, scope, workspaceID, sessionID, messageID, idempotencyKey, strings.TrimSpace(input.InReplyTo), err,
		)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	deliveryCtx, cancelDelivery := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelDelivery()
	result, err := n.deps.Sessions.SendPrompt(ctx, sessionID, session.SendPromptOpts{
		InstanceTarget:   target,
		Message:          message,
		MessageID:        messageID,
		IdempotencyKey:   idempotencyKey,
		Mode:             mode,
		ExpectedTurnID:   expectedTurnID,
		DeliveryContext:  deliveryCtx,
		Origin:           origin,
		NotifyOnComplete: input.NotifyOnComplete,
		Supersede:        input.Supersede,
		Caller: nativeSessionPromptCaller(
			scope,
			req.ToolID,
		),
		AllowCommands: target == nil && nativeHumanOperator(scope),
		Runtime:       core.PromptRuntimeSelectionFromPayload(input.Runtime),
		Attachments:   attachments,
	})
	if err != nil {
		if replaced, ok := errors.AsType[*store.SessionReplacedError](err); ok {
			return toolspkg.ToolResult{}, core.NativeToolError(req.ToolID, replaced)
		}
		return toolspkg.ToolResult{}, err
	}
	logSessionMessageSent(ctx, origin, sessionID, messageID, mode)
	return n.finishNativeSessionPrompt(ctx, &result, input.Wait)
}

type nativeSessionPromptIdentity struct {
	sessionID      string
	message        string
	messageID      string
	idempotencyKey string
}

// nativeSessionPromptIDs validates the required identity fields of a session prompt call.
func nativeSessionPromptIDs(toolID toolspkg.ToolID, input *sessionPromptInput) (nativeSessionPromptIdentity, error) {
	sessionID, err := requiredNativeString(toolID, "session_id", input.SessionID)
	if err != nil {
		return nativeSessionPromptIdentity{}, err
	}
	message := strings.TrimSpace(input.Message)
	if message == "" && len(input.Attachments) == 0 {
		return nativeSessionPromptIdentity{}, nativeInputError(
			toolID,
			errors.New("message or attachments is required"),
		)
	}
	messageID, err := requiredNativeString(toolID, nativeSessionMessageIDKey, input.MessageID)
	if err != nil {
		return nativeSessionPromptIdentity{}, err
	}
	idempotencyKey, err := requiredNativeString(toolID, "idempotency_key", input.IdempotencyKey)
	if err != nil {
		return nativeSessionPromptIdentity{}, err
	}
	return nativeSessionPromptIdentity{
		sessionID: sessionID, message: message, messageID: messageID, idempotencyKey: idempotencyKey,
	}, nil
}

func (n *daemonNativeTools) finishNativeSessionPrompt(
	ctx context.Context, result *session.SendPromptResult, wait bool,
) (toolspkg.ToolResult, error) {
	if wait && result.Events != nil {
		if err := drainNativeSessionPromptEvents(ctx, result.Events); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	return n.nativeSessionPromptResult(*result)
}

func (n *daemonNativeTools) sessionRewind(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionRewindInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	sessionID, err := requiredNativeString(req.ToolID, "session_id", input.SessionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	messageID, err := requiredNativeString(req.ToolID, nativeSessionMessageIDKey, input.MessageID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	idempotencyKey, err := requiredNativeString(req.ToolID, "idempotency_key", input.IdempotencyKey)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	expectedEpoch, err := requiredNativeNonNegativeInt64(req.ToolID, "expected_epoch", input.ExpectedEpoch)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	expectedGeneration, err := requiredNativeNonNegativeInt64(
		req.ToolID,
		"expected_generation",
		input.ExpectedGeneration,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	expectedMaxSequence, err := requiredNativeNonNegativeInt64(
		req.ToolID,
		"expected_max_sequence",
		input.ExpectedMaxSequence,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, sessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := n.deps.Sessions.RewindConversation(ctx, sessionID, session.ConversationRewindOptions{
		MessageID: messageID, IdempotencyKey: idempotencyKey,
		ExpectedEpoch: expectedEpoch, ExpectedGeneration: expectedGeneration,
		ExpectedMaxSequence: expectedMaxSequence,
	})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload := contract.SessionConversationRewindResponse{
		Session: core.SessionPayloadFromInfo(result.Session.Info()),
		Rewind: contract.SessionConversationRewindPayload{
			TranscriptEpoch: result.TranscriptEpoch, TargetMessageID: result.TargetMessageID,
			ArchivedFrom: result.ArchivedFrom, ArchivedThrough: result.ArchivedThrough,
			ArchivedEvents: result.ArchivedEvents, Generation: result.Generation,
			MaxSequence: result.MaxSequence, DraftText: result.DraftText, Replayed: result.Replayed,
		},
	}
	return sessionRewindViews.result(req.View, payload)
}

func requiredNativeNonNegativeInt64(id toolspkg.ToolID, field string, value *int64) (int64, error) {
	if value == nil {
		return 0, nativeRequiredInputError(id, field)
	}
	if *value < 0 {
		return 0, nativeInputError(id, fmt.Errorf("%s must not be negative", field))
	}
	return *value, nil
}
