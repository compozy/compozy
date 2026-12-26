// Package chrometest writes a synthetic Chrome folder. It never opens a real one.
package chrometest

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1" // #nosec G505 -- Chrome derives its key with HMAC-SHA1.
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	_ "modernc.org/sqlite" // Register the SQLite driver.

	"github.com/compozy/compozy/internal/macsec"
)

// Phrase is the synthetic content of the Keychain item.
const Phrase = "synthetic-chrome-phrase"

// Schema is the version that Folder writes.
const Schema = 24

const windowsEpochOffset = 11_644_473_600_000_000

// Item is the Keychain item that Chrome uses.
var Item = macsec.Item{Service: "Chrome Safe Storage", Account: "Chrome"}

// Cookie is one row. The value is encrypted unless Plain is set.
type Cookie struct {
	Host, Name, Value string
	// Path is "/" if it is empty.
	Path string
	// Expires is zero for a session cookie.
	Expires          time.Time
	Secure, HTTPOnly bool
	// SameSite is the integer of Chrome: -1 unspecified, 0 None, 1 Lax, 2 Strict.
	SameSite     int
	TopFrameSite string
	CrossSite    bool
	Updated      time.Time
	Plain        bool
	// EmptyKey encrypts with the key that Chrome uses without Keychain access.
	EmptyKey bool
	// Raw replaces the encrypted value.
	Raw []byte
}

// Folder is a synthetic Chrome user data folder.
type Folder string

// New writes a folder with one profile, "Default".
func New(tb testing.TB) Folder {
	tb.Helper()
	folder := Folder(tb.TempDir())
	folder.WriteProfiles(tb, "Default", map[string]string{"Default": "Person 1"})
	return folder
}

// Seed writes one profile, "Default", with its cookies. It is for a program that has no testing.TB.
func (f Folder) Seed(ctx context.Context, cookies ...Cookie) (err error) {
	if err := f.writeProfiles("Default", map[string]string{"Default": "Person 1"}); err != nil {
		return err
	}
	db, err := f.open(ctx, "Default")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	for i := range cookies {
		if err := put(ctx, db, &cookies[i]); err != nil {
			return err
		}
	}
	return nil
}

// WriteProfiles writes the profile list with the order of the profiles, and creates each profile folder.
func (f Folder) WriteProfiles(tb testing.TB, lastUsed string, names map[string]string, order ...string) {
	tb.Helper()
	if err := f.writeProfiles(lastUsed, names, order...); err != nil {
		tb.Fatal(err)
	}
}

func (f Folder) writeProfiles(lastUsed string, names map[string]string, order ...string) error {
	cache := make(map[string]any, len(names))
	for id, name := range names {
		cache[id] = map[string]any{"name": name}
		if err := os.MkdirAll(filepath.Join(string(f), id), 0o700); err != nil {
			return fmt.Errorf("create the profile folder: %w", err)
		}
	}
	data, err := json.Marshal(map[string]any{"profile": map[string]any{
		"last_used": lastUsed, "info_cache": cache, "profiles_order": order,
	}})
	if err != nil {
		return fmt.Errorf("encode the profile list: %w", err)
	}
	if err := os.WriteFile(filepath.Join(string(f), "Local State"), data, 0o600); err != nil {
		return fmt.Errorf("write the profile list: %w", err)
	}
	return nil
}

// Open opens the cookie store of a profile and creates its tables.
func (f Folder) Open(tb testing.TB, profile string) *sql.DB {
	tb.Helper()
	db, err := f.open(tb.Context(), profile)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := db.Close(); err != nil {
			tb.Errorf("close the cookie store: %v", err)
		}
	})
	return db
}

