package browser

import "context"

// Codes of the browser login import. _dx.md of the feature owns the conditions.
const (
	ErrorCodeLoginImportLocalOnly      ErrorCode = "browser_login_import_local_only"
	ErrorCodeLoginImportMissing        ErrorCode = "browser_login_import_missing"
	ErrorCodeLoginImportNeedsApp       ErrorCode = "browser_login_import_needs_app"
	ErrorCodeLoginImportBusy           ErrorCode = "browser_login_import_busy"
	ErrorCodeLoginImportUnsignedDaemon ErrorCode = "browser_login_import_unsigned_daemon"
	ErrorCodeLoginImportUnprotected    ErrorCode = "browser_login_import_unprotected"
	ErrorCodeLoginImportCustomBrowser  ErrorCode = "browser_login_import_custom_browser"
	ErrorCodeLoginImportPromptRequired ErrorCode = "browser_login_import_prompt_required"
	ErrorCodeLoginRemovalPending       ErrorCode = "browser_login_removal_pending"
	ErrorCodeImportFileAccess          ErrorCode = "browser_import_file_access"
	ErrorCodeImportFormatUnknown       ErrorCode = "browser_import_format_unknown"
	ErrorCodeImportEmpty               ErrorCode = "browser_import_empty"
)

// LoginImportAvailability says if an import can answer a sign-in request.
type LoginImportAvailability string

const (
	LoginImportAvailable   LoginImportAvailability = "available"
	LoginImportImported    LoginImportAvailability = "imported"
	LoginImportUnavailable LoginImportAvailability = "unavailable"
)

// LoginCompletedBy says who answered a completed sign-in request.
type LoginCompletedBy string

const (
	LoginCompletedByOperator LoginCompletedBy = "operator"
	LoginCompletedByImport   LoginCompletedBy = "import"
)

// LoginImportTarget is what an import can change for an open sign-in request.
type LoginImportTarget struct {
	BrowserProfile string
	// Site is the registrable domain of the page of the request.
	Site string
}

// LoginImportSummary is the coarse state that an agent can read. It names no site and no account.
type LoginImportSummary struct {
	Supported bool   `json:"supported"`
	State     string `json:"state"`
	// Enabled is browser.cookie_import_enabled. It only decides if a sign-in request offers an import.
	Enabled bool `json:"-"`
}

// LoginImportSummaryFunc returns nil if the caller must not learn the state.
type LoginImportSummaryFunc func(context.Context, Actor) (*LoginImportSummary, error)
