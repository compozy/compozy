package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"uuid"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/jonboulle/clockwork"
)

const (
	toolApprovalAllowOnceID            acpsdk.PermissionOptionId = "allow_once"
	toolApprovalAllowAlwaysID          acpsdk.PermissionOptionId = "allow_always"
	toolApprovalRejectOnceID           acpsdk.PermissionOptionId = "reject_once"
	toolApprovalRejectAlwaysID         acpsdk.PermissionOptionId = "reject_always"
	toolApprovalApprovedOnceLabel                                = "approved_once"
	toolApprovalAllowOnceName                                    = "Allow once"
	toolApprovalRejectOnceName                                   = "Reject once"
	terminalToolApprovalMinimumTimeout                           = 15 * time.Minute
)

var errToolApprovalRejected = errors.New("daemon: tool approval rejected")

type sessionPermissionRequester interface {
	RequestPermission(
		ctx context.Context,
		id string,
		req acp.RequestPermissionRequest,
	) (acp.RequestPermissionResponse, error)
}

type toolApprovalBridge struct {
	operationState         *bootState
	hold                   holdHostedFunc
	actions                *daemonActionGate
	execScope              func(context.Context, terminalpkg.ExecRequest) (string, []string)
	inspectExec            func(context.Context, terminalpkg.ExecRequest) bool
	registry               toolspkg.Registry
	permissionWaitResolver acp.PermissionWaitResolver
	sessions               func() sessionPermissionRequester
	timeout                time.Duration
	approvals              toolspkg.ApprovalTokenConsumer
	grants                 toolspkg.ApprovalGrantStore
	logger                 *slog.Logger
	clock                  clockwork.Clock
}

var _ toolspkg.ApprovalBridge = (*toolApprovalBridge)(nil)

func newToolApprovalBridge(
	sessions func() sessionPermissionRequester,
	timeout time.Duration,
	approvals toolspkg.ApprovalTokenConsumer,
	grants toolspkg.ApprovalGrantStore,
	logger *slog.Logger,
) *toolApprovalBridge {
	if logger == nil {
		logger = slog.Default()
	}
	return &toolApprovalBridge{
		sessions:  sessions,
		timeout:   timeout,
		approvals: approvals,
		grants:    grants,
		logger:    logger,
		clock:     clockwork.NewRealClock(),
	}
}

// RequestToolApproval retains invocation identity while applying one scoped approval.
func (b *toolApprovalBridge) RequestToolApproval(
	ctx context.Context,
	scope toolspkg.Scope,
	request *toolspkg.CallRequest,
	view *toolspkg.ToolView,
) error {
	if request == nil {
		return toolApprovalError("", "tool approval request is unavailable", toolspkg.ReasonApprovalUnreachable)
	}
	call := *request
	toolID := toolApprovalID(call, view)
	promptPolicy, err := terminalApprovalPromptPolicy(call, toolID)
	if err != nil {
		return err
	}
	providerToolCallID := strings.TrimSpace(call.ToolCallID)
	request.ToolCallID = toolApprovalCallID(call)
	if strings.TrimSpace(request.CorrelationID) == "" {
		request.CorrelationID = request.ToolCallID
	}
	call = *request
	descriptor := toolApprovalDescriptor(call, view)
	if b.useBoundActions(scope, &call) {
		return b.decideHosted(ctx, scope, request, view, promptPolicy, providerToolCallID)
	}
	if !promptPolicy.force {
		if handled, err := b.approveInspection(ctx, scope, request, view); handled {
			return err
		}
	}
	operationCall := call
	operationCall.Input = toolspkg.ApprovalOperationInput(descriptor, call.Input)
	// An operator call without a token already has its answer when the reach question showed this action.
	if scope.Operator && strings.TrimSpace(call.ApprovalToken) == "" &&
		b.consumeReachApproval(ctx, scope, request, toolID) {
		return nil
	}
	if handled, err := b.consumeLocalToolApproval(ctx, scope, operationCall); handled {
		if err == nil {
			setToolApprovalLabel(request, toolApprovalApprovedOnceLabel)
			b.logToolApprovalApplied(ctx, scope, *request, "approval_token")
		}
		return err
	}
	if !promptPolicy.force {
		exactGrant := toolspkg.SessionContinueReplacesSource(descriptor, call.Input)
		if handled, durableErr := b.consumeDurableToolApproval(ctx, scope, operationCall, toolID, exactGrant); handled {
			if durableErr == nil {
				setToolApprovalLabel(request, "approved_always")
				b.logToolApprovalApplied(ctx, scope, *request, "remembered_grant")
			}
			return durableErr
		}
	}
	if b.consumeReachApproval(ctx, scope, request, toolID) {
		return nil
	}
	sessions, sessionID, err := b.approvalSession(toolID, call.SessionID, scope.SessionID)
	if err != nil {
		return err
	}
	response, err := b.requestSessionToolApproval(
		ctx, sessions, sessionID, providerToolCallID, call, descriptor, view, promptPolicy.remember,
	)
	if err != nil {
		return err
	}
	err = b.applyToolApprovalOutcome(ctx, scope, operationCall, toolID, response.Outcome, promptPolicy.remember)
	if err == nil {
		setToolApprovalLabel(request, toolApprovalOutcomeLabel(response.Outcome))
		b.logToolApprovalApplied(ctx, scope, *request, "permission_response")
	}
	return err
}

