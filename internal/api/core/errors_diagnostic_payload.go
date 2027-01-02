package core

import (
	"cmp"
	"errors"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/heartbeat/source"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	automationpkg "github.com/compozy/compozy/internal/automation"
	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/heartbeat"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	successorSessionIDKey = "successor_session_id"
	// attachmentNotFoundCode separates an attachment that retention removed from a missing session.
	attachmentNotFoundCode = "attachment_not_found"
)

func checkDiagnosticCode(err error) string {
	if errors.Is(err, automationpkg.ErrPrecheckNotApproved) {
		return "precheck_not_approved"
	}
	if errors.Is(err, automationpkg.ErrPrecheckPrivateAddress) {
		return "precheck_private_address"
	}
	for _, sentinel := range []error{
		automationpkg.ErrInvalidRequiredRead, heartbeat.ErrConflictingCheckMode,
		heartbeat.ErrPreviewFields, heartbeat.ErrInvalidCheckMode,
		automationpkg.ErrJobExpired, automationpkg.ErrInvalidScheduleTimezone, automationpkg.ErrInvalidScheduleTime,
		automationpkg.ErrInvalidExpiresAt,
		automationpkg.ErrActRequiresSchedule, automationpkg.ErrActionNotFound, automationpkg.ErrActionNeedsCheckMode,
	} {
		if errors.Is(err, sentinel) {
			return sentinel.Error()
		}
	}
	if invalid, ok := errors.AsType[*heartbeat.DiagnosticError](err); ok {
		for _, diag := range invalid.Diagnostics {
			if diag.Code == "invalid_active_days" {
				return diag.Code
			}
		}
	}
	return ""
}

func errorPayloadForMessage(message string, err error) contract.ErrorPayload {
	message = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(message))
	payload := contract.ErrorPayload{Error: message}
	if enrichConversationRewindError(&payload, err) {
		return payload
	}
	if code := checkDiagnosticCode(err); code != "" {
		payload.Code = code
		return payload
	}
	if code := session.MoveErrorCode(err); code != "" {
		payload.Code = code
		return payload
	}
	if rotated, ok := errors.AsType[*store.SessionSupersededError](err); ok {
		payload.Code = "session_superseded"
		payload.Details = map[string]string{currentMainSessionIDKey: rotated.CurrentMainSessionID}
		return payload
	}
	if replaced, ok := errors.AsType[*store.SessionReplacedError](err); ok {
		payload.Code = "session_replaced"
		payload.Details = map[string]string{successorSessionIDKey: replaced.SuccessorID}
		return payload
	}
	if refusal := workAdmissionErrorPayload(err); refusal != nil {
		return *refusal
	}
	if enrichPromptStartRefusal(&payload, err) {
		return payload
	}
	enrichDefinitionError(&payload, err)
	enrichWorkspaceLifecycleError(&payload, err)
	if errors.Is(err, workspace.ErrWorkspaceRootMissing) {
		payload.Code = workspaceRootMissingCode
	}
	if errors.Is(err, store.ErrWorkspaceArchived) {
		payload.Code = "workspace_archived"
	}
	if breadth, ok := errors.AsType[*workspaceBreadthError](err); ok {
		payload.Code = breadth.code
	}
	enrichWorkspaceConfigError(&payload, err)
	for _, sentinel := range []error{
		session.ErrCreateScopeConflict,
		workspace.ErrWorkspaceNameReserved,
		workspace.ErrUserScopeUnsupported,
		workspace.ErrUserScopeWorktreeUnsupported,
		workspace.ErrUserScopeWorkDirInvalid,
	} {
		if errors.Is(err, sentinel) {
			payload.Code = sentinel.Error()
			break
		}
	}
	enrichOperationError(&payload, err)
	enrichSessionLifecycleError(&payload, err)
	enrichDerivedError(&payload, err)
	if code := SessionReparentErrorCode(err); code != "" {
		payload.Code = code
	}
	if errors.Is(err, workspace.ErrOperatorHomeWorkspace) {
		payload.Code = "workspace_home_forbidden"
	}
	if code := IngressErrorCode(err); code != "" {
		payload.Code = code
	}
	enrichRelatedOperationErrors(&payload, err)
	enrichProviderEnabledError(&payload, err)
	payload.Diagnostic = errorDiagnosticItem(message, err)
	enrichSessionInputError(&payload, err)
	enrichRequestTimeoutError(&payload, err)
	return payload
}

