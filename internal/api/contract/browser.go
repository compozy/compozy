package contract

import (
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
)

type BrowserStatusResult = browser.StatusResult
type BrowserOpenRequest = browser.OpenRequest
type BrowserTabSnapshot = browser.TabSnapshot
type BrowserTabPage = browser.TabPage
type BrowserCloseResult = browser.CloseResult
type BrowserNavigateRequest = browser.NavigateRequest
type BrowserNavigateResult = browser.NavigateResult
type BrowserControlRequest = browser.ControlRequest
type BrowserControlResult = browser.ControlResult
type BrowserTicketRequest = browser.TicketRequest
type BrowserTicketResult = browser.TicketResult
type BrowserSnapshotRequest = browser.SnapshotRequest
type BrowserSnapshotResult = browser.SnapshotResult
type BrowserSaveScreenshotResult = browser.SaveScreenshotResult
type BrowserActRequest = browser.ActRequest
type BrowserActResult = browser.ActResult
type BrowserWaitRequest = browser.WaitRequest
type BrowserWaitResult = browser.WaitResult
type BrowserLogsResult = browser.LogsResult
type BrowserEvaluateRequest = browser.EvaluateRequest
type BrowserEvaluateResult = browser.EvaluateResult
type BrowserError struct {
	Code               browser.ErrorCode `json:"code"`
	Message            string            `json:"message"`
	RemediationCommand string            `json:"remediation_command,omitempty"`
}
type BrowserInstallingResponse struct {
	Code   browser.ErrorCode   `json:"code"`
	Status BrowserStatusResult `json:"status"`
}
type BrowserProfilesResult struct {
	Profiles []browser.BrowserProfileSummary `json:"profiles"`
}
type BrowserLoginRequestRecord = browser.LoginResult
type BrowserVaultDeleted struct {
	Ref     string `json:"ref"`
	Deleted bool   `json:"deleted"`
}
type BrowserJournalPage = browser.JournalPage
type BrowserJournalExport = browser.JournalExport
type BrowserSwitchRuntimeRequest = browser.SwitchRuntimeRequest
type BrowserSwitchRuntimeResult struct {
	TabID   string               `json:"tab_id"`
	Control browser.ControlState `json:"control"`
	browser.SwitchRuntimeResult
}
type BrowserClearedProfile struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	Cleared bool   `json:"cleared"`
}
type BrowserCreateProfileRequest = browser.CreateProfileRequest
type BrowserProfileSummary = browser.BrowserProfileSummary
type BrowserCookieImportReport = browser.CookieImportReport
type BrowserAnnotationSession = browser.AnnotationSession
type BrowserPickRequest = browser.MediaPick
type BrowserPickedTarget = browser.MediaSelection
type BrowserStylePreviewRequest = browser.MediaPreview
type BrowserCommitAnnotationRequest = browser.MediaCommit
type BrowserAnnotationRecord = browser.MediaRecord
type BrowserLoginRequest = browser.LoginRequest
type BrowserLoginResolution = browser.LoginResolution
type BrowserSetVaultPolicyRequest = browser.SetVaultPolicyRequest
type BrowserVaultPolicy = browser.VaultBrowserPolicy
type BrowserOK struct {
	OK bool `json:"ok"`
}
type BrowserRelayTicketRequest struct {
	DesktopClientID string `json:"desktop_client_id"`
	ProductWCID     int64  `json:"product_wc_id"`
}
type BrowserRelayTicket struct {
	Ticket           string   `json:"ticket"`
	ProtectedOrigins []string `json:"protected_origins"`
}
type BrowserServersResult struct {
	Servers []browser.DevServerInfo `json:"servers"`
}
type BrowserVaultPolicies struct {
	Policies []browser.VaultBrowserPolicy `json:"policies"`
}
type BrowserImportSources struct {
	Sources []importer.Source `json:"sources"`
}
type BrowserImportRequest struct {
	Source          string `json:"source"`
	SourceProfile   string `json:"source_profile"`
	HostFilter      string `json:"host_filter,omitempty"`
	Confirm         bool   `json:"confirm"`
	ImportConsentID string `json:"import_consent_id,omitempty"`
}
type BrowserImportResult struct {
	browser.CookieImportReport
	ImportConsentID string `json:"import_consent_id,omitempty"`
}