func (b *toolApprovalBridge) useBoundActions(scope toolspkg.Scope, call *toolspkg.CallRequest) bool {
	return b.actions != nil && !scope.Operator && scope.RemoteCaller == nil &&
		(call.SessionID != "" || scope.SessionID != "")
}

// consumeReachApproval applies the answer of a reach question that showed the complete action.
func (b *toolApprovalBridge) consumeReachApproval(
	ctx context.Context, scope toolspkg.Scope, request *toolspkg.CallRequest, toolID toolspkg.ToolID,
) bool {
	if !toolspkg.ConsumeReachActionApproval(ctx, toolID) {
		return false
	}
	setToolApprovalLabel(request, toolApprovalApprovedOnceLabel)
	b.logToolApprovalApplied(ctx, scope, *request, "reach_question")
	return true
}

// logToolApprovalApplied links decisions to dispatch outcomes without recording command input.
func (b *toolApprovalBridge) logToolApprovalApplied(
	ctx context.Context,
	scope toolspkg.Scope,
	call toolspkg.CallRequest,
	source string,
) {
	if b == nil || b.logger == nil {
		return
	}
	b.logger.InfoContext(ctx, "native tool approval applied",
		"tool_id", call.ToolID, "request_id", call.ToolCallID, "correlation_id", call.CorrelationID,
		"session_id", call.SessionID, "run_id", call.RunID, "generation", call.Generation,
		"workspace_id", scope.WorkspaceID, "profile_id", scope.ProfileID,
		"agent_name", call.AgentName, "approval", call.ApprovalLabel, "source", source)
}

type toolApprovalPromptPolicy struct {
	force    bool
	remember bool
}

