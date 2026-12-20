package browser

import (
	"context"
	"encoding/json"
	"time"
)

type CookieCheckpoint struct {
	Profile    ProcessKey
	Generation uint64
	Ciphertext []byte
	// A runtime switch commits the tab choices with the new profile generation.
	Runtime RuntimeKind
	TabIDs  []string
}

// SaveCheckpoint compares expectedGeneration with the stored generation and
// updates both generation and ciphertext in the same transaction.
type CookieCheckpointStore interface {
	SaveCheckpoint(ctx context.Context, expectedGeneration uint64, checkpoint CookieCheckpoint) error
}
type CookieSync struct {
	Cipher CookieCipher
	Store  CookieCheckpointStore
}

func cookieAAD(key ProcessKey, generation uint64) ([]byte, error) {
	if key.BrowserProfile == profileIncognito {
		return nil, failure(ErrorCodeIncognitoPersistenceDenied, "Incognito cookies cannot be saved.")
	}
	storage := key.WorkspaceID
	if storage == "" || storage == userWorkspace {
		storage = userWorkspacePrefix + key.ProfileID
	}
	return json.Marshal([]any{key.ProfileID, storage, key.BrowserProfile, generation})
}

func (s CookieSync) Save(ctx context.Context, key ProcessKey, expected, generation uint64, cookies []Cookie) error {
	return s.save(ctx, expected, CookieCheckpoint{Profile: key, Generation: generation}, cookies)
}

func (s CookieSync) save(ctx context.Context, expected uint64, checkpoint CookieCheckpoint, cookies []Cookie) error {
	generation := checkpoint.Generation
	aad, err := cookieAAD(checkpoint.Profile, generation)
	if err != nil {
		return err
	}
	if s.Cipher == nil || s.Store == nil || expected == 0 || generation < expected || generation-expected > 1 {
		return denied()
	}
	raw, err := json.Marshal(cookies)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed, err := s.Cipher.Seal(raw, aad)
	if err != nil {
		return err
	}
	checkpoint.Ciphertext = sealed
	return s.Store.SaveCheckpoint(ctx, expected, checkpoint)
}

func (s CookieSync) Open(key ProcessKey, generation uint64, sealed []byte) ([]Cookie, error) {
	aad, err := cookieAAD(key, generation)
	if err != nil {
		return nil, err
	}
	if s.Cipher == nil {
		return nil, denied()
	}
	raw, err := s.Cipher.Open(sealed, aad)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	var cookies []Cookie
	if err := json.Unmarshal(raw, &cookies); err != nil {
		return nil, err
	}
	return cookies, nil
}

func liveCookies(cookies []Cookie, now time.Time) []Cookie {
	live := make([]Cookie, 0, len(cookies))
	for _, c := range cookies {
		if c.Session || c.Expires <= 0 || c.Expires > float64(now.Unix()) {
			live = append(live, c)
		}
	}
	return live
}
