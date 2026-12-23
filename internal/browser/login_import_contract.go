package browser

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/browser/browserdata"
)

type (
	LoginRuntime    = browserdata.LoginRuntime
	LoginSiteStatus = browserdata.LoginSiteStatus
	LoginImport     = browserdata.LoginImport
)

// LoginSiteCookies is the login of one site in the source browser.
type LoginSiteCookies struct {
	Site string
	// Cookies keep their real expiry.
	Cookies []Cookie
	// Fingerprint is the state of the site in the source. It is stored with the record.
	Fingerprint []byte
}

// LoginChangeKind says who asked for the change. It selects the row of the status table.
type LoginChangeKind int

const (
	// LoginChangeSync adds and replaces cookies of the sites that the sync covers. It deletes no cookie.
	LoginChangeSync LoginChangeKind = iota
	// LoginChangeImportAll keeps a site that already has a login of the operator.
	LoginChangeImportAll
	// LoginChangeImportNamed replaces the login of the sites that the operator named.
	LoginChangeImportNamed
)

// LoginChange is one import, one sync step or one removal.
type LoginChange struct {
	// Targets are browser profile IDs. A removal with no target covers each browser profile.
	Targets []string
	Kind    LoginChangeKind
	Set     []LoginSiteCookies
	// AddSites lets a sync add a site that no jar of the browser profile has seen.
	AddSites bool
	// Remove lists sites. RemoveAll removes each imported site.
	Remove    []string
	RemoveAll bool
	// Import gets the stored import inside the transaction and returns the new one. An error cancels the
	// whole change, so a caller checks here that the sync is still on. It must be pure, because a busy
	// database calls it again. Nil keeps the import.
	Import func(LoginImport) (LoginImport, error)
}

// LoginJar is one cookie store of a browser profile.
type LoginJar struct {
	BrowserProfile string
	Runtime        LoginRuntime
}

// LoginApplyResult reports a change that is already durable.
type LoginApplyResult struct {
	// Sites counts the sites that changed in the record or in a jar.
	Sites int
	// Waiting jars finish the change before their next page load.
	Waiting []LoginJar
	// Failed jars were open and rejected the change. They try again, and finish before their next page load.
	Failed []LoginJar
}

var (
	// ErrLoginKeyLocked means that macOS does not give the record key now.
	ErrLoginKeyLocked = errors.New("the key of the imported logins is locked")
	// ErrLoginKeyLost means that the record key is missing or invalid.
	ErrLoginKeyLost = errors.New("the key of the imported logins is lost")
)

type LoginKeyState string

const (
	LoginKeyReady  LoginKeyState = "ready"
	LoginKeyLocked LoginKeyState = "locked"
	LoginKeyLost   LoginKeyState = "lost"
)

// LoginRecordCipher seals login records with the record key of ADR-005.
type LoginRecordCipher interface {
	// State answers from memory, or makes one silent read. It never opens a prompt and never waits for a
	// person. With a locked key it reads again at most every 30 seconds, so the browser can ask often.
	// The implementation deletes the records before it answers LoginKeyLost.
	State(ctx context.Context) LoginKeyState
	// Seal and Open use the key in memory. They return ErrLoginKeyLocked or ErrLoginKeyLost without it.
	Seal(plaintext, aad []byte) ([]byte, error)
	Open(ciphertext, aad []byte) ([]byte, error)
}

// LoginRecordStore owns the durable logins. The rules live in this package, and the SQL in the store.
//
// The catalog keeps the rows and the browser profile together: SaveBrowserCheckpoint moves the
// generation of the records in its transaction, and ClearBrowserProfile drops the records and the site
// rows of the browser profile and turns the sync off in its transaction.
type LoginRecordStore interface {
	// Logins reads the rows of one browser profile. The records include the sealed value.
	Logins(ctx context.Context, profileID, browserProfile string) (browserdata.LoginRows, error)
	// UpdateLogins runs one write transaction. A nil list selects each browser profile that has a site row
	// or a record. The records in the rows have no sealed value. change must be pure.
	// The store returns ErrLoginRevisionConflict if a write does not name the current revision.
	UpdateLogins(
		ctx context.Context,
		profileID string,
		browserProfiles []string,
		change func(map[string]browserdata.LoginRows) (browserdata.LoginUpdate, error),
	) error
}