func terminalApprovalPromptPolicy(
	call toolspkg.CallRequest,
	toolID toolspkg.ToolID,
) (toolApprovalPromptPolicy, error) {
	if toolID != toolspkg.ToolIDTerminalExec {
		return toolApprovalPromptPolicy{remember: true}, nil
	}
	var input terminalExecInput
	if err := json.Unmarshal(call.Input, &input); err != nil {
		return toolApprovalPromptPolicy{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			toolID,
			"terminal command approval input is invalid",
			errors.Join(toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		)
	}
	if err := input.execRequest().ValidateRestartable(); err != nil {
		return toolApprovalPromptPolicy{}, terminalToolError(toolID, err)
	}
	classification := terminalpkg.ClassifyExec(input.execRequest(), nil, nil)
	if classification.Verdict == terminalpkg.CommandVerdictDenied {
		return toolApprovalPromptPolicy{}, nativeCommandToolError(
			toolspkg.ErrorCodeDenied,
			toolID,
			"terminal command is blocked by the irreversible-operation policy",
			toolspkg.ErrToolDenied,
			toolspkg.ReasonPolicyDenied,
		)
	}
	if terminalApprovalMustBeForced(classification) ||
		(call.ActorKind == string(terminalpkg.ActorKindHuman) && call.SessionID != "") {
		return toolApprovalPromptPolicy{force: true}, nil
	}
	return toolApprovalPromptPolicy{remember: true}, nil
}

func setToolApprovalLabel(call *toolspkg.CallRequest, label string) {
	if call != nil {
		call.ApprovalGranted = true
		call.ApprovalLabel = label
	}
}

func toolApprovalOutcomeLabel(outcome acpsdk.RequestPermissionOutcome) string {
	if outcome.Selected != nil && outcome.Selected.OptionId == toolApprovalAllowAlwaysID {
		return "approved_always"
	}
	return toolApprovalApprovedOnceLabel
}

func (b *toolApprovalBridge) requestSessionToolApproval(
	ctx context.Context,
	sessions sessionPermissionRequester,
	sessionID string,
	providerToolCallID string,
	call toolspkg.CallRequest,
	descriptor toolspkg.Descriptor,
	view *toolspkg.ToolView,
	remember bool,
) (acp.RequestPermissionResponse, error) {
	toolID := toolApprovalID(call, view)
	inputDigest, err := toolspkg.ApprovalInputDigest(toolspkg.ApprovalOperationInput(descriptor, call.Input), "")
	if err != nil {
		return acp.RequestPermissionResponse{}, err
	}
	timeout := b.sessionRequestTimeout(sessionID, toolID)
	clock := b.clock
	if clock == nil {
		clock = clockwork.NewRealClock()
	}
	approvalCtx, cancel := context.WithCancelCause(ctx)
	timer := clock.AfterFunc(timeout, func() { cancel(context.DeadlineExceeded) })
	defer cancel(context.Canceled)
	defer timer.Stop()
	requestID := toolApprovalCallID(call)
	values := map[string]any{
		acp.PermissionRequestIDMetaKey: requestID,
		acp.PermissionTurnIDMetaKey:    call.TurnID,
		acp.PermissionToolIDMetaKey:    toolID.String(),
		"compozy_input_digest":         inputDigest,
	}
	if providerToolCallID != "" {
		values[acp.PermissionProviderToolCallIDMetaKey] = providerToolCallID
	}
	meta, err := acpsdk.NewMeta(values)
	if err != nil {
		return acp.RequestPermissionResponse{}, fmt.Errorf("daemon: encode approval metadata: %w", err)
	}

	response, err := sessions.RequestPermission(
		approvalCtx,
		sessionID,
		acp.RequestPermissionRequest{
			Meta:      meta,
			SessionId: acpsdk.SessionId(sessionID),
			ToolCall: acpsdk.ToolCallUpdate{
				ToolCallId: acpsdk.ToolCallId(requestID),
				Title:      acpsdk.PatchSet(toolApprovalTitle(descriptor)),
				Kind:       acpsdk.PatchSet(toolApprovalKind(descriptor, call.Input)),
				RawInput:   toolApprovalRawInput(call.Input),
				Status:     acpsdk.PatchSet(acpsdk.ToolCallStatusPending),
			},
			Options: toolApprovalOptions(remember),
		},
	)
	if errors.Is(err, acp.ErrPermissionExpired) || errors.Is(context.Cause(approvalCtx), context.DeadlineExceeded) &&
		(err != nil || response.Outcome.Cancelled != nil) { //nolint:misspell // ACP SDK field uses British spelling.
		return acp.RequestPermissionResponse{}, toolApprovalError(
			toolID, "tool approval timed out", toolspkg.ReasonApprovalTimedOut,
		)
	}
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
			return acp.RequestPermissionResponse{}, toolApprovalError(
				toolID,
				"tool approval was canceled",
				toolspkg.ReasonApprovalCanceled,
			)
		default:
			return acp.RequestPermissionResponse{}, toolApprovalError(
				toolID,
				fmt.Sprintf("tool approval channel is unreachable: %v", err),
				toolspkg.ReasonApprovalUnreachable,
			)
		}
	}
	return response, nil
}

func (b *toolApprovalBridge) requestTimeout(toolID toolspkg.ToolID) time.Duration {
	timeout := b.timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	if strings.HasPrefix(toolID.String(), "compozy__terminal_") && timeout < terminalToolApprovalMinimumTimeout {
		return terminalToolApprovalMinimumTimeout
	}
	return timeout
}

func (b *toolApprovalBridge) consumeLocalToolApproval(
	ctx context.Context,
	scope toolspkg.Scope,
	call toolspkg.CallRequest,
) (bool, error) {
	if b == nil || b.approvals == nil {
		return false, nil
	}
	if !scope.Operator && strings.TrimSpace(call.ApprovalToken) == "" {
		return false, nil
	}
	return true, b.approvals.ConsumeToolApproval(ctx, scope, call)
}

func toolApprovalID(call toolspkg.CallRequest, view *toolspkg.ToolView) toolspkg.ToolID {
	if view != nil && view.Descriptor.ID != "" {
		return view.Descriptor.ID
	}
	return call.ToolID
}

func toolApprovalDescriptor(call toolspkg.CallRequest, view *toolspkg.ToolView) toolspkg.Descriptor {
	if view != nil {
		return view.Descriptor
	}
	return toolspkg.Descriptor{ID: call.ToolID}
}

