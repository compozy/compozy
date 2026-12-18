package contract

import "github.com/compozy/compozy/internal/browser"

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
type BrowserLoginRequestRecord = browser.LoginRequestRecord
type BrowserJournalPage = browser.JournalPage
type BrowserJournalExport = browser.JournalExport
