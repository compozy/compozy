package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (b *nativeWorkspaceInputBinder) AuthorizeCallInput(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	call toolspkg.CallRequest,
) error {
	if descriptor.Backend.Kind == toolspkg.BackendNativeGo &&
		strings.HasPrefix(descriptor.ID.String(), "compozy__native_app_") {
		_, _, _, err := nativeAppRequest(ctx, b.nativeApps, b.sessions, scope, call)
		return err
	}
	if descriptor.Backend.Kind != toolspkg.BackendNativeGo || nativeWorkspaceScopeHasOperatorAuthority(scope) {
		return nil
	}
	if descriptor.ID == toolspkg.ToolIDSessionMarkSeenBatch {
		return b.authorizeSeenBatch(ctx, scope, descriptor, call)
	}
	if nativeAggregateTool(descriptor.ID, call.Input) {
		return b.authorizeAggregate(ctx, scope, descriptor, call)
	}
	schema, acceptsWorkspace := nativeWorkspaceInputSchema(descriptor)
	if !acceptsWorkspace && !nativePolicySessionTargetTool(descriptor.ID) {
		return nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(call.Input, &payload); err != nil || payload == nil {
		return nativeWorkspaceObjectInputError(descriptor.ID, err)
	}
	targets := make(map[string]struct{})
	collectNativeWorkspaceTargets(schema, payload, targets)
	if nativeInputHasGlobalScope(payload) {
		return b.authorizeAggregate(ctx, scope, descriptor, call)
	}
	if descriptor.ID == toolspkg.ToolIDMonitorCreate {
		return b.authorizeSessionMonitorInput(ctx, scope, descriptor, call)
	}

	sessionID := nativeSessionTargetID(descriptor.ID, schema, payload)
	if scope.SessionID != "" && !slices.Contains(descriptor.Toolsets, toolspkg.ToolsetIDExtensions) {
		if handled, err := b.authorizeProfileInput(ctx, scope, descriptor, call, sessionID); handled || err != nil {
			return err
		}
	}
	if len(targets) == 0 && sessionID == "" {
		return nil
	}
	return b.authorizeWorkspaceTargets(ctx, scope, descriptor, call, sessionID, targets)
}

func (b *nativeWorkspaceInputBinder) authorizeWorkspaceTargets(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	call toolspkg.CallRequest,
	sessionID string,
	targets map[string]struct{},
) error {
	actor, actorProfileID, err := b.nativeWorkspaceAccessActor(ctx, scope)
	if err != nil {
		return errors.Join(nativeWorkspaceAccessDeniedError(descriptor.ID), err)
	}
	if scope.ProfileID == "" {
		scope.ProfileID = actorProfileID
	}
	covered, err := b.authorizeNativeSessionTarget(ctx, scope, descriptor, call, nativeSessionTargetRequest{
		actor:          actor,
		actorProfileID: actorProfileID,
		sessionID:      sessionID,
		otherCrossing:  nativeTargetsCrossActor(targets, actor),
	})
	if err != nil {
		return err
	}
	targetWorkspaceIDs := make([]string, 0, len(targets))
	for targetWorkspaceID := range targets {
		if covered != "" {
			if targetWorkspaceID != covered && nativeTargetCrossesActor(targetWorkspaceID, actor) {
				return nativeWorkspaceAccessDeniedError(descriptor.ID)
			}
			continue
		}
		targetWorkspaceIDs = append(targetWorkspaceIDs, targetWorkspaceID)
	}
	slices.Sort(targetWorkspaceIDs)
	for _, targetWorkspaceID := range targetWorkspaceIDs {
		if err := b.authorizeWorkspaceTarget(
			ctx,
			scope,
			descriptor,
			call,
			actor,
			targetWorkspaceID,
		); err != nil {
			return err
		}
	}
	return nil
}

func nativeTargetsCrossActor(targets map[string]struct{}, actor workspaceaccess.ActorRef) bool {
	for target := range targets {
		if nativeTargetCrossesActor(target, actor) {
			return true
		}
	}
	return false
}

// nativeTargetCrossesActor reports whether an explicit target names a scope other than the
// actor's own. The @user selector is the actor's own scope when the actor lives in the User
// scope, so naming it must not skip the unresolved-target check and reveal session existence.
func nativeTargetCrossesActor(target string, actor workspaceaccess.ActorRef) bool {
	if target == workspaceaccess.UserSelector {
		return actor.WorkspaceID != ""
	}
	return target != actor.WorkspaceID
}

func (b *nativeWorkspaceInputBinder) authorizeWorkspaceTarget(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	call toolspkg.CallRequest,
	actor workspaceaccess.ActorRef,
	targetWorkspaceID string,
) error {
	if targetWorkspaceID != workspaceaccess.UserSelector && targetWorkspaceID == actor.WorkspaceID {
		return nil
	}
	if descriptor.ID == toolspkg.ToolIDSessionPrompt {
		var input sessionPromptInput
		if err := json.Unmarshal(call.Input, &input); err != nil {
			return err
		}
		target, err := nativeSessionReplyTarget(ctx, b.sessions, scope, input)
		if err != nil {
			return err
		}
		if target != nil && nativeReplyWorkspace(target) == targetWorkspaceID {
			return nil
		}
	}
	_, err := b.authorizeAccessTarget(ctx, scope, descriptor, call, actor, nativeAccessTarget{
		ref:   workspaceaccess.ScopeTarget(targetWorkspaceID, scope.ProfileID),
		label: targetWorkspaceID,
	})
	return err
}

// nativeAccessTarget is one policy target plus the label its consent prompt shows.
type nativeAccessTarget struct {
	ref       workspaceaccess.TargetRef
	label     string
	workspace string
}

// authorizeAccessTarget is the single decision path for every target of a native call: policy,
// reach question, specific denial, and the outside-scope mark that redacts the result.
// It reports whether the call was admitted.
func (b *nativeWorkspaceInputBinder) authorizeAccessTarget(
	ctx context.Context,
	scope toolspkg.Scope,
	descriptor toolspkg.Descriptor,
	call toolspkg.CallRequest,
	actor workspaceaccess.ActorRef,
	target nativeAccessTarget,
) (bool, error) {
	place := target.ref.PlaceKey()
	if workspaceaccess.DispatchDecision(ctx, actor.SessionID, target.ref).Allowed {
		return true, nil
	}
	if b == nil || b.workspaceAccess == nil {
		return false, nativeWorkspaceAccessDeniedError(descriptor.ID)
	}
	decision, err := b.workspaceAccess.Authorize(ctx, workspaceaccess.Request{
		Actor:    actor,
		Target:   target.ref,
		ReadOnly: descriptor.ReadOnly,
		Seam:     workspaceaccess.SeamTool,
	})
	if err != nil {
		return false, errors.Join(
			nativeWorkspaceAccessDeniedError(descriptor.ID),
			fmt.Errorf("daemon: authorize native workspace target: %w", err),
		)
	}
	if decision.Allowed {
		workspaceaccess.RecordDispatchDecision(ctx, actor.SessionID, target.ref, decision)
		if decision.Source != workspaceaccess.SourceSameWorkspace {
			toolspkg.MarkOutsideCallerScope(ctx)
		}
		return true, nil
	}
	label := target.label
	if strings.HasPrefix(label, nativeAccessPromptSessionPrefix) {
		label = "this place"
	}
	delegated, ok := ctx.Value(delegatedReachCheck{}).(bool)
	if ok && delegated || !decision.PromptEligible || b.prompter == nil {
		return false, toolspkg.NewWorkspaceAccessDeniedError(
			descriptor.ID,
			workspaceaccess.DenialMessageFor(decision, label),
		)
	}
	if _, err := terminalApprovalPromptPolicy(call, descriptor.ID); err != nil {
		return false, err
	}
	prompt := workspaceAccessPrompt{place: place, label: target.label, targetWorkspace: target.workspace,
		remember:         target.ref.Kind != workspaceaccess.TargetComputer,
		unresolvedTarget: target.ref.Kind == workspaceaccess.TargetUnresolved,
		grant:            toolspkg.WorkspaceAccessReadGrantKey(scope, call, descriptor, actor, target.ref)}
	b.describeAccessTarget(ctx, actor.SessionID, target, &prompt)
	allowed, err := b.prompter.RequestWorkspaceAccess(ctx, scope, call, descriptor, prompt)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return false, toolspkg.NewWorkspaceAccessDeniedError(descriptor.ID, err.Error())
		}
		return false, errors.Join(nativeWorkspaceAccessDecisionError(descriptor.ID, decision), err)
	}
	if !allowed {
		return false, toolspkg.NewWorkspaceAccessDeniedError(
			descriptor.ID,
			workspaceaccess.DenialMessageFor(
				workspaceaccess.Decision{Denial: workspaceaccess.DenialConsentRejected},
				label,
			),
		)
	}
	decision = workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourceToolConsent}
	workspaceaccess.RecordDispatchDecision(ctx, actor.SessionID, target.ref, decision)
	recordWorkspaceReadConsent(ctx, b.workspaceAccess, workspaceaccess.Request{
		Actor: actor, Target: target.ref, ReadOnly: descriptor.ReadOnly, Seam: workspaceaccess.SeamTool,
	})
	toolspkg.MarkOutsideCallerScope(ctx)
	return true, nil
}