func toolApprovalOptions(remember bool) []acpsdk.PermissionOption {
	allowOnce := acpsdk.PermissionOption{
		Kind: acpsdk.PermissionOptionKindAllowOnce, Name: toolApprovalAllowOnceName,
		OptionId: toolApprovalAllowOnceID,
	}
	rejectOnce := acpsdk.PermissionOption{
		Kind: acpsdk.PermissionOptionKindRejectOnce, Name: toolApprovalRejectOnceName,
		OptionId: toolApprovalRejectOnceID,
	}
	if !remember {
		return []acpsdk.PermissionOption{allowOnce, rejectOnce}
	}
	return []acpsdk.PermissionOption{
		allowOnce,
		{Kind: acpsdk.PermissionOptionKindAllowAlways, Name: "Allow always", OptionId: toolApprovalAllowAlwaysID},
		rejectOnce,
		{Kind: acpsdk.PermissionOptionKindRejectAlways, Name: "Reject always", OptionId: toolApprovalRejectAlwaysID},
	}
}

func toolApprovalCallID(call toolspkg.CallRequest) string {
	for _, value := range []string{call.ToolCallID, call.CorrelationID} {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return uuid.NewV4().String()
}

func toolApprovalTitle(descriptor toolspkg.Descriptor) string {
	if title := strings.TrimSpace(descriptor.Presentation().DisplayTitle); title != "" {
		return title
	}
	return descriptor.ID.String()
}

func toolApprovalKind(descriptor toolspkg.Descriptor, input json.RawMessage) acpsdk.ToolKind {
	switch {
	case descriptor.ReadOnly && descriptor.Risk == toolspkg.RiskRead:
		return acpsdk.ToolKindRead
	case descriptor.Destructive || descriptor.Risk == toolspkg.RiskDestructive,
		toolApprovalStopsSession(descriptor.ID, input), toolspkg.SessionContinueReplacesSource(descriptor, input):
		return acpsdk.ToolKindDelete
	case descriptor.OpenWorld || descriptor.Risk == toolspkg.RiskOpenWorld:
		return acpsdk.ToolKindFetch
	default:
		return acpsdk.ToolKindExecute
	}
}

// toolApprovalStopsSession reports a stop-first archive, which stops a live
// session like the destructive session_stop even though plain archive does not.
func toolApprovalStopsSession(id toolspkg.ToolID, input json.RawMessage) bool {
	if id != toolspkg.ToolIDSessionArchive {
		return false
	}
	var archive struct {
		Stop bool `json:"stop"`
	}
	return json.Unmarshal(input, &archive) == nil && archive.Stop
}

// The digest check validates the input. Preserve integers and isolate the pending request.
func toolApprovalRawInput(input json.RawMessage) acpsdk.Patch[json.RawMessage] {
	if len(input) == 0 {
		return acpsdk.PatchSet(json.RawMessage(`{}`))
	}
	if bytes.Equal(bytes.TrimSpace(input), []byte("null")) {
		return acpsdk.Patch[json.RawMessage]{}
	}
	return acpsdk.PatchSet(acp.CloneRawMessage(input))
}

func toolApprovalError(id toolspkg.ToolID, message string, reason toolspkg.ReasonCode) error {
	if reason == toolspkg.ReasonApprovalTimedOut {
		message = "Tool approval expired because nobody answered. Elapsed time is not approval. " +
			"Do not repeat the unchanged request; finish unaffected work and tell the operator what needs approval. " +
			"Ask the operator to prompt the session to clear the expired request before retrying."
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeApprovalRequired,
		id,
		message,
		toolspkg.ErrToolApprovalRequired,
		toolspkg.ReasonApprovalRequired,
		reason,
	)
}

func toolApprovalRejectedError(id toolspkg.ToolID) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeApprovalRequired,
		id,
		"Tool approval was rejected. Do not repeat the unchanged request; "+
			"finish unaffected work and tell the operator what needs approval.",
		errors.Join(toolspkg.ErrToolApprovalRequired, errToolApprovalRejected),
		toolspkg.ReasonApprovalRequired,
	)
}

func (b *toolApprovalBridge) approvalSession(
	toolID toolspkg.ToolID, callSession, scopeSession string,
) (sessionPermissionRequester, string, error) {
	var sessions sessionPermissionRequester
	if b != nil && b.sessions != nil {
		sessions = b.sessions()
	}
	if sessions == nil {
		return nil, "", toolApprovalError(
			toolID,
			"tool approval channel is unreachable",
			toolspkg.ReasonApprovalUnreachable,
		)
	}
	sessionID := strings.TrimSpace(callSession)
	if sessionID == "" {
		sessionID = strings.TrimSpace(scopeSession)
	}
	if sessionID == "" {
		return nil, "", toolApprovalError(
			toolID,
			"tool approval session is unavailable",
			toolspkg.ReasonApprovalUnreachable,
		)
	}
	return sessions, sessionID, nil
}
