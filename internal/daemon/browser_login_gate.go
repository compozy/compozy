package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Facts of the browser login import that belong to the CompozyOS home, not to a profile.
const (
	// metadataBrowserLoginApp is the answer of the desktop app that connected last.
	metadataBrowserLoginApp = "browser.login.app_cookie_encryption"
	// metadataBrowserLoginChromeKey is the last known answer to a silent read of the Chrome key.
	metadataBrowserLoginChromeKey = "browser.login.chrome_key_granted"
	metadataBrowserLoginDiaKey    = "browser.login.dia_key_granted"
	metadataBrowserLoginKeyID     = "browser.login.record_key_id"
)

// browserLoginKeyFact names the stored answer for the key of one source.
func browserLoginKeyFact(source string) string {
	if source == importer.SourceDia {
		return metadataBrowserLoginDiaKey
	}
	return metadataBrowserLoginChromeKey
}

type browserLoginMetadata interface {
	GetAppMetadata(ctx context.Context, key string) (string, bool, error)
	SetAppMetadata(ctx context.Context, key string, value string) error
}

// readBrowserLoginFact returns known = false for a fact that nobody stored.
func readBrowserLoginFact(
	ctx context.Context,
	metadata browserLoginMetadata,
	key string,
) (value, known bool, err error) {
	text, known, err := metadata.GetAppMetadata(ctx, key)
	if err != nil || !known {
		return false, false, err
	}
	value, err = strconv.ParseBool(text)
	if err != nil {
		return false, false, fmt.Errorf("read %s: %w", key, err)
	}
	return value, true, nil
}

func writeBrowserLoginFact(ctx context.Context, metadata browserLoginMetadata, key string, value bool) error {
	return metadata.SetAppMetadata(ctx, key, strconv.FormatBool(value))
}

// browserLoginApp knows if the desktop app that connected last encrypts its cookies.
type browserLoginApp interface {
	RestoreApp(encrypted bool)
	CookieEncryption() (encrypted, known bool)
}

// browserLoginGate decides if imported logins can enter CompozyOS, and if one jar can hold them.
// It reads only facts in memory, so a status can ask it often.
type browserLoginGate struct {
	self macsec.SelfVerifier
	app  browserLoginApp
	// executable returns the current browser.executable_path.
	executable func() string
	metadata   browserLoginMetadata
	logger     *slog.Logger

	mu     sync.Mutex
	stored *bool // The answer in the database. Nil means that it has none.
}

// newBrowserLoginGate gives the app the answer of an earlier daemon run. Without that answer the app stays
// unknown, and an unknown app gets no import.
func newBrowserLoginGate(
	ctx context.Context,
	self macsec.SelfVerifier,
	app browserLoginApp,
	executable func() string,
	metadata browserLoginMetadata,
	logger *slog.Logger,
) *browserLoginGate {
	g := &browserLoginGate{self: self, app: app, executable: executable, metadata: metadata, logger: logger}
	encrypted, known, err := readBrowserLoginFact(ctx, metadata, metadataBrowserLoginApp)
	if err != nil {
		logger.WarnContext(
			ctx,
			"Cannot read the cookie protection of the desktop app. The next app connection sets it.",
			"error",
			err,
		)
		return g
	}
	if known {
		g.stored = &encrypted
		app.RestoreApp(encrypted)
	}
	return g
}

// Check returns the reason that stops an import, or an empty code. Only the signed daemon with a protected
// desktop app and the managed Chromium can import.
func (g *browserLoginGate) Check(ctx context.Context) browser.ErrorCode {
	if err := g.self.VerifySelf(ctx); err != nil {
		if errors.Is(err, macsec.ErrUntrusted) {
			return browser.ErrorCodeLoginImportUnsignedDaemon
		}
		if !errors.Is(err, macsec.ErrUnsupported) && ctx.Err() == nil {
			g.logger.WarnContext(ctx, "Cannot check the signature of the daemon.", "error", err)
		}
		return browser.ErrorCodeLoginImportUnprotected
	}
	if !g.Protected(ctx, browserdata.LoginRuntimeDesktop) {
		return browser.ErrorCodeLoginImportUnprotected
	}
	if !g.Protected(ctx, browserdata.LoginRuntimeHeadless) {
		return browser.ErrorCodeLoginImportCustomBrowser
	}
	return ""
}

// Protected says if a jar can receive an imported login. The app does not have to stay open.
func (g *browserLoginGate) Protected(_ context.Context, runtime browser.LoginRuntime) bool {
	switch runtime {
	case browserdata.LoginRuntimeDesktop:
		encrypted, known := g.app.CookieEncryption()
		return known && encrypted
	case browserdata.LoginRuntimeHeadless:
		return g.executable() == ""
	default:
		return false
	}
}

// ProtectionMissing says if a jar lost its condition, which pauses the sync. An unknown app is no answer, so
// it pauses nothing. A closed app keeps its last answer.
func (g *browserLoginGate) ProtectionMissing() bool {
	encrypted, known := g.app.CookieEncryption()
	return (known && !encrypted) || g.executable() != ""
}

// AppConnected stores the answer of a new connection, so it is the same after a restart. A failed write is
// tried again at the next connection. A desktop jar gets no cookie before its app connects and answers.
func (g *browserLoginGate) AppConnected(ctx context.Context, encrypted bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stored != nil && *g.stored == encrypted {
		return
	}
	if err := writeBrowserLoginFact(ctx, g.metadata, metadataBrowserLoginApp, encrypted); err != nil {
		g.logger.WarnContext(ctx, "Cannot store the cookie protection of the desktop app.", "error", err)
		return
	}
	g.stored = &encrypted
}

// browserLogins has the parts of the login import that the daemon owns: the rows, the key and the gate.
type browserLogins struct {
	store *globaldb.BrowserLogins
	key   *browserLoginRecordKey
	gate  *browserLoginGate
	// app reads the folder of a browser if macOS denies it to the daemon.
	app *desktoprelay.Hub
}

func newBrowserLogins(
	ctx context.Context,
	db *globaldb.GlobalDB,
	system *macsec.System,
	app browserLoginApp,
	executable func() string,
	logger *slog.Logger,
) *browserLogins {
	store := &globaldb.BrowserLogins{DB: db.DB(), ReadDB: db.ReadDB()}
	return &browserLogins{
		store: store,
		key:   newBrowserLoginRecordKey(system, db, store, logger),
		gate:  newBrowserLoginGate(ctx, system, app, executable, db, logger),
	}
}

// appHub returns nil if the daemon has no database for the logins.
func (l *browserLogins) appHub() *desktoprelay.Hub {
	if l == nil {
		return nil
	}
	return l.app
}

// config connects the browser to the rows, the key and the condition of each jar.
func (l *browserLogins) config() browser.LoginImportConfig {
	return browser.LoginImportConfig{Store: l.store, Cipher: l.key, Protected: l.gate.Protected}
}
