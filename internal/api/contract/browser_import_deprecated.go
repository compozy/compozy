package contract

import (
	"time"

	"github.com/compozy/compozy/internal/browser"
)

// The cookie import contract is deprecated. The minor release after the browser login import deletes this file.

// BrowserImportRequest is deprecated. Use BrowserLoginImportRequest.
type BrowserImportRequest struct {
	Source          string `json:"source"`
	SourceProfile   string `json:"source_profile"`
	HostFilter      string `json:"host_filter,omitempty"`
	Confirm         bool   `json:"confirm,omitempty"`
	ImportConsentID string `json:"import_consent_id,omitempty"`
}

// BrowserImportSources is deprecated. Use BrowserLoginImportProfiles.
type BrowserImportSources struct {
	Sources []BrowserImportSource `json:"sources"`
}

type BrowserImportSource struct {
	ID       string                       `json:"id"`
	Name     string                       `json:"name"`
	Status   string                       `json:"status"`
	Profiles []BrowserImportSourceProfile `json:"profiles"`
}

type BrowserImportSourceProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CookieCount int    `json:"cookie_count"`
}

// BrowserImportResult is deprecated. Use BrowserLoginImportOperation.
type BrowserImportResult struct {
	ImportConsentID string     `json:"import_consent_id,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	ImportedCount   *int       `json:"imported_count,omitempty"`
	SkippedCount    *int       `json:"skipped_count,omitempty"`
	SkippedHosts    []string   `json:"skipped_hosts,omitempty"`
}

// BrowserCookieImportReport is deprecated. Use BrowserLoginImportOperation.
type BrowserCookieImportReport = browser.CookieImportReport