// LoginImportConfig connects the imported logins. A nil store turns the feature off.
type LoginImportConfig struct {
	Store  LoginRecordStore
	Cipher LoginRecordCipher
	// Protected is the condition of one jar in ADR-005 (2): the last desktop app encrypts its cookies, or
	// headless uses the managed Chromium. Nil means that no jar is protected.
	Protected func(ctx context.Context, runtime LoginRuntime) bool
}

func (c *LoginImportConfig) enabled() bool { return c.Store != nil && c.Cipher != nil }

func (c *LoginImportConfig) protected(ctx context.Context, runtime LoginRuntime) bool {
	return c.Protected != nil && c.Protected(ctx, runtime)
}

// loginEvent is something that happens to one site of one jar.
type loginEvent int

const (
	loginSynced loginEvent = iota
	loginImportedAll
	loginImportedNamed
	loginRemoved
	// loginSignedIn follows Done signing in, in the jar of the sign-in and in the other jar.
	loginSignedIn
	loginSignedInElsewhere
	// loginKept and loginAccepted are the two answers of the decision for a waiting site.
	loginKept
	loginAccepted
	// loginWritten follows the write from the record. loginDeleted follows the deletion from the jar.
	loginWritten
	loginDeleted
	// loginUnsupported means that the jar lost its condition or its record.
	loginUnsupported
)

// loginImported says if CompozyOS wrote the login in the jar. Such a cookie never enters a checkpoint.
func loginImported(status LoginSiteStatus) bool {
	switch status {
	case browserdata.LoginSiteApplying, browserdata.LoginSiteImported, browserdata.LoginSiteRemoving:
		return true
	}
	return false
}

// nextLoginSite is the status table of the login import. An empty status means that the jar has no row.
// hasRecord says if the login record has the site after the event.
func nextLoginSite(site browserdata.LoginSite, event loginEvent, hasRecord bool) browserdata.LoginSite {
	const (
		none     = LoginSiteStatus("")
		waiting  = browserdata.LoginSiteWaiting
		applying = browserdata.LoginSiteApplying
		imported = browserdata.LoginSiteImported
		kept     = browserdata.LoginSiteKept
		excluded = browserdata.LoginSiteExcluded
		removing = browserdata.LoginSiteRemoving
	)
	from := site.Status
	switch event {
	case loginSynced:
		if from == none {
			site.Status, site.Replace = waiting, false
		}
	case loginImportedAll, loginImportedNamed:
		if from == none || from == kept || from == excluded {
			site.Status, site.Replace = waiting, false
		}
		// The jar still waits for its decision, so the name of the operator counts.
		if event == loginImportedNamed && (site.Status == waiting || site.Status == removing) {
			site.Replace = true
		}
	case loginRemoved:
		switch from {
		case waiting:
			site.Status = none
		case applying, imported, removing:
			site.Status, site.Replace = removing, false
		}
	case loginSignedIn:
		site.Status, site.Replace = excluded, false
	case loginSignedInElsewhere:
		switch from {
		case waiting:
			site.Status, site.Replace = excluded, false
		case applying, imported:
			// A desktop jar keeps the login with no more changes. A headless jar cannot hold it without a record.
			site.Status, site.Replace = imported, false
			if site.Runtime == browserdata.LoginRuntimeHeadless {
				site.Status = removing
			}
		}
	case loginKept:
		if from == waiting {
			site.Status, site.Replace = kept, false
		}
	case loginAccepted:
		if from == waiting {
			site.Status = applying
		}
	case loginWritten:
		if from == applying {
			site.Status, site.Replace = imported, false
		}
	case loginDeleted:
		if from == removing {
			site.Status = none
			if hasRecord {
				site.Status = waiting
			}
		}
	case loginUnsupported:
		switch {
		case from == waiting && !hasRecord:
			site.Status = none
		case from == applying || from == imported:
			site.Status, site.Replace = imported, false
			if site.Runtime == browserdata.LoginRuntimeHeadless {
				site.Status = removing
			}
		}
	}
	return site
}