func nativeWorkspaceScopeHasOperatorAuthority(scope toolspkg.Scope) bool {
	return scope.Operator
}

func (b *nativeWorkspaceInputBinder) nativeWorkspaceAccessActor(
	ctx context.Context,
	scope toolspkg.Scope,
) (workspaceaccess.ActorRef, string, error) {
	if workspaceaccess.ActorKind(strings.TrimSpace(scope.ActorKind)) == workspaceaccess.ActorDaemon {
		workspaceID := strings.TrimSpace(scope.WorkspaceID)
		if workspaceID == "" {
			return workspaceaccess.ActorRef{}, "", errors.New(
				"daemon: native workspace access daemon scope has no workspace id",
			)
		}
		return workspaceaccess.ActorRef{
			Kind:        workspaceaccess.ActorDaemon,
			WorkspaceID: workspaceID,
			AgentName:   strings.TrimSpace(scope.AgentName),
		}, "", nil
	}
	sessionID := strings.TrimSpace(scope.SessionID)
	if sessionID == "" {
		return workspaceaccess.ActorRef{}, "", errors.New("daemon: native workspace access requires a session id")
	}
	if b == nil || b.sessions == nil {
		return workspaceaccess.ActorRef{}, "", errors.New(
			"daemon: native workspace access session lookup is unavailable",
		)
	}
	info, err := storedSessionStatus(ctx, b.sessions, sessionID)
	if err != nil {
		return workspaceaccess.ActorRef{}, "", fmt.Errorf("daemon: validate native workspace access session: %w", err)
	}
	if info == nil {
		return workspaceaccess.ActorRef{}, "", errors.New("daemon: native workspace access session lookup returned nil")
	}
	if strings.TrimSpace(info.ID) != sessionID {
		return workspaceaccess.ActorRef{}, "", errors.New(
			"daemon: native workspace access session lookup returned a different session",
		)
	}
	if info.State != session.StateActive {
		return workspaceaccess.ActorRef{}, "", fmt.Errorf(
			"daemon: native workspace access session %q is %q",
			sessionID,
			info.State,
		)
	}
	if strings.TrimSpace(scope.ProfileID) != "" &&
		strings.TrimSpace(info.ProfileID) != strings.TrimSpace(scope.ProfileID) {
		return workspaceaccess.ActorRef{}, "", errors.New(
			"daemon: native workspace access profile differs from the session profile",
		)
	}
	workspaceID := strings.TrimSpace(info.WorkspaceID)

	return workspaceaccess.ActorRef{
		Kind:        workspaceaccess.ActorAgentSession,
		SessionID:   sessionID,
		WorkspaceID: workspaceID,
		AgentName:   strings.TrimSpace(info.AgentName),
	}, strings.TrimSpace(info.ProfileID), nil
}

