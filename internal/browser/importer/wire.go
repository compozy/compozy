// Package importer copies the logins of an installed browser into the browser profiles of CompozyOS.
// It owns authority, selection, one import at a time and the prompt rule. It never sees a driver.
package importer

import (
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
)

// State is the public state of a login import. Importing exists only in memory.
type State string

const (
	StateNone      = State(browserdata.LoginImportNone)
	StateImporting = State("importing")
	StateImported  = State(browserdata.LoginImportImported)
	StateActive    = State(browserdata.LoginImportActive)
	StatePaused    = State(browserdata.LoginImportPaused)
)

// OperationResult is the end of one import. An unknown ID belongs to an earlier daemon process.
type OperationResult string

const (
	OperationRunning OperationResult = "running"
	OperationDone    OperationResult = "done"
	OperationFailed  OperationResult = "failed"
	OperationUnknown OperationResult = "unknown"
)

func StateValues() []string {
	return []string{
		string(StateNone), string(StateImporting), string(StateImported), string(StateActive), string(StatePaused),
	}
}

func OperationResultValues() []string {
	return []string{
		string(OperationRunning), string(OperationDone), string(OperationFailed), string(OperationUnknown),
	}
}

func PausedReasonValues() []string {
	return []string{
		"", string(browserdata.LoginPausedKeyAccess), string(browserdata.LoginPausedKeyLocked),
		string(browserdata.LoginPausedKeyLost), string(browserdata.LoginPausedProtectionMissing),
		string(browserdata.LoginPausedSourceMissing), string(browserdata.LoginPausedFormatUnknown),
		string(browserdata.LoginPausedFileAccess),
	}
}

// LoginImportStatus has only the coarse state for an agent. The operator also gets the details.
type LoginImportStatus struct {
	Supported bool  `json:"supported"`
	Enabled   bool  `json:"enabled"`
	State     State `json:"state"`
	*LoginImportDetails
}

type LoginImportDetails struct {
	Source string `json:"source"`
	// Sources lists the installed browsers that can be the source of an import.
	Sources       []LoginImportSource           `json:"sources"`
	SourceProfile *LoginImportSourceProfile     `json:"source_profile,omitempty"`
	KeepInSync    bool                          `json:"keep_in_sync"`
	SiteCount     int                           `json:"site_count"`
	KeptCount     int                           `json:"kept_count"`
	LastSyncedAt  *time.Time                    `json:"last_synced_at,omitempty"`
	PausedReason  browserdata.LoginPausedReason `json:"paused_reason"`
	// AllSites is false if the operator limited the last import. It is absent without an import.
	AllSites *bool `json:"all_sites,omitempty"`
	// Offer says if the Browser start view shows the import card.
	Offer            bool `json:"offer"`
	NeedsMacOSPrompt bool `json:"needs_macos_prompt"`
	// UnsupportedReason has a code only if Supported is false.
	UnsupportedReason browser.ErrorCode `json:"unsupported_reason,omitempty"`
	// WaitingDestinations receive logins before their next page. A jar can wait until its next use.
	WaitingDestinations []LoginImportDestination `json:"waiting_destinations"`
	// RemovingDestinations still have a removed login. They lose it before their next page.
	RemovingDestinations []LoginImportDestination `json:"removing_destinations"`
	// FailedDestinations is the part of RemovingDestinations whose last try failed. It lives in memory.
	FailedDestinations []LoginImportDestination `json:"failed_destinations"`
	// OperationID is present in the answer to a request that started an import.
	OperationID string `json:"operation_id,omitempty"`
}

type LoginImportSource struct {
	ID               string `json:"id"`
	NeedsMacOSPrompt bool   `json:"needs_macos_prompt"`
}

type LoginImportSourceProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LoginImportDestination struct {
	BrowserProfile string                   `json:"browser_profile"`
	Runtime        browserdata.LoginRuntime `json:"runtime"`
}

type LoginImportProfile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	LastUsed bool   `json:"last_used"`
}

type LoginImportProfiles struct {
	SourceProfiles []LoginImportProfile `json:"source_profiles"`
}

type LoginImportSite struct {
	Site        string `json:"site"`
	CookieCount int    `json:"cookie_count"`
	Selected    bool   `json:"selected"`
}

type LoginImportSites struct {
	Sites []LoginImportSite `json:"sites"`
}

// LoginImportRequest starts an import. Nil sites means every site of the source profile. An empty list is invalid,
// so omitzero keeps it on the wire.
type LoginImportRequest struct {
	// Source is the browser. An empty value means Chrome.
	Source        string   `json:"source,omitempty"`
	SourceProfile string   `json:"source_profile"`
	Sites         []string `json:"sites,omitzero"`
	// KeepInSync is null to keep the current choice.
	KeepInSync *bool `json:"keep_in_sync,omitempty"`
	// PromptAnnounced says that the app showed the macOS notice before the click.
	PromptAnnounced bool                    `json:"prompt_announced,omitempty"`
	LoginRequest    *LoginImportRequestLink `json:"login_request,omitempty"`
}

// LoginImportRequestLink names the sign-in request that the import answers.
type LoginImportRequestLink struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
	RequestID   string `json:"request_id"`
}

type LoginImportFailure struct {
	Code    browser.ErrorCode `json:"code"`
	Message string            `json:"message"`
}

type LoginImportOperation struct {
	OperationID string              `json:"operation_id"`
	Result      OperationResult     `json:"result"`
	Error       *LoginImportFailure `json:"error,omitempty"`
}

// LoginImportUpdate changes only the fields that are present.
type LoginImportUpdate struct {
	// Source is the browser that the macOS notice named. If the import now has another one, no prompt opens.
	Source          string `json:"source,omitempty"`
	KeepInSync      *bool  `json:"keep_in_sync,omitempty"`
	OfferDismissed  *bool  `json:"offer_dismissed,omitempty"`
	PromptAnnounced bool   `json:"prompt_announced,omitempty"`
}

type LoginImportRemoval struct {
	RemovedSites        int                      `json:"removed_sites"`
	WaitingDestinations []LoginImportDestination `json:"waiting_destinations"`
	FailedDestinations  []LoginImportDestination `json:"failed_destinations"`
}
