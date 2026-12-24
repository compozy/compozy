package browserdata

import "errors"

var (
	// ErrLoginRevisionConflict means that a lease does not hold the current revision of a login record.
	ErrLoginRevisionConflict = errors.New("browser login record changed")
	// ErrLoginImportConflict means that the import changed after the caller read it.
	ErrLoginImportConflict = errors.New("browser login import changed")
)

// LoginRuntime names one of the two cookie jars of a browser profile.
type LoginRuntime string

const (
	LoginRuntimeDesktop  LoginRuntime = "desktop"
	LoginRuntimeHeadless LoginRuntime = "headless"
)

// LoginSiteStatus says what a jar has for a site, and who wrote it.
type LoginSiteStatus string

const (
	LoginSiteWaiting  LoginSiteStatus = "waiting"
	LoginSiteApplying LoginSiteStatus = "applying"
	LoginSiteImported LoginSiteStatus = "imported"
	LoginSiteKept     LoginSiteStatus = "kept"
	LoginSiteExcluded LoginSiteStatus = "excluded"
	LoginSiteRemoving LoginSiteStatus = "removing"
)

// LoginImportState is the stored state. An import in progress lives only in memory.
type LoginImportState string

const (
	LoginImportNone     LoginImportState = "none"
	LoginImportImported LoginImportState = "imported"
	LoginImportActive   LoginImportState = "active"
	LoginImportPaused   LoginImportState = "paused"
)

// LoginPausedReason is a fixed code. It never contains a site or an account.
type LoginPausedReason string

const (
	LoginPausedKeyAccess         LoginPausedReason = "key_access"
	LoginPausedKeyLocked         LoginPausedReason = "key_locked"
	LoginPausedKeyLost           LoginPausedReason = "key_lost"
	LoginPausedProtectionMissing LoginPausedReason = "protection_missing"
	LoginPausedSourceMissing     LoginPausedReason = "source_missing"
	LoginPausedFormatUnknown     LoginPausedReason = "format_unknown"
	LoginPausedFileAccess        LoginPausedReason = "file_access"
)

// LoginImport is the import of one CompozyOS profile. Times are Unix milliseconds, and zero means never.
type LoginImport struct {
	ProfileID         string
	Source            string
	SourceProfile     string
	SourceProfileName string
	AllSites          bool
	// Sites is the choice of the operator. It is nil for an import of all sites.
	Sites         []string
	KeepInSync    bool
	State         LoginImportState
	PausedReason  LoginPausedReason
	LastErrorCode string
	// The store counts the kept sites. A write ignores this value.
	KeptCount        int64
	OfferDismissedAt int64
	LastSyncedAt     int64
	CreatedAt        int64
	// UpdatedAt grows with each change of the import, so it also identifies the version that a caller read.
	UpdatedAt int64
}

// LoginSite is the state of one site in one jar.
type LoginSite struct {
	BrowserProfile string
	Runtime        LoginRuntime
	Site           string
	Status         LoginSiteStatus
	// The operator named the site, so the import replaces the current login.
	Replace   bool
	UpdatedAt int64
}

// LoginRecord is the durable copy of the login of one site in one browser profile.
type LoginRecord struct {
	BrowserProfile string
	Site           string
	Sealed         []byte
	Revision       string
	Fingerprint    []byte
	// SourceProfile is the Chrome profile that gave the login.
	SourceProfile string
	Generation    int64
	UpdatedAt     int64
}

// LoginJar names one cookie jar of a CompozyOS profile.
type LoginJar struct {
	BrowserProfile string
	Runtime        LoginRuntime
}

// LoginCounts describes the imported logins of one CompozyOS profile without a site name.
type LoginCounts struct {
	// Sites counts the sites that at least one jar has or receives.
	Sites int64
	// Pending names the jars that receive a login before their next page load.
	Pending []LoginJar
	// Removing names the jars that still have a removed login. They lose it before their next page load.
	Removing []LoginJar
}

// LoginRows is the current state of the imported logins of one browser profile.
type LoginRows struct {
	// Generation is the current generation of the browser profile.
	Generation int64
	Sites      []LoginSite
	Records    []LoginRecord
}

// LoginWrites changes the rows that the same transaction read.
type LoginWrites struct {
	// Generation is the profile generation that the caller knows. The store rejects another one.
	Generation  int64
	PutSites    []LoginSite
	DropSites   []LoginSite
	PutRecords  []LoginRecordWrite
	DropRecords []string
}

// LoginRecordWrite replaces the record of one site.
type LoginRecordWrite struct {
	Site string
	// Expected is the revision that the writer holds. It is empty only for a site with no record.
	Expected string
	Revision string
	Sealed   []byte
	// A nil fingerprint keeps the stored one and its source profile. A new record needs a fingerprint.
	Fingerprint   []byte
	SourceProfile string
}
