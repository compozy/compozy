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
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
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

func (p browserPurges) Stage(ctx context.Context, rows []browser.PartitionPurge) (err error) {
	if len(rows) == 0 {
		return nil
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	q := sqlcgen.New(tx)
	for _, row := range rows {
		if err = q.StageDesktopPartitionPurge(
			ctx,
			sqlcgen.StageDesktopPartitionPurgeParams(browserPurgeParams(row)),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func browserPurgeParams(row browser.PartitionPurge) sqlcgen.EnqueueDesktopPartitionPurgeParams {
	return sqlcgen.EnqueueDesktopPartitionPurgeParams{
		PurgeID:     row.ID,
		ProfileID:   row.ProfileID,
		WorkspaceID: row.WorkspaceID,
		Partition:   row.Partition,
		ProfileGen:  int64(row.Generation),
		RequestedAt: time.Now().UnixMilli(),
	}
}

func (p browserPurges) FinishStage(ctx context.Context, ws string, commit bool) error {
	q := sqlcgen.New(p.db)
	if commit {
		_, err := q.PromoteStagedDesktopPartitionPurges(ctx, ws)
		return err
	}
	_, err := q.DiscardStagedDesktopPartitionPurges(ctx, ws)
	return err
}

func (p browserPurges) StagedWorkspaces(ctx context.Context) ([]string, error) {
	return sqlcgen.New(p.db).ListStagedDesktopPurgeWorkspaces(ctx)
}

func (p browserPurges) Enqueue(ctx context.Context, row browser.PartitionPurge) error {
	return sqlcgen.New(p.db).EnqueueDesktopPartitionPurge(ctx, browserPurgeParams(row))
}

func (p browserPurges) Pending(ctx context.Context) ([]browser.PartitionPurge, error) {
	rows, err := sqlcgen.New(p.db).ListPendingDesktopPartitionPurges(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]browser.PartitionPurge, 0, len(rows))
	for _, r := range rows {
		out = append(
			out,
			browser.PartitionPurge{
				ID:          r.PurgeID,
				ProfileID:   r.ProfileID,
				WorkspaceID: r.WorkspaceID,
				Partition:   r.Partition,
				Generation:  uint64(r.ProfileGen),
			},
		)
	}
	return out, nil
}

func (p browserPurges) Acknowledge(ctx context.Context, id string) error {
	_, err := sqlcgen.New(p.db).
		AcknowledgeDesktopPartitionPurge(ctx, sqlcgen.AcknowledgeDesktopPartitionPurgeParams{PurgeID: id, AcknowledgedAt: sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}})
	return err
}

func (p browserPurges) workspaceExists(ctx context.Context, ws string) (bool, error) {
	_, err := sqlcgen.New(p.db).GetWorkspace(ctx, ws)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
