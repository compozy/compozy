package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	terminalpkg "github.com/compozy/compozy/internal/terminal"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	workspaceAccessAllowOnceID     acpsdk.PermissionOptionId = "allow_once"
	workspaceAccessAllowSessionID  acpsdk.PermissionOptionId = "allow_session"
	workspaceAccessAllowAlwaysID   acpsdk.PermissionOptionId = "allow_always"
	workspaceAccessRejectSessionID acpsdk.PermissionOptionId = "reject_session"
)

type workspaceAccessPrompter interface {
	RequestWorkspaceAccess(
		ctx context.Context,
		scope toolspkg.Scope,
		call toolspkg.CallRequest,
		descriptor toolspkg.Descriptor,
		prompt workspaceAccessPrompt,
	) (bool, error)
}

// workspaceAccessPrompt is one consent question. A read crossing offers "Always allow"; grant is
// the durable key that answer leaves for the same agent, tool, and target scope. A target that
// resolves to no owner has no key, yet asks the same question so the prompt reveals nothing.
type workspaceAccessPrompt struct {
	computerName, workspaceName, sessionTitle string
	place                                     string
	unresolvedTarget                          bool
	targetWorkspace                           string
	label                                     string
	remember                                  bool
	grant                                     *toolspkg.ApprovalGrantKey
}

type workspaceAccessPromptBridge struct {
	sessions               func() sessionPermissionRequester
	permissionWaitResolver acp.PermissionWaitResolver
	timeout                time.Duration
	consent                *workspaceAccessConsentCache
	grants                 toolspkg.ApprovalGrantStore
	logger                 *slog.Logger
}

var _ workspaceAccessPrompter = (*workspaceAccessPromptBridge)(nil)

func newWorkspaceAccessPromptBridge(
	sessions func() sessionPermissionRequester,
	timeout time.Duration,
	consent *workspaceAccessConsentCache,
	grants toolspkg.ApprovalGrantStore,
	logger *slog.Logger,
) *workspaceAccessPromptBridge {
	if logger == nil {
		logger = slog.Default()
	}
	return &workspaceAccessPromptBridge{
		sessions: sessions,
		timeout:  timeout,
		consent:  consent,
		grants:   grants,
		logger:   logger,
	}
}

func (b *workspaceAccessPromptBridge) RequestWorkspaceAccess(
	ctx context.Context,
	scope toolspkg.Scope,
	call toolspkg.CallRequest,
	descriptor toolspkg.Descriptor,
	prompt workspaceAccessPrompt,
) (bool, error) {
	if ctx == nil {
		return false, errors.New("daemon: workspace access prompt context is required")
	}
	if b == nil {
		return false, errors.New("daemon: workspace access prompt channel is unavailable")
	}
	sessionID := strings.TrimSpace(scope.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(call.SessionID)
	}
	if sessionID == "" || b.consent == nil {
		return false, errors.New("daemon: workspace access session or consent cache is unavailable")
	}
	return b.consent.ask(
		ctx,
		consentKey{sessionID, prompt.place},
		func(questionCtx context.Context) (workspaceaccess.Consent, bool, error) {
			return b.showQuestion(questionCtx, sessionID, scope, call, descriptor, prompt)
		},
	)
}

type reachTimeout struct {
	place string
	wait  time.Duration
}

func (e *reachTimeout) Error() string {
	return fmt.Sprintf("Nobody answered the question about %s in %s.", e.place, e.wait)
}

func (*reachTimeout) Unwrap() error { return context.DeadlineExceeded }

func (b *workspaceAccessPromptBridge) canRemember(prompt workspaceAccessPrompt, readOnly bool) bool {
	return b.grants != nil && readOnly && prompt.remember && (prompt.grant != nil || prompt.unresolvedTarget)
}

