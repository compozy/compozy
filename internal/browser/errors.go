package browser

import (
	"net/http"
	"slices"
)

type ErrorCode string

const (
	ErrorCodeTabNotReopenable           ErrorCode = "browser_tab_not_reopenable"
	ErrorCodeDisabled                   ErrorCode = "browser_disabled"
	ErrorCodeOperatorTyping             ErrorCode = "browser_operator_typing"
	ErrorCodeOperatorOnly               ErrorCode = "browser_operator_only"
	ErrorCodeTabNotFound                ErrorCode = "browser_tab_not_found"
	ErrorCodeTabShownElsewhere          ErrorCode = "browser_tab_shown_elsewhere"
	ErrorCodeTabLimitReached            ErrorCode = "browser_tab_limit_reached"
	ErrorCodeProcessLimitReached        ErrorCode = "browser_process_limit_reached"
	ErrorCodeEngineInstalling           ErrorCode = "browser_engine_installing"
	ErrorCodeHostSetupRequired          ErrorCode = "browser_host_setup_required"
	ErrorCodeUnsupportedPlatform        ErrorCode = "browser_unsupported_platform"
	ErrorCodeStaleRef                   ErrorCode = "browser_stale_ref"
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
	ErrorCodePageCrashed                ErrorCode = "browser_page_crashed"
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
		ErrorCodeLoginImportLocalOnly,
		ErrorCodeImportFileAccess,
		ErrorCodeCapabilityDenied:
		return 403
	case ErrorCodeTabNotFound:
		return 404
	case ErrorCodeTabNotReopenable, ErrorCodeTabLimitReached,
		ErrorCodeTabShownElsewhere,
		ErrorCodeProcessLimitReached,
		ErrorCodeStaleRef,
		ErrorCodeOperatorTyping,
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
		ErrorCodeLoginImportMissing,
		ErrorCodeLoginImportNeedsApp,
		ErrorCodeLoginImportBusy,
		ErrorCodeLoginImportPromptRequired,
		ErrorCodeLoginRemovalPending,
		ErrorCodePageCrashed,
		ErrorCodeDesktopUnavailable:
		return 409
	case ErrorCodeEngineInstalling:
		return 202
	case ErrorCodeHostSetupRequired, ErrorCodeImportUnavailable:
		return 503
	case ErrorCodeUnsupportedPlatform,
		ErrorCodeLoginImportUnsignedDaemon,
		ErrorCodeLoginImportUnprotected,
		ErrorCodeLoginImportCustomBrowser,
		ErrorCodeImportFormatUnknown,
		ErrorCodeImportEmpty:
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

type TargetCover struct {
	Ref  string `json:"ref,omitempty"`
	Role string `json:"role"`
	Name string `json:"name"`
}

type Error struct {
	Cover               *TargetCover `json:"cover,omitempty"`
	Limit               int          `json:"limit,omitempty"`
	Scope               string       `json:"scope,omitempty"`
	Awake               *int         `json:"awake,omitempty"`
	OwnTabIDs           []string     `json:"own_tab_ids,omitzero"`
	ReleaseAfterSeconds int          `json:"release_after_seconds,omitempty"`
	HeldBy              string       `json:"held_by,omitempty"`
	Cause               string       `json:"cause,omitempty"`

	ActiveRuntime          RuntimeKind         `json:"active_runtime,omitempty"`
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

const (
	loadConnectionRefused = "net::ERR_CONNECTION_REFUSED"
	loadBlocked           = "net::ERR_BLOCKED_BY_CLIENT"
	loadFailed            = "load_failed"
	loadAborted           = "net::ERR_ABORTED"
	loadCrashed           = "renderer_crashed"
)

// NavigationErrorCodes lists the only load failures that tab snapshots can expose.
func NavigationErrorCodes() []string {
	return []string{
		"net::ERR_NAME_NOT_RESOLVED", loadConnectionRefused, "net::ERR_CONNECTION_RESET",
		"net::ERR_INTERNET_DISCONNECTED", "net::ERR_TIMED_OUT", "net::ERR_CONNECTION_TIMED_OUT",
		"net::ERR_SSL_PROTOCOL_ERROR", "net::ERR_CERT_COMMON_NAME_INVALID", "net::ERR_CERT_DATE_INVALID",
		"net::ERR_CERT_AUTHORITY_INVALID", "net::ERR_TOO_MANY_REDIRECTS", loadBlocked, loadAborted, loadFailed,
		loadCrashed,
	}
}

func networkCode(code string) string {
	if slices.Contains(NavigationErrorCodes(), code) {
		return code
	}
	return loadFailed
}
