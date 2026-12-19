package browser

import "net/http"

type ErrorCode string

const (
	ErrorCodeDisabled                   ErrorCode = "browser_disabled"
	ErrorCodeOperatorOnly               ErrorCode = "browser_operator_only"
	ErrorCodeTabNotFound                ErrorCode = "browser_tab_not_found"
	ErrorCodeTabLimitReached            ErrorCode = "browser_tab_limit_reached"
	ErrorCodeProcessLimitReached        ErrorCode = "browser_process_limit_reached"
	ErrorCodeEngineInstalling           ErrorCode = "browser_engine_installing"
	ErrorCodeHostSetupRequired          ErrorCode = "browser_host_setup_required"
	ErrorCodeUnsupportedPlatform        ErrorCode = "browser_unsupported_platform"
	ErrorCodeStaleRef                   ErrorCode = "browser_stale_ref"
	ErrorCodeStalePrompt                ErrorCode = "browser_stale_prompt"
	ErrorCodeControlHuman               ErrorCode = "browser_control_human"
	ErrorCodeControlLost                ErrorCode = "browser_control_lost"
	ErrorCodeControlAgentConflict       ErrorCode = "browser_control_agent_conflict"
	ErrorCodeAnnotating                 ErrorCode = "browser_annotating"
	ErrorCodeDevToolsOpen               ErrorCode = "browser_devtools_open"
	ErrorCodeNavigationBlocked          ErrorCode = "browser_navigation_blocked"
	ErrorCodeSecretOriginMismatch       ErrorCode = "browser_secret_origin_mismatch"
	ErrorCodeTabTaintedEvaluateDenied   ErrorCode = "browser_tab_tainted_evaluate_denied"
	ErrorCodeProfileImmutable           ErrorCode = "browser_profile_immutable"
	ErrorCodeProfileRuntimeConflict     ErrorCode = "browser_profile_runtime_conflict"
	ErrorCodeProfileLimitReached        ErrorCode = "browser_profile_limit_reached"
	ErrorCodeIncognitoPersistenceDenied ErrorCode = "browser_incognito_persistence_denied"
	ErrorCodeCookieImportDisabled       ErrorCode = "browser_cookie_import_disabled"
	ErrorCodeImportUnavailable          ErrorCode = "browser_import_unavailable"
	ErrorCodeImportSourceRunning        ErrorCode = "browser_import_source_running"
	ErrorCodeImportNeedsFullDiskAccess  ErrorCode = "browser_import_needs_full_disk_access"
	ErrorCodeImportKeychainDenied       ErrorCode = "browser_import_keychain_denied"
	ErrorCodeNoFileChooser              ErrorCode = "browser_no_file_chooser"
	ErrorCodeLoginRequestPending        ErrorCode = "browser_login_request_pending"
	ErrorCodeRelayAlreadyConnected      ErrorCode = "browser_relay_already_connected"
	ErrorCodeResultTooLarge             ErrorCode = "browser_result_too_large"
	ErrorCodeTimeout                    ErrorCode = "browser_timeout"
	ErrorCodeDesktopUnavailable         ErrorCode = "browser_desktop_unavailable"
	ErrorCodeCapabilityDenied           ErrorCode = "capability_denied"
	ErrorCodePermissionDenied           ErrorCode = "permission_denied"
	ErrorCodeInvalidRequest             ErrorCode = "invalid_request"
	ErrorCodeRemoteScopeDenied          ErrorCode = "remote_scope_denied"
)

// CapabilityDeniedRPC is the extension host error for an undeclared method.
const CapabilityDeniedRPC = -32001

func HTTPStatus(code ErrorCode) int {
	switch code {
	case ErrorCodeDisabled,
		ErrorCodeOperatorOnly,
		ErrorCodeNavigationBlocked,
		ErrorCodeSecretOriginMismatch,
		ErrorCodeTabTaintedEvaluateDenied,
		ErrorCodeCookieImportDisabled,
		ErrorCodeImportNeedsFullDiskAccess,
		ErrorCodeImportKeychainDenied,
		ErrorCodePermissionDenied,
		ErrorCodeRemoteScopeDenied,
		ErrorCodeCapabilityDenied:
		return 403
	case ErrorCodeTabNotFound:
		return 404
	case ErrorCodeTabLimitReached,
		ErrorCodeProcessLimitReached,
		ErrorCodeStaleRef,
		ErrorCodeStalePrompt,
		ErrorCodeControlHuman,
		ErrorCodeControlLost,
		ErrorCodeControlAgentConflict,
		ErrorCodeAnnotating,
		ErrorCodeDevToolsOpen,
		ErrorCodeProfileImmutable,
		ErrorCodeProfileRuntimeConflict,
		ErrorCodeProfileLimitReached,
		ErrorCodeIncognitoPersistenceDenied,
		ErrorCodeImportSourceRunning,
		ErrorCodeNoFileChooser,
		ErrorCodeLoginRequestPending,
		ErrorCodeRelayAlreadyConnected,
		ErrorCodeDesktopUnavailable:
		return 409
	case ErrorCodeEngineInstalling:
		return 202
	case ErrorCodeHostSetupRequired, ErrorCodeImportUnavailable:
		return 503
	case ErrorCodeUnsupportedPlatform:
		return 422
	case ErrorCodeResultTooLarge:
		return 413
	case ErrorCodeTimeout:
		return 504
	case ErrorCodeInvalidRequest:
		return 400
	default:
		return http.StatusInternalServerError
	}
}

type Error struct {
	ClearResult            *ProfileClearResult `json:"clear_result,omitempty"`
	Reason                 CloseReason         `json:"reason,omitempty"`
	Retryable              *bool               `json:"retryable,omitempty"`
	Phase                  string              `json:"phase,omitempty"`
	EffectMayHaveCommitted *bool               `json:"effect_may_have_committed,omitempty"`
	Code                   ErrorCode           `json:"code"`
	Message                string              `json:"message"`
	PendingStages          []string            `json:"pending_stages,omitempty"`
	Err                    error               `json:"-"`
}

var _ error = (*Error)(nil)

func (e *Error) Error() string        { return string(e.Code) + ": " + e.Message }
func (e *Error) Unwrap() error        { return e.Err }
func (e *Error) Is(target error) bool { t, ok := target.(*Error); return ok && t.Code == e.Code }

func failure(code ErrorCode, message string) *Error { return &Error{Code: code, Message: message} }