func enrichSessionLifecycleError(payload *contract.ErrorPayload, err error) {
	if errors.Is(err, session.ErrSessionArchiveRequiresStopped) {
		payload.Code = "session_archive_requires_stopped"
	}
	if errors.Is(err, attachmentspkg.ErrNotFound) {
		payload.Code = attachmentNotFoundCode
	}
	if errors.Is(err, session.ErrRuntimeSelectionWidensPermissions) {
		payload.Code = "runtime_change_widens_permissions"
	}
	// Later and pin refusals are distinct sentinels, so at most one names a code.
	if code := cmp.Or(sessionLaterErrorCode(err), sessionPinErrorCode(err)); code != "" {
		payload.Code = code
	}
	if code := attentionSeenErrorCode(err); code != "" {
		payload.Code = code
	}
	if errors.Is(err, session.ErrBoardFilterInvalid) {
		payload.Code = "session_list_query_invalid"
	}
}

// enrichDerivedError names derive refusals; side refusals also carry their fixed message.
func enrichRelatedOperationErrors(payload *contract.ErrorPayload, err error) {
	if code := WorktreeErrorCode(err); code != "" {
		payload.Code = code
	}
	enrichWorktreeError(payload, err)
	if code := SessionProfileMoveErrorCode(err); code != "" {
		payload.Code = code
	}
	if reason, ok := errors.AsType[*looppkg.ReasonError](err); ok {
		payload.Code = string(reason.Code)
		payload.Details = lifecycleReasonDetails(reason.Meta)
	}
}

func enrichDerivedError(payload *contract.ErrorPayload, err error) {
	if code := DeriveErrorCode(err); code != "" {
		payload.Code = code
		if message := session.SideErrorMessage(err); message != "" {
			payload.Error = message
		}
	}
}

func enrichWorkspaceLifecycleError(payload *contract.ErrorPayload, err error) {
	enrichWorkspaceBusyError(payload, err)
	enrichWorkspaceRemovalError(payload, err)
}

func enrichWorkspaceBusyError(payload *contract.ErrorPayload, err error) {
	if busy, ok := errors.AsType[*workspace.BusyError](err); ok {
		payload.Code = "workspace_busy"
		for _, blocker := range busy.Blockers {
			payload.Blockers = append(payload.Blockers, contract.WorkspaceArchiveBlocker{
				Kind: blocker.Kind, ID: blocker.ID, Name: blocker.Name,
			})
		}
	}
}

func enrichShellConfigValidationError(payload *contract.ErrorPayload, err error) {
	validation, ok := errors.AsType[compozyconfig.ValidationError](err)
	if ok && validation.Code == "shell_config_invalid" {
		payload.Code = validation.Code
	}
}

func enrichOperationError(payload *contract.ErrorPayload, err error) {
	if enrichAgentCommandError(payload, err) {
		return
	}
	enrichShellConfigValidationError(payload, err)
	switch queueCode := sessionQueueErrorCode(err); {
	case errors.Is(err, session.ErrSessionNotFound), errors.Is(err, store.ErrSessionNotFound),
		errors.Is(err, errWorkspaceScopedResourceNotFound):
		payload.Code = sessionNotFoundCode
	case errors.Is(err, workspace.ErrWorkspaceReserved), errors.Is(err, session.ErrWorkspaceSelectionReserved):
		payload.Code = "workspace_reserved"
	case errors.Is(err, session.ErrWorkspaceSelectionInvalid):
		payload.Code = workspaceBreadthInvalidCode
	case errors.Is(err, session.ErrListQueryInvalid):
		payload.Code = cmdPaletteInvalidRequestError
	case errors.Is(err, session.ErrSubagentArchiveFollows), errors.Is(err, store.ErrSubagentArchiveFollowsParent):
		payload.Code = "subagent_archive_follows_parent"
		payload.Error = "Subagent sessions are archived with their parent session."
	case errors.Is(err, session.ErrSessionArchiveStopFailed):
		payload.Code = "session_archive_stop_failed"
	case errors.Is(err, session.ErrCompactionUnsupported):
		payload.Code = "compaction_unsupported"
	case errors.Is(err, session.ErrPromptInProgress):
		payload.Code = "session_busy"
	case errors.Is(err, settingspkg.ErrMCPServerNameTaken):
		payload.Code = "mcp_server_name_taken"
	case errors.Is(err, session.ErrActiveTurnMismatch):
		payload.Code = "active_turn_mismatch"
		if fence, ok := errors.AsType[*session.ActiveTurnMismatchError](err); ok {
			payload.CurrentTurnID = fence.CurrentTurnID
		}
	case errors.Is(err, store.ErrSessionPromptIdempotencyConflict),
		errors.Is(err, store.ErrSessionPromptMessageConflict), errors.Is(err, store.ErrSessionInputMutationConflict):
		payload.Code = "send_conflict"
	case queueCode != "":
		payload.Code = queueCode
	case errors.Is(err, session.ErrSessionMessageHopLimit):
		payload.Code = "message_hop_limit"
	case errors.Is(err, session.ErrSessionMessageRateLimited):
		payload.Code = "message_rate_limited"
		payload.Details = sessionMessageRateLimitDetails(err)
	case errors.Is(err, session.ErrPromptNotInProgress), errors.Is(err, session.ErrSessionNotActive),
		errors.Is(err, session.ErrSessionArchived), errors.Is(err, store.ErrSessionArchived):
		payload.Code = "session_not_promptable"
	default:
		payload.Code = cmp.Or(subagentActionErrorCode(err), payload.Code)
	}
}

