package daemon

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/macsec"
)

const (
	browserLoginKeyService = "CompozyOS browser logins"
	browserLoginKeySize    = 32
	browserLoginKeyRetry   = 30 * time.Second
	// A silent read never waits for a person. The limit covers a Keychain that does not answer.
	browserLoginKeyTimeout = 5 * time.Second
)

var errBrowserLoginKeyInvalid = errors.New("the key of the imported logins has a wrong size")

// browserLoginKeyRecords deletes the logins that no key can open.
type browserLoginKeyRecords interface {
	HasLoginRecords(ctx context.Context) (bool, error)
	LoseLoginRecords(ctx context.Context) ([]string, error)
}

// browserLoginRecordKey seals the login records with a key that only the signed daemon can read from the
// macOS Keychain. The Keychain item belongs to one CompozyOS home. This key never replaces the vault key,
// and the vault key never replaces this one.
type browserLoginRecordKey struct {
	keychain macsec.Keychain
	metadata browserLoginMetadata
	records  browserLoginKeyRecords
	logger   *slog.Logger

	// turn makes a read, the deletion of the records and a new key one step for other callers.
	turn chan struct{}

	mu      sync.RWMutex
	state   browser.LoginKeyState // Empty until the first answer of the Keychain.
	aead    cipher.AEAD
	retryAt time.Time
}

var _ browser.LoginRecordCipher = (*browserLoginRecordKey)(nil)

func newBrowserLoginRecordKey(
	keychain macsec.Keychain,
	metadata browserLoginMetadata,
	records browserLoginKeyRecords,
	logger *slog.Logger,
) *browserLoginRecordKey {
	return &browserLoginRecordKey{
		keychain: keychain, metadata: metadata, records: records, logger: logger, turn: make(chan struct{}, 1),
	}
}

// Known returns the last answer and reads nothing. It is empty before the first read of a daemon run.
func (k *browserLoginRecordKey) Known() browser.LoginKeyState {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.state
}

func (k *browserLoginRecordKey) State(ctx context.Context) browser.LoginKeyState {
	if !k.fresh() && k.take(ctx) == nil {
		defer k.release()
		if !k.fresh() {
			k.load(ctx)
		}
	}
	if state := k.Known(); state != "" {
		return state
	}
	// The Keychain did not answer yet, so the browser acts as with a locked key.
	return browser.LoginKeyLocked
}

// Prepare gives an import a key that works. It creates one for a home with no key or with a lost key, and
// reads it back. It opens no prompt, and it returns ErrLoginKeyLocked if macOS does not give the key now.
func (k *browserLoginRecordKey) Prepare(ctx context.Context) error {
	if err := k.take(ctx); err != nil {
		return err
	}
	defer k.release()
	if k.Known() == browser.LoginKeyReady {
		return nil
	}
	// The operator waits for this answer, so the wait between two reads does not apply.
	k.load(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	switch k.Known() {
	case browser.LoginKeyReady:
		return nil
	case browser.LoginKeyLost:
		return k.create(ctx)
	default:
		return browser.ErrLoginKeyLocked
	}
}

func (k *browserLoginRecordKey) Seal(plaintext, aad []byte) ([]byte, error) {
	aead, err := k.ready()
	if err != nil {
		return nil, err
	}
	// #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce.
	return aead.Seal(nil, nil, plaintext, aad), nil
}

func (k *browserLoginRecordKey) Open(ciphertext, aad []byte) ([]byte, error) {
	aead, err := k.ready()
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, nil, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("open a login record: %w", err)
	}
	return plaintext, nil
}

func (k *browserLoginRecordKey) ready() (cipher.AEAD, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	switch k.state {
	case browser.LoginKeyReady:
		return k.aead, nil
	case browser.LoginKeyLost:
		return nil, browser.ErrLoginKeyLost
	default:
		return nil, browser.ErrLoginKeyLocked
	}
}

// fresh says if the last answer still counts. A key that is ready or lost stays so until Prepare.
func (k *browserLoginRecordKey) fresh() bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	switch k.state {
	case browser.LoginKeyReady, browser.LoginKeyLost:
		return true
	case browser.LoginKeyLocked:
		return time.Now().Before(k.retryAt)
	default:
		return false
	}
}