func collectNativeWorkspaceTargets(
	schema map[string]json.RawMessage,
	payload map[string]json.RawMessage,
	targets map[string]struct{},
) {
	properties := nativeWorkspaceSchemaProperties(schema)
	if _, ok := properties[nativeWorkspaceInputKey]; ok {
		if value, valid := nativeWorkspaceInputValue(payload[nativeWorkspaceInputKey]); valid {
			if value = strings.TrimSpace(value); value != "" {
				targets[value] = struct{}{}
			}
		}
	}
	for name, rawSchema := range properties {
		if name == nativeWorkspaceInputKey {
			continue
		}
		childSchema := nativeWorkspaceSchemaObject(rawSchema)
		if !nativeWorkspaceSchemaAcceptsWorkspace(childSchema) {
			continue
		}
		var childPayload map[string]json.RawMessage
		if err := json.Unmarshal(payload[name], &childPayload); err == nil && childPayload != nil {
			collectNativeWorkspaceTargets(childSchema, childPayload, targets)
		}
	}
	for _, keyword := range nativeWorkspaceCompositeKeywords {
		for _, childSchema := range nativeWorkspaceCompositeSchemas(schema[keyword]) {
			collectNativeWorkspaceTargets(childSchema, payload, targets)
		}
	}
}

// nativeWorkspaceAccessDecisionError names the axis that denied the call and what would allow it.
// The message never names the target, so a missing target and a denied one read the same.
func nativeWorkspaceAccessDecisionError(id toolspkg.ToolID, decision workspaceaccess.Decision) error {
	return toolspkg.NewWorkspaceAccessDeniedError(id, workspaceaccess.DenialMessage(decision))
}