func enrichAgentCommandError(payload *contract.ErrorPayload, err error) bool {
	switch {
	case errors.Is(err, session.ErrInvalidCommand):
		payload.Code = "invalid_command"
	case errors.Is(err, session.ErrCommandNotAgentScoped):
		payload.Code = "command_not_agent_scoped"
	case errors.Is(err, session.ErrCommandUnavailable), errors.Is(err, commandpkg.ErrUnavailable):
		payload.Code = "command_unavailable"
		if unavailable, ok := errors.AsType[*session.CommandUnavailableError](err); ok &&
			strings.TrimSpace(unavailable.Reason) != "" {
			payload.Details = map[string]string{"unavailable_reason": unavailable.Reason}
		}
	case errors.Is(err, session.ErrCommandNotAdvertised):
		payload.Code = "command_not_advertised"
	case errors.Is(err, session.ErrCommandCatalogRevisionMismatch):
		payload.Code = "catalog_revision_mismatch"
	case errors.Is(err, session.ErrCommandRewritten):
		payload.Code = "command_rewritten"
	case errors.Is(err, session.ErrCommandAgentMismatch):
		payload.Code = "command_agent_mismatch"
	case errors.Is(err, session.ErrCommandIngressForbidden):
		payload.Code = terminalTransportForbidden
	default:
		return false
	}
	return true
}

func sessionQueueErrorCode(err error) string {
	switch {
	case errors.Is(err, store.ErrSessionInputQueueFull):
		return "queue_full"
	case errors.Is(err, store.ErrSessionInputQueueChanged):
		return "queue_changed"
	case errors.Is(err, store.ErrSessionInputAgentAuthored):
		return "input_agent_authored"
	default:
		return ""
	}
}

func enrichWorktreeError(payload *contract.ErrorPayload, err error) {
	if errors.Is(err, store.ErrSessionWorktreeConflict) {
		payload.Code = "session_worktree_conflict"
	}
	if refusal, ok := errors.AsType[*worktree.RefusalError](err); ok && refusal.Detail != "" {
		detail := diagnosticspkg.Redact(actorpkg.RedactClaimTokens(refusal.Detail))
		payload.Details = map[string]string{"detail": detail}
		if errors.Is(err, worktree.ErrBranchHeld) {
			payload.Details["worktree_path"] = detail
		}
	}
	if cause := worktree.ForgeFailureCause(err); cause != "" {
		payload.Details = map[string]string{"cause": cause}
	}
}

// errorDiagnosticItem returns the structured diagnostic an error carries, if any.
func errorDiagnosticItem(message string, err error) *contract.DiagnosticItem {
	if item, ok := diagnosticspkg.ItemFromError(err); ok {
		return &item
	}
	if errors.Is(err, compozyconfig.ErrAgentNameReserved) {
		item := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
			ID:            "agent.name.reserved",
			Code:          contract.CodeAgentNameReserved,
			Category:      contract.CategoryConfig,
			Title:         "Agent name is reserved",
			Message:       message,
			Severity:      contract.SeverityError,
			DataFreshness: contract.FreshnessLive,
		})
		return &item
	}
	code := diagnosticCodeFromError(err)
	if code == "" {
		return nil
	}
	category, ok := contract.DiagnosticCodeCategory(code)
	if !ok {
		return nil
	}
	item := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
		ID:            strings.ReplaceAll(code, "_", "."),
		Code:          code,
		Category:      category,
		Title:         diagnosticFallbackTitle(code),
		Message:       message,
		Severity:      contract.SeverityError,
		DataFreshness: contract.FreshnessLive,
	})
	return &item
}