func (k *browserLoginRecordKey) take(ctx context.Context) error {
	select {
	case k.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (k *browserLoginRecordKey) release() { <-k.turn }

// load makes one silent read and stores the answer. An open prompt and a canceled caller are no answer,
// so they keep the last state. The caller holds the turn.
func (k *browserLoginRecordKey) load(ctx context.Context) {
	aead, err := k.read(ctx)
	switch {
	case err == nil:
		k.settle(browser.LoginKeyReady, aead)
		return
	case errors.Is(err, macsec.ErrBusy), ctx.Err() != nil:
		return
	case errors.Is(err, macsec.ErrNotFound), errors.Is(err, errBrowserLoginKeyInvalid):
		if err = k.lose(ctx); err == nil {
			k.settle(browser.LoginKeyLost, nil)
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
	if k.settle(browser.LoginKeyLocked, nil) != browser.LoginKeyLocked {
		k.logger.WarnContext(ctx, "CompozyOS cannot use the key of the imported logins now. It will try again.",
			"error", err)
	}
}

// settle stores an answer and returns the earlier one.
func (k *browserLoginRecordKey) settle(state browser.LoginKeyState, aead cipher.AEAD) browser.LoginKeyState {
	k.mu.Lock()
	defer k.mu.Unlock()
	previous := k.state
	k.state, k.aead, k.retryAt = state, aead, time.Now().Add(browserLoginKeyRetry)
	return previous
}

func (k *browserLoginRecordKey) read(ctx context.Context) (cipher.AEAD, error) {
	ctx, cancel := context.WithTimeout(ctx, browserLoginKeyTimeout)
	defer cancel()
	id, found, err := k.metadata.GetAppMetadata(ctx, metadataBrowserLoginKeyID)
	if err != nil {
		return nil, err
	}
	if !found {
		// This home never made a key, so there is no item to look for.
		return nil, macsec.ErrNotFound
	}
	secret, err := k.keychain.ReadSilent(ctx, browserLoginKeyItem(id))
	defer clear(secret)
	if err != nil {
		return nil, err
	}
	return newBrowserLoginAEAD(secret)
}

// lose deletes the records before anyone sees the lost key.
func (k *browserLoginRecordKey) lose(ctx context.Context) error {
	found, err := k.records.HasLoginRecords(ctx)
	if err != nil || !found {
		return err
	}
	profiles, err := k.records.LoseLoginRecords(ctx)
	if err != nil {
		return err
	}
	k.logger.WarnContext(ctx, "The key of the imported logins is lost. CompozyOS deleted the stored logins.",
		"profiles", len(profiles))
	return nil
}

// create stores a new key. The caller holds the turn and knows that no record needs the earlier key.
func (k *browserLoginRecordKey) create(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, browserLoginKeyTimeout)
	defer cancel()
	aead, err := k.store(ctx)
	if errors.Is(err, macsec.ErrLocked) {
		return errors.Join(browser.ErrLoginKeyLocked, err)
	}
	if err != nil {
		return fmt.Errorf("create the key of the imported logins: %w", err)
	}
	k.settle(browser.LoginKeyReady, aead)
	return nil
}

func (k *browserLoginRecordKey) store(ctx context.Context) (cipher.AEAD, error) {
	id, found, err := k.metadata.GetAppMetadata(ctx, metadataBrowserLoginKeyID)
	if err != nil {
		return nil, err
	}
	if !found {
		// The ID comes first, so a stop after the next step cannot leave an item that nobody finds.
		id = rand.Text()
		if err := k.metadata.SetAppMetadata(ctx, metadataBrowserLoginKeyID, id); err != nil {
			return nil, err
		}
	}
	item := browserLoginKeyItem(id)
	secret := make([]byte, browserLoginKeySize)
	defer clear(secret)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	err = k.keychain.Create(ctx, item, secret)
	if errors.Is(err, macsec.ErrExists) {
		// The read before this step found no valid key, so the item has an invalid one.
		if err = k.keychain.Delete(ctx, item); err == nil {
			err = k.keychain.Create(ctx, item, secret)
		}
	}
	if err != nil {
		return nil, err
	}
	stored, err := k.keychain.ReadSilent(ctx, item)
	defer clear(stored)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare(stored, secret) != 1 {
		return nil, errors.New("the Keychain returned a different key")
	}
	return newBrowserLoginAEAD(stored)
}

func browserLoginKeyItem(id string) macsec.Item {
	return macsec.Item{Service: browserLoginKeyService, Account: id}
}

func newBrowserLoginAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != browserLoginKeySize {
		return nil, errBrowserLoginKeyInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