func workspaceAccessPromptRequest(
	sessionID string,
	call toolspkg.CallRequest,
	toolID toolspkg.ToolID,
	input map[string]any,
	title string,
) (acp.RequestPermissionRequest, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return acp.RequestPermissionRequest{}, fmt.Errorf("daemon: encode workspace access prompt: %w", err)
	}
	meta, err := acpsdk.NewMeta(map[string]any{
		acp.PermissionToolIDMetaKey: toolID.String(),
		acp.PermissionTurnIDMetaKey: call.TurnID,
	})
	if err != nil {
		return acp.RequestPermissionRequest{}, fmt.Errorf("daemon: encode workspace access metadata: %w", err)
	}
	return acp.RequestPermissionRequest{
		Meta:      meta,
		SessionId: acpsdk.SessionId(sessionID),
		ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: acpsdk.ToolCallId(toolApprovalCallID(call)),
			Title:      acpsdk.PatchSet(title),
			RawInput:   acpsdk.PatchSet(json.RawMessage(raw)),
			Status:     acpsdk.PatchSet(acpsdk.ToolCallStatusPending),
		},
	}, nil
}

func (b *workspaceAccessPromptBridge) showQuestion(
	ctx context.Context,
	sessionID string,
	scope toolspkg.Scope,
	call toolspkg.CallRequest,
	descriptor toolspkg.Descriptor,
	prompt workspaceAccessPrompt,
) (workspaceaccess.Consent, bool, error) {
	remember := b.canRemember(prompt, descriptor.ReadOnly)
	if remember && b.rememberedAllow(ctx, prompt.grant) {
		return "", true, nil
	}
	if b.sessions == nil {
		return "", false, errors.New("daemon: workspace access prompt channel is unavailable")
	}
	sessions := b.sessions()
	if sessions == nil {
		return "", false, errors.New("daemon: workspace access prompt channel is unavailable")
	}
	wait := toolApprovalBridge{timeout: b.timeout, permissionWaitResolver: b.permissionWaitResolver}
	timeout := wait.sessionRequestTimeout(sessionID, descriptor.ID)
	promptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	input, place, title := prompt.question(scope.AgentName, descriptor.ID, call)
	request, err := workspaceAccessPromptRequest(sessionID, call, descriptor.ID, input, title)
	if err != nil {
		return "", false, err
	}
	request.Options = workspaceAccessPromptOptions(remember)
	response, err := sessions.RequestPermission(promptCtx, sessionID, request)
	if errors.Is(promptCtx.Err(), context.DeadlineExceeded) || errors.Is(err, acp.ErrPermissionExpired) ||
		errors.Is(err, context.DeadlineExceeded) {
		return "", false, &reachTimeout{place: place, wait: timeout}
	}
	if err != nil {
		return "", false, fmt.Errorf("daemon: workspace access prompt failed: %w", err)
	}
	if promptCtx.Err() != nil {
		return "", false, promptCtx.Err()
	}
	outcome := response.Outcome
	if err := outcome.Validate(); err != nil {
		return "", false, fmt.Errorf("daemon: validate workspace access prompt outcome: %w", err)
	}
	if outcome.Selected == nil {
		return "", false, errors.New("daemon: workspace access prompt returned no selected outcome")
	}
	var consent workspaceaccess.Consent
	switch outcome.Selected.OptionId {
	case workspaceAccessAllowOnceID:
	case workspaceAccessAllowSessionID:
		consent = workspaceaccess.ConsentAllow
	case workspaceAccessRejectSessionID:
		return workspaceaccess.ConsentReject, false, nil
	case workspaceAccessAllowAlwaysID:
		if !remember {
			return "", false, errors.New("daemon: workspace access prompt selected an unavailable option")
		}
		if prompt.grant != nil {
			if err := b.rememberAllow(promptCtx, *prompt.grant); err != nil {
				return "", false, err
			}
		}
	default:
		return "", false, errors.New("daemon: workspace access prompt selected an unknown option")
	}
	toolspkg.MarkReachActionApproved(ctx, descriptor.ID)
	return consent, true, nil
}

func workspaceAccessPromptOptions(remember bool) []acpsdk.PermissionOption {
	options := []acpsdk.PermissionOption{
		{Kind: acpsdk.PermissionOptionKindAllowOnce, Name: "Allow once", OptionId: workspaceAccessAllowOnceID},
		{
			Kind:     acpsdk.PermissionOptionKindAllowAlways,
			Name:     "Allow for this session",
			OptionId: workspaceAccessAllowSessionID,
		},
	}
	if remember {
		options = append(
			options,
			acpsdk.PermissionOption{
				Kind:     acpsdk.PermissionOptionKindAllowAlways,
				Name:     "Always allow",
				OptionId: workspaceAccessAllowAlwaysID,
			},
		)
	}
	return append(
		options,
		acpsdk.PermissionOption{
			Kind:     acpsdk.PermissionOptionKindRejectAlways,
			Name:     "Reject",
			OptionId: workspaceAccessRejectSessionID,
		},
	)
}