// diagnosticFallbackTitle names coded errors that carry no title of their own.
func diagnosticFallbackTitle(code string) string {
	switch code {
	case contract.CodeProviderDisabled:
		return "Provider is disabled"
	case contract.CodeProviderDefaultDisableRejected:
		return "Default provider can't be disabled"
	default:
		return "Role operation failed"
	}
}

func lifecycleReasonDetails(meta map[string]string) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	details := make(map[string]string, len(meta))
	for key, value := range meta {
		details[key] = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(value))
	}
	return details
}

type diagnosticCodeCarrier interface {
	error
	DiagnosticCode() string
}

func diagnosticCodeFromError(err error) string {
	switch {
	case errors.Is(err, store.ErrSessionPromptDispatchIndeterminate):
		return contract.CodePromptDispatchIndeterminate
	case errors.Is(err, store.ErrSessionPromptIdempotencyConflict):
		return contract.CodePromptIdempotencyConflict
	case errors.Is(err, store.ErrSessionPromptMessageConflict):
		return contract.CodePromptMessageIdentityConflict
	}
	carrier, ok := errors.AsType[diagnosticCodeCarrier](err)
	if !ok {
		return ""
	}
	return strings.TrimSpace(carrier.DiagnosticCode())
}

// sessionMessageRateLimitDetails exposes the refused budget so callers can back off without parsing text.
func sessionMessageRateLimitDetails(err error) map[string]string {
	limit, ok := errors.AsType[*session.MessageRateLimitError](err)
	if !ok {
		return nil
	}
	return map[string]string{
		"target_session_id":   limit.TargetSessionID,
		limitKey:              strconv.Itoa(limit.Limit),
		"window":              limit.Window.String(),
		"retry_after_seconds": strconv.FormatInt(int64(limit.RetryAfter.Seconds()), 10),
	}
}

func enrichWorkspaceConfigError(payload *contract.ErrorPayload, err error) {
	if errors.Is(err, compozyconfig.ErrWorkspaceConfigInvalid) {
		payload.Code = "workspace_config_invalid"
		if unknown, ok := errors.AsType[*compozyconfig.UnknownKeysError](err); ok {
			payload.ConfigPath = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(unknown.Path))
			payload.UnknownKeys = make([]string, len(unknown.Keys))
			for i, key := range unknown.Keys {
				payload.UnknownKeys[i] = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(key))
			}
		}
	}
}

// enrichProviderEnabledError maps the disabled-provider gate and the default-provider lock ahead of
// generic provider codes.
func enrichProviderEnabledError(payload *contract.ErrorPayload, err error) {
	switch {
	case errors.Is(err, compozyconfig.ErrProviderDisabled):
		payload.Code = contract.CodeProviderDisabled
	case errors.Is(err, compozyconfig.ErrProviderDefaultDisableRejected):
		payload.Code = contract.CodeProviderDefaultDisableRejected
	}
}

func enrichDefinitionError(payload *contract.ErrorPayload, err error) {
	if failure, ok := errors.AsType[*runtimemcp.ImportError](err); ok {
		payload.Code = failure.Code
		payload.Error = diagnosticspkg.Redact(actorpkg.RedactClaimTokens(failure.Message))
	}
	if declaration, ok := errors.AsType[*settingspkg.ProjectDeclarationError](err); ok {
		payload.Code = declaration.Code
	}
	if approval, ok := errors.AsType[*settingspkg.MCPApprovalError](err); ok {
		payload.Code = approval.Code
	}
	if cause, ok := errors.AsType[*source.Error](err); ok {
		payload.Code = string(cause.Code)
	}
	if _, ok := errors.AsType[*agentNotFoundError](err); ok {
		payload.Code = deriveCodeAgentNotFound
	}
	for code, target := range map[string]error{
		"session_superseded":         store.ErrSessionSuperseded,
		"agent_kind_immutable":       compozyconfig.ErrAgentKindImmutable,
		"agent_kind_invalid":         compozyconfig.ErrAgentKindInvalid,
		"agent_display_name_invalid": compozyconfig.ErrAgentDisplayNameInvalid,
		"agent_description_invalid":  compozyconfig.ErrAgentDescriptionInvalid,
		"agent_appearance_invalid":   compozyconfig.ErrAgentAppearanceInvalid,
	} {
		if errors.Is(err, target) {
			payload.Code = code
		}
	}
}

func sessionWasReplaced(err error) bool {
	_, ok := errors.AsType[*store.SessionReplacedError](err)
	return ok
}
