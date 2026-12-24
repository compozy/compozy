// Package main is the CompozyOS CLI with a synthetic macOS Keychain. Only the web E2E lane builds it. It never
// uses the Keychain of this computer, and its daemon reads only a synthetic Chrome folder in the test home.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/browser/importer/chrome/chrometest"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	seedCommand     = "seed-chrome"
	homeEnv         = "COMPOZY_HOME"
	chromeFolderEnv = "COMPOZY_BROWSER_CHROME_USER_DATA_DIR"
	// denyNextFile is a file in the test home. The next macOS prompt answers Deny and deletes it.
	denyNextFile = "deny-next-keychain-prompt"
	// desktopAnswer is the stored answer of a desktop app that encrypts its cookies.
	desktopAnswer = "browser.login.app_cookie_encryption"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	exitCode := run(ctx, os.Args[1:])
	stop()
	cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := acp.ShutdownAdapterInstallations(cleanup); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	cancel()
	os.Exit(exitCode)
}

func run(ctx context.Context, args []string) int {
	// This replacement comes first, so no command can reach the real Keychain. Only the daemon is trusted.
	keychain := macsectest.New()
	keychain.SetTrust(macsec.ErrUntrusted)
	system := macsec.New(keychain)
	macsec.Default = func() *macsec.System { return system }

	if len(args) > 0 && args[0] == seedCommand {
		return report(seedChrome(ctx, args[1:]))
	}
	if len(args) > 1 && args[0] == "daemon" && args[1] == "start" {
		if err := prepareDaemon(ctx, keychain); err != nil {
			return report(err)
		}
	}
	return cli.ExecuteContext(ctx, args, os.Stdout, os.Stderr)
}

// report returns the exit code of a fixture step.
func report(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, err)
	return 1
}

// seedChrome writes a new Chrome folder. An existing folder is an error, so it cannot change a real one.
func seedChrome(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: %s <new folder> <JSON list of cookies>", seedCommand)
	}
	var cookies []chrometest.Cookie
	if err := json.Unmarshal([]byte(args[1]), &cookies); err != nil {
		return fmt.Errorf("decode the synthetic cookies: %w", err)
	}
	// #nosec G703 -- the test selects this new folder in its own temporary home.
	if err := os.Mkdir(args[0], 0o700); err != nil {
		return fmt.Errorf("create the synthetic Chrome folder: %w", err)
	}
	return chrometest.Folder(args[0]).Seed(ctx, cookies...)
}

// prepareDaemon stops without the settings of the test, because the daemon must not look for the real Chrome.
func prepareDaemon(ctx context.Context, keychain *macsectest.Backend) (err error) {
	home, folder := os.Getenv(homeEnv), os.Getenv(chromeFolderEnv)
	if home == "" || folder == "" {
		return fmt.Errorf("the login import daemon needs %s and %s", homeEnv, chromeFolderEnv)
	}
	if inside, err := filepath.Rel(home, folder); err != nil || inside == "." || !filepath.IsLocal(inside) {
		return fmt.Errorf("%s must be a folder in %s", chromeFolderEnv, homeEnv)
	}
	// #nosec G703 -- the test selects this folder, and the check above keeps it in the test home.
	if _, err := os.Stat(folder); err != nil {
		return fmt.Errorf("find the synthetic Chrome folder: %w", err)
	}

	keychain.AddForeign(chrometest.Item, []byte(chrometest.Phrase))
	denyNext := filepath.Join(home, denyNextFile)
	keychain.SetAnswer(func(macsec.Item) macsectest.Answer {
		// #nosec G703 -- denyNext is a fixed file name in the home that the test selects.
		if os.Remove(denyNext) == nil {
			return macsectest.Deny
		}
		return macsectest.AlwaysAllow
	})
	keychain.SetTrust(nil)

	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		return err
	}
	database, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile)
	if err != nil {
		return fmt.Errorf("open the database of the test home: %w", err)
	}
	defer func() { err = errors.Join(err, database.Close(ctx)) }()
	return database.SetAppMetadata(ctx, desktopAnswer, "true")
}
