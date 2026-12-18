package daemon

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/vault"
)

type browserCookieCipher struct{ keys vault.KeyProvider }

var _ browser.CookieCipher = browserCookieCipher{}

func newBrowserCookieCipher(home string) browser.CookieCipher {
	return browserCookieCipher{keys: config.NewVaultKeyProvider(home, os.LookupEnv)}
}

func (c browserCookieCipher) aead() (cipher.AEAD, error) {
	master, err := c.keys.Key()
	if err != nil {
		return nil, errors.New("Cannot read the browser encryption key.")
	}
	defer clear(master)
	key, err := hkdf.Key(sha256.New, master, nil, "compozy/browser/cookie-sync/v1", 32)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (c browserCookieCipher) Seal(plain, aad []byte) ([]byte, error) {
	a, err := c.aead()
	if err != nil {
		return nil, err
	}
	// #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce.
	return a.Seal(nil, nil, plain, aad), nil
}

func (c browserCookieCipher) Open(sealed, aad []byte) ([]byte, error) {
	a, err := c.aead()
	if err != nil {
		return nil, err
	}
	return a.Open(nil, nil, sealed, aad)
}

type browserPurges struct{ db *sql.DB }

var _ browser.PurgeRepository = browserPurges{}

func (p browserPurges) repo() globaldb.BrowserPurges {
	return globaldb.BrowserPurges{DB: p.db}
}

func (p browserPurges) Stage(ctx context.Context, rows []browser.PartitionPurge) error {
	purges := make([]globaldb.DesktopPartitionPurge, len(rows))
	for i, row := range rows {
		purges[i] = globaldb.DesktopPartitionPurge(row)
	}
	return p.repo().Stage(ctx, purges)
}

func (p browserPurges) FinishStage(ctx context.Context, ws string, commit bool) error {
	return p.repo().FinishStage(ctx, ws, commit)
}

func (p browserPurges) StagedWorkspaces(ctx context.Context) ([]string, error) {
	return p.repo().StagedWorkspaces(ctx)
}

func (p browserPurges) Enqueue(ctx context.Context, row browser.PartitionPurge) error {
	return p.repo().Enqueue(ctx, globaldb.DesktopPartitionPurge(row))
}

func (p browserPurges) Pending(ctx context.Context) ([]browser.PartitionPurge, error) {
	rows, err := p.repo().Pending(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]browser.PartitionPurge, len(rows))
	for i, row := range rows {
		out[i] = browser.PartitionPurge(row)
	}
	return out, nil
}

func (p browserPurges) Acknowledge(ctx context.Context, id string) error {
	return p.repo().Acknowledge(ctx, id)
}

func (p browserPurges) workspaceExists(ctx context.Context, ws string) (bool, error) {
	return p.repo().WorkspaceExists(ctx, ws)
}