func nativeWorkspaceAccessDeniedError(id toolspkg.ToolID) error {
	return toolspkg.NewWorkspaceAccessDeniedError(id, workspaceaccess.DenialHint)
}

// AuthorizeComputer asks about the resolved computer and the final action on that computer.
func (b *nativeWorkspaceInputBinder) AuthorizeComputer(
	ctx context.Context,
	scope toolspkg.Scope,
	d toolspkg.Descriptor,
	call toolspkg.CallRequest,
	computerID string,
) error {
	if scope.Operator {
		return nil
	}
	actor, _, err := b.nativeWorkspaceAccessActor(ctx, scope)
	if err != nil {
		return nativeComputerToolError(
			d.ID,
			toolspkg.ErrorCodeForwardDenied,
			workspaceaccess.DenialHint,
			http.StatusForbidden,
			err,
		)
	}
	call.Input, err = toolspkg.InputWithComputer(call.Input, computerID)
	if err != nil {
		return err
	}
	_, err = b.authorizeAccessTarget(ctx, scope, d, call, actor, nativeAccessTarget{
		ref: workspaceaccess.TargetRef{
			Kind:       workspaceaccess.TargetComputer,
			ComputerID: computerID,
		},
		label: "computer " + computerID,
	})
	if err == nil {
		return nil
	}
	message := workspaceaccess.DenialHint
	if denied, ok := errors.AsType[*toolspkg.ToolError](err); ok && denied.PublicMessage != "" {
		message = denied.PublicMessage
	}
	return nativeComputerToolError(d.ID, toolspkg.ErrorCodeForwardDenied, message, http.StatusForbidden, err)
}

func (b *nativeWorkspaceInputBinder) describeAccessTarget(
	ctx context.Context, callerID string, target nativeAccessTarget, prompt *workspaceAccessPrompt,
) {
	// A caller can name a session it cannot see. Only show a title the caller may already read.
	if id, ok := strings.CutPrefix(target.label, nativeAccessPromptSessionPrefix); ok &&
		b.sessions != nil && (id == callerID || toolspkg.SessionTargetAuthorized(ctx, id)) {
		if info, err := b.sessions.Status(ctx, id); err == nil && info != nil && info.ID == id {
			prompt.sessionTitle = info.Name
		}
	}
	if target.ref.Kind == workspaceaccess.TargetComputer && b.computers != nil {
		if view, err := b.computers.Get(ctx, remoteproto.ComputerID(target.ref.ComputerID)); err == nil {
			prompt.computerName = view.Name
		}
	}
	if target.ref.Kind == workspaceaccess.TargetWorkspace &&
		!strings.HasPrefix(target.label, nativeAccessPromptSessionPrefix) &&
		b.workspaces != nil {
		if ws, err := b.workspaces.Get(ctx, target.ref.WorkspaceID); err == nil && ws.ID == target.ref.WorkspaceID {
			prompt.workspaceName = ws.Name
		}
	}
}
