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
	LoginJar        = browserdata.LoginJar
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
	// SourceProfile is the Chrome profile of Set. Each record keeps it, so a sync never mixes two accounts.
	SourceProfile string
	// SignIn is the open sign-in request that this import answers. The request learns of the import at its commit,
	// so Done signing in never takes a login for a manual one while the import still runs.
	SignIn string
	// AddSites lets a sync add a site that no jar of the browser profile has seen. A sync never adds a site to a
	// named browser profile.
	AddSites bool
	// Remove lists sites. RemoveAll removes each imported site.
	Remove    []string
	RemoveAll bool
	// Outstanding finishes only the open removals of Targets. It changes no record and no import.
	Outstanding bool
	// Import gets the stored import inside the transaction and returns the new one. An error cancels the
	// whole change, so a caller checks here that the sync is still on. It must be pure, because a busy
	// database calls it again. A nil function and a nil result keep the import.
	Import func(LoginImport) (*LoginImport, error)
}

// LoginApplyResult reports a change that is already durable. For Outstanding, it reports only the removals.
type LoginApplyResult struct {
	// Sites counts the sites that changed in the record or in a jar.
	Sites int
	// Waiting jars finish the change before their next page load.
	Waiting []LoginJar
	// Failed jars were open and do not have the change yet. They try again, and finish before their next page
	// load. An open jar in none of the two lists has the change.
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
		change func(browserdata.LoginState) (browserdata.LoginUpdate, error),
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

const (
	loginNoRow = LoginSiteStatus("")
	// loginFromRecord is "waiting" if the login record has the site. If not, the row ends.
	loginFromRecord = LoginSiteStatus("from_record")
	// loginDetached is the end of the changes for an imported login. A desktop jar keeps it as "imported". A
	// headless jar cannot hold it without its record or its condition, so it becomes "removing".
	loginDetached = LoginSiteStatus("detached")
)

// loginMoves is the status table of the login import. A status that is not in the row of an event stays.
var loginMoves = map[loginEvent]map[LoginSiteStatus]LoginSiteStatus{
	loginSynced: {loginNoRow: browserdata.LoginSiteWaiting},
	loginImportedAll: {
		loginNoRow:                    browserdata.LoginSiteWaiting,
		browserdata.LoginSiteKept:     browserdata.LoginSiteWaiting,
		browserdata.LoginSiteExcluded: browserdata.LoginSiteWaiting,
	},
	loginImportedNamed: {
		loginNoRow:                    browserdata.LoginSiteWaiting,
		browserdata.LoginSiteKept:     browserdata.LoginSiteWaiting,
		browserdata.LoginSiteExcluded: browserdata.LoginSiteWaiting,
	},
	loginRemoved: {
		browserdata.LoginSiteWaiting:  loginNoRow,
		browserdata.LoginSiteApplying: browserdata.LoginSiteRemoving,
		browserdata.LoginSiteImported: browserdata.LoginSiteRemoving,
		browserdata.LoginSiteRemoving: browserdata.LoginSiteRemoving,
	},
	loginSignedIn: {
		loginNoRow:                    browserdata.LoginSiteExcluded,
		browserdata.LoginSiteWaiting:  browserdata.LoginSiteExcluded,
		browserdata.LoginSiteApplying: browserdata.LoginSiteExcluded,
		browserdata.LoginSiteImported: browserdata.LoginSiteExcluded,
		browserdata.LoginSiteKept:     browserdata.LoginSiteExcluded,
		browserdata.LoginSiteExcluded: browserdata.LoginSiteExcluded,
		browserdata.LoginSiteRemoving: browserdata.LoginSiteExcluded,
	},
	loginSignedInElsewhere: {
		browserdata.LoginSiteWaiting:  browserdata.LoginSiteExcluded,
		browserdata.LoginSiteApplying: loginDetached,
		browserdata.LoginSiteImported: loginDetached,
	},
	loginKept:     {browserdata.LoginSiteWaiting: browserdata.LoginSiteKept},
	loginAccepted: {browserdata.LoginSiteWaiting: browserdata.LoginSiteApplying},
	loginWritten:  {browserdata.LoginSiteApplying: browserdata.LoginSiteImported},
	loginDeleted:  {browserdata.LoginSiteRemoving: loginFromRecord},
	loginUnsupported: {
		browserdata.LoginSiteWaiting:  loginFromRecord,
		browserdata.LoginSiteApplying: loginDetached,
		browserdata.LoginSiteImported: loginDetached,
	},
}

// nextLoginSite moves one site of one jar. An empty status means that the jar has no row. hasRecord says if the
// login record has the site after the event.
func nextLoginSite(site browserdata.LoginSite, event loginEvent, hasRecord bool) browserdata.LoginSite {
	next, moved := loginMoves[event][site.Status]
	if !moved {
		next = site.Status
	}
	switch {
	case next == loginFromRecord && hasRecord:
		next = browserdata.LoginSiteWaiting
	case next == loginFromRecord:
		next = loginNoRow
	case next == loginDetached && site.Runtime == browserdata.LoginRuntimeHeadless:
		next = browserdata.LoginSiteRemoving
	case next == loginDetached:
		next = browserdata.LoginSiteImported
	}
	site.Status = next
	if moved && next != browserdata.LoginSiteWaiting && next != browserdata.LoginSiteApplying {
		site.Replace = false
	}
	// The jar still waits for its decision, so the name of the operator counts.
	if event == loginImportedNamed && (next == browserdata.LoginSiteWaiting || next == browserdata.LoginSiteRemoving) {
		site.Replace = true
	}
	return site
}