func (f Folder) open(ctx context.Context, profile string) (*sql.DB, error) {
	dsn := url.URL{Scheme: "file", Path: filepath.Join(string(f), profile, "Cookies")}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open the cookie store: %w", err)
	}
	db.SetMaxOpenConns(1)
	// Source: CreateV24Schema in net/extras/sqlite/sqlite_persistent_cookie_store.cc, read on 2026-12-23.
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS meta(key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR)`,
		`CREATE TABLE IF NOT EXISTS cookies(creation_utc INTEGER NOT NULL, host_key TEXT NOT NULL,
			top_frame_site_key TEXT NOT NULL, name TEXT NOT NULL, value TEXT NOT NULL,
			encrypted_value BLOB NOT NULL, path TEXT NOT NULL, expires_utc INTEGER NOT NULL,
			is_secure INTEGER NOT NULL, is_httponly INTEGER NOT NULL, last_access_utc INTEGER NOT NULL,
			has_expires INTEGER NOT NULL, is_persistent INTEGER NOT NULL, priority INTEGER NOT NULL,
			samesite INTEGER NOT NULL, source_scheme INTEGER NOT NULL, source_port INTEGER NOT NULL,
			last_update_utc INTEGER NOT NULL, source_type INTEGER NOT NULL,
			has_cross_site_ancestor INTEGER NOT NULL)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS cookies_unique_index ON cookies(host_key, top_frame_site_key,
			has_cross_site_ancestor, name, path, source_scheme, source_port)`,
	} {
		if err := exec(ctx, db, statement); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	if err := exec(ctx, db, `INSERT OR IGNORE INTO meta(key, value) VALUES ('version', ?)`, Schema); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// WriteCookies adds cookies to a profile, or replaces equal ones.
func (f Folder) WriteCookies(tb testing.TB, profile string, cookies ...Cookie) {
	tb.Helper()
	db := f.Open(tb, profile)
	for i := range cookies {
		Put(tb, db, &cookies[i])
	}
}

// Executor is a database or a transaction.
type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Exec runs one statement.
func Exec(tb testing.TB, db Executor, statement string, args ...any) {
	tb.Helper()
	if err := exec(tb.Context(), db, statement, args...); err != nil {
		tb.Fatal(err)
	}
}

func exec(ctx context.Context, db Executor, statement string, args ...any) error {
	if _, err := db.ExecContext(ctx, statement, args...); err != nil {
		return fmt.Errorf("change the synthetic store: %w", err)
	}
	return nil
}

// Put writes one row.
func Put(tb testing.TB, db Executor, cookie *Cookie) {
	tb.Helper()
	if err := put(tb.Context(), db, cookie); err != nil {
		tb.Fatal(err)
	}
}

func put(ctx context.Context, db Executor, cookie *Cookie) (err error) {
	path := cookie.Path
	if path == "" {
		path = "/"
	}
	plain, encrypted := "", []byte{}
	switch {
	case cookie.Raw != nil:
		encrypted = cookie.Raw
	case cookie.Plain:
		plain = cookie.Value
	default:
		if encrypted, err = encrypt(cookie.Host, cookie.Value, cookie.EmptyKey); err != nil {
			return err
		}
	}
	persistent := !cookie.Expires.IsZero()
	return exec(ctx, db, `INSERT OR REPLACE INTO cookies(creation_utc, host_key, top_frame_site_key, name, value,
		encrypted_value, path, expires_utc, is_secure, is_httponly, last_access_utc, has_expires, is_persistent,
		priority, samesite, source_scheme, source_port, last_update_utc, source_type, has_cross_site_ancestor)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 1, ?, 2, 443, ?, 1, ?)`,
		chromeTime(cookie.Updated), cookie.Host, cookie.TopFrameSite, cookie.Name, plain, encrypted, path,
		chromeTime(cookie.Expires), cookie.Secure, cookie.HTTPOnly, persistent, persistent, cookie.SameSite,
		chromeTime(cookie.Updated), cookie.CrossSite)
}

// Encrypt seals a value as Chrome does on macOS.
func Encrypt(tb testing.TB, host, value string, emptyKey bool) []byte {
	tb.Helper()
	sealed, err := encrypt(host, value, emptyKey)
	if err != nil {
		tb.Fatal(err)
	}
	return sealed
}

func encrypt(host, value string, emptyKey bool) ([]byte, error) {
	phrase, iterations := Phrase, 1003
	if emptyKey {
		phrase, iterations = "", 1
	}
	key, err := pbkdf2.Key(sha1.New, phrase, []byte("saltysalt"), iterations, 16)
	if err != nil {
		return nil, fmt.Errorf("derive the synthetic key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create the synthetic cipher: %w", err)
	}
	bound := sha256.Sum256([]byte(host))
	padding := aes.BlockSize - (len(bound)+len(value))%aes.BlockSize
	// #nosec G115 -- the padding is at most one block.
	data := slices.Concat(bound[:], []byte(value), bytes.Repeat([]byte{byte(padding)}, padding))
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(data, data)
	return append([]byte("v10"), data...), nil
}

func chromeTime(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.UnixMicro() + windowsEpochOffset
}