// nativeAccessPromptSessionPrefix marks a prompt target that names a session rather than a
// workspace. The prompt never shows where the session lives, so it reads the same whether the
// session exists or not.
const nativeAccessPromptSessionPrefix = "session "

const workspaceAccessPromptToolIDKey = "tool_id"

// nativeAccessPromptProfilePrefix marks a prompt target that names another profile.
const nativeAccessPromptProfilePrefix = "profile "

const nativeAccessAllProjectsLabel = "All projects"

func workspaceAccessPromptInput(id toolspkg.ToolID, target string) map[string]any {
	target = strings.TrimSpace(target)
	if sessionID, ok := strings.CutPrefix(target, nativeAccessPromptSessionPrefix); ok {
		return map[string]any{workspaceAccessPromptToolIDKey: id.String(), "target_session_id": sessionID}
	}
	if profile, ok := strings.CutPrefix(target, nativeAccessPromptProfilePrefix); ok {
		return map[string]any{workspaceAccessPromptToolIDKey: id.String(), "target_profile": profile}
	}
	if computer, ok := strings.CutPrefix(target, "computer "); ok {
		return map[string]any{workspaceAccessPromptToolIDKey: id.String(), "target_computer_id": computer}
	}
	if target == nativeAccessAllProjectsLabel {
		return map[string]any{workspaceAccessPromptToolIDKey: id.String(), "all_profiles": true}
	}
	return map[string]any{workspaceAccessPromptToolIDKey: id.String(), "target_workspace_id": target}
}

func (prompt workspaceAccessPrompt) question(
	agent string, id toolspkg.ToolID, call toolspkg.CallRequest,
) (map[string]any, string, string) {
	input := workspaceAccessPromptInput(id, prompt.label)
	place := prompt.label
	if prompt.targetWorkspace != "" {
		if prompt.targetWorkspace == workspaceaccess.UserSelector {
			place += " in User scope"
		} else {
			place += " in workspace " + prompt.targetWorkspace
		}
		input["target_workspace_id"] = prompt.targetWorkspace
	}
	if agent == "" {
		agent = "This session"
	}
	title := agent + " wants to work in " + place
	action := workspaceAccessPromptAction(call.Input)
	if args, ok := action.(map[string]any); ok {
		if id == toolspkg.ToolIDTerminalExec {
			var command terminalExecInput
			args["risk"] = "unclassifiable"
			if err := json.Unmarshal(call.Input, &command); err == nil && command.Command != "" {
				args["risk"] = terminalPermissionRisk(
					terminalpkg.ClassifyArgv(append([]string{command.Command}, command.Args...), nil),
				)
			}
		}
		if input["target_computer_id"] != nil {
			for _, key := range []string{nativeSessionTargetInputKey, nativeWorkspaceInputKey, nativeProfileToolsProfileKey} {
				if value, ok := args[key].(string); ok && value != "" {
					if key == nativeWorkspaceInputKey {
						key = daemonWorkspaceIDKey
					}
					input["target_"+key] = value
				}
			}
		}
	}
	if prompt.computerName != "" {
		input["target_computer_name"] = prompt.computerName
	}
	if prompt.workspaceName != "" {
		input["target_workspace_name"] = prompt.workspaceName
	}
	if prompt.sessionTitle != "" {
		input["target_session_title"] = prompt.sessionTitle
	}
	input["action"] = action
	input["place"] = place
	input["agent"] = agent
	return input, place, title
}

// workspaceAccessPromptAction decodes the tool input so that the question can show each field.
func workspaceAccessPromptAction(input json.RawMessage) any {
	if len(input) == 0 {
		return map[string]any{}
	}
	var action any
	if err := json.Unmarshal(input, &action); err != nil {
		return string(input)
	}
	return action
}
