package contract

import (
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/importer"
)

type BrowserStatusResult = browser.StatusResult
type BrowserOpenRequest = browser.OpenRequest
type BrowserTabSnapshot = browser.TabSnapshot
type BrowserTabPage = browser.TabPage
type BrowserCloseResult = browser.CloseResult
type BrowserTrustCertificateRequest = browser.TrustCertificateRequest
type BrowserTrustedCertificate = browser.TrustedCertificate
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
type BrowserBulkCloseRequest = browser.BulkCloseRequest
type BrowserBulkCloseResult = browser.BulkCloseResult
type BrowserReopenRequest = browser.ReopenRequest
type BrowserUpdateRequest = browser.UpdateTabRequest
type BrowserLoginPage = browser.LoginPage

// BrowserCatalogPayload carries metadata only. A reveal has no cursor.
type BrowserCatalogPayload struct {
	Catalog               *browser.CatalogCursor `json:"catalog,omitempty"`
	Kind                  string                 `json:"kind,omitempty"`
	WorkspaceID           string                 `json:"workspace_id,omitempty"`
	ProfileID             string                 `json:"profile_id,omitempty"`
	TabID                 string                 `json:"tab_id,omitempty"`
	HomeSessionID         *string                `json:"home_session_id,omitempty"`
	PreviousHomeSessionID *string                `json:"previous_home_session_id,omitempty"`
	Reason                browser.CloseReason    `json:"reason,omitempty"`
	TurnAgeMS             *int64                 `json:"turn_age_ms,omitempty"`
	ExpiresInMS           int64                  `json:"expires_in_ms,omitempty"`
}
type BrowserError struct {
	Cover               *browser.TargetCover `json:"cover,omitempty"`
	Limit               int                  `json:"limit,omitempty"`
	Scope               string               `json:"scope,omitempty"`
	Awake               *int                 `json:"awake,omitempty"`
	OwnTabIDs           []string             `json:"own_tab_ids,omitempty"`
	ReleaseAfterSeconds int                  `json:"release_after_seconds,omitempty"`
	HeldBy              string               `json:"held_by,omitempty"`
	Cause               string               `json:"cause,omitempty"`

	ActiveRuntime          browser.RuntimeKind    `json:"active_runtime,omitempty"`
	ClearResult            *BrowserClearedProfile `json:"clear_result,omitempty"`
	Reason                 browser.CloseReason    `json:"reason,omitempty"`
	Retryable              *bool                  `json:"retryable,omitempty"`
	Phase                  string                 `json:"phase,omitempty"`
	EffectMayHaveCommitted *bool                  `json:"effect_may_have_committed,omitempty"`
	Code                   browser.ErrorCode      `json:"code"`
	Message                string                 `json:"message"`
	RemediationCommand     string                 `json:"remediation_command,omitempty"`
}
type BrowserInstallingResponse struct {
	Code   browser.ErrorCode   `json:"code"`
	Status BrowserStatusResult `json:"status"`
}
type BrowserProfilesResult struct {
	Profiles []BrowserProfileSummary `json:"profiles"`
}
type BrowserLoginRequestRecord = browser.LoginResult
type BrowserVaultDeleted struct {
	Ref     string `json:"ref"`
	Deleted bool   `json:"deleted"`
}
type BrowserJournalFacets = browser.JournalFacets
type BrowserRecentVisits = browser.RecentVisits
type BrowserDownloadList = browser.DownloadList
type BrowserJournalPage = browser.JournalPage
type BrowserJournalExport = browser.JournalExport
type BrowserSwitchRuntimeRequest = browser.SwitchRuntimeRequest
type BrowserSwitchRuntimeResult struct {
	TabID   string               `json:"tab_id"`
	Control browser.ControlState `json:"control"`
	browser.SwitchRuntimeResult
}
type BrowserProfileClearPreview = browser.ProfileClearResult
type BrowserClearedProfile struct {
	ID           string   `json:"id"`
	Deleted      bool     `json:"deleted"`
	Cleared      bool     `json:"cleared"`
	AffectedTabs *int     `json:"affected_tabs,omitempty"`
	ClosedTabs   *int     `json:"closed_tabs,omitempty"`
	Blockers     []string `json:"blockers,omitempty"`
	Partial      *bool    `json:"partial,omitempty"`
}
type BrowserFindRequest = browser.FindRequest
type BrowserFindResult = browser.FindResult
type BrowserCreateProfileRequest = browser.CreateProfileRequest

// BrowserProfileSummary keeps the public schema name when generators inspect the Go type.
type BrowserProfileSummary browser.ProfileSummary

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
type BrowserRelayTicketRequest = browser.RelayTicketRequest
type BrowserRelayTicket = browser.RelayTicketResult
type BrowserServersResult struct {
	NextCursor string                  `json:"next_cursor,omitempty"`
	Total      int                     `json:"total,omitempty"`
	Servers    []browser.DevServerInfo `json:"servers"`
}
type BrowserVaultPolicies struct {
	Policies []browser.VaultBrowserPolicy `json:"policies"`
}
type BrowserImportSources struct {
	Sources []importer.Source `json:"sources"`
}
type BrowserImportRequest = browser.RuntimeImportRequest
type BrowserImportResult struct {
	ImportConsentID string     `json:"import_consent_id,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	ImportedCount   *int       `json:"imported_count,omitempty"`
	SkippedCount    *int       `json:"skipped_count,omitempty"`
	SkippedHosts    []string   `json:"skipped_hosts,omitempty"`
}
