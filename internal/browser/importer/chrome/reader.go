// Package chrome reads the profiles and cookies of the installed Google Chrome on macOS.
// It never writes in the Chrome folder, and it knows nothing about destinations.
package chrome

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/cookiesite"
	"github.com/compozy/compozy/internal/macsec"
)

// Cookie is one live cookie with its real expiry.
type Cookie struct {
	Name, Value string
	// Domain starts with a dot, unless the cookie belongs to one host only.
	Domain, Path string
	// SameSite is "None", "Lax", "Strict", or empty if the site did not set it.
	SameSite string
	// Expires is zero for a session cookie.
	Expires          time.Time
	Secure, HTTPOnly bool
	// Partition is nil for a cookie without a partition.
	Partition *Partition
}

// Partition is the partition key of a cookie.
type Partition struct {
	TopLevelSite         string
	HasCrossSiteAncestor bool
}

// Site is a registrable domain with its live cookies.
type Site struct {
	Domain      string
	CookieCount int
}

// SiteCookies has the live cookies and the fingerprint of one site, from the same copy of the store.
type SiteCookies struct {
	Site        string
	Cookies     []Cookie
	Fingerprint []byte
}

// State is the last known state of a cookie store. Its zero value reports each site as changed.
type State struct {
	// Version changes with the size or the modification time of a store file.
	Version string
	// Sites has the fingerprint of each site.
	Sites map[string][]byte
}

// Config connects a Reader. All fields except App are required.
type Config struct {
	// UserDataDir is the folder with the Chrome profiles.
	UserDataDir string
	// App reads the same folder if macOS denies it to this process. It is optional.
	App Folder
	// PrivateDir holds copies while a read runs. The Reader owns the folder and its content.
	PrivateDir string
	Keychain   macsec.Keychain
	// FingerprintKey returns a secret of this CompozyOS home. The Reader clears it.
	FingerprintKey func() ([]byte, error)
}

// Reader reads one Chrome folder.
type Reader struct {
	folder         Folder
	privateDir     string
	keychain       macsec.Keychain
	fingerprintKey func() ([]byte, error)
	now            func() time.Time
}

func New(config Config) *Reader {
	return &Reader{
		folder: sharedFolder{
			own: &localFolder{userDataDir: config.UserDataDir, copyFile: copyStoreFile},
			app: config.App,
		},
		privateDir:     config.PrivateDir,
		keychain:       config.Keychain,
		fingerprintKey: config.FingerprintKey,
		now:            time.Now,
	}
}

// UserDataDir returns the Chrome folder of a user on macOS.
func UserDataDir(home string) string {
	return filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
}

// Installed says if the Chrome app is present. It reads nothing in the Chrome folder.
func Installed(home string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, folder := range []string{"/Applications", filepath.Join(home, "Applications")} {
		if info, err := os.Stat(filepath.Join(folder, "Google Chrome.app")); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// Clean deletes copies that a stopped process left. Call it at the start, before the first read.
func (r *Reader) Clean() error {
	if err := os.RemoveAll(r.privateDir); err != nil {
		return fmt.Errorf("chrome: delete old private copies: %w", err)
	}
	return nil
}

// Sites lists the sites with live cookies. It needs no key.
func (r *Reader) Sites(ctx context.Context, profile string) ([]Site, error) {
	groups, _, err := r.groups(ctx, profile)
	if err != nil {
		return nil, err
	}
	defer groups.clear()
	now := r.now()
	sites := make([]Site, 0, len(groups))
	for domain, rows := range groups {
		if count := liveCount(rows, now); count > 0 {
			sites = append(sites, Site{Domain: domain, CookieCount: count})
		}
	}
	if len(sites) == 0 {
		return nil, fmt.Errorf("%w: no live cookies", ErrEmpty)
	}
	slices.SortFunc(sites, func(a, b Site) int { return strings.Compare(a.Domain, b.Domain) })
	return sites, nil
}

// Changed returns the new state and the sites with live cookies that differ from prev. It needs no Chrome
// key. A site that disappeared is not a change.
func (r *Reader) Changed(ctx context.Context, profile string, prev State) (State, []string, error) {
	if !validProfile(profile) {
		return prev, nil, ErrInvalidProfile
	}
	version, err := r.folder.StoreVersion(ctx, profile)
	if err != nil {
		return prev, nil, err
	}
	if version == prev.Version {
		return prev, nil, nil
	}
	groups, version, err := r.groups(ctx, profile)
	if err != nil {
		return prev, nil, err
	}
	defer groups.clear()
	prints, err := r.fingerprints(groups)
	if err != nil {
		return prev, nil, err
	}
	now := r.now()
	var changed []string
	for domain, current := range prints {
		if !hmac.Equal(current, prev.Sites[domain]) && liveCount(groups[domain], now) > 0 {
			changed = append(changed, domain)
		}
	}
	slices.Sort(changed)
	return State{Version: version, Sites: prints}, changed, nil
}

// Cookies decrypts the live cookies of sites. A nil slice means every site. The result leaves out a site with
// no live cookie. The key read comes last, so a store that this version cannot read opens no prompt.
func (r *Reader) Cookies(ctx context.Context, profile string, sites []string, interactive bool) ([]SiteCookies, error) {
	groups, _, err := r.groups(ctx, profile)
	if err != nil {
		return nil, err
	}
	defer groups.clear()
	prints, err := r.fingerprints(groups)
	if err != nil {
		return nil, err
	}
	now := r.now()
	selected, encrypted, err := selectSites(groups, sites, now)
	if err != nil || len(selected) == 0 {
		return nil, err
	}
	var keys decrypter
	if encrypted {
		if keys, err = r.decrypter(ctx, interactive); err != nil {
			return nil, err
		}
	}
	result := make([]SiteCookies, 0, len(selected))
	unreadable := false
	for _, domain := range selected {
		cookies, complete := openRows(groups[domain], keys, now)
		unreadable = unreadable || !complete
		if len(cookies) > 0 {
			result = append(result, SiteCookies{Site: domain, Cookies: cookies, Fingerprint: prints[domain]})
		}
	}
	if len(result) == 0 && unreadable {
		return nil, fmt.Errorf("%w: the key opens no value", ErrFormatUnknown)
	}
	return result, nil
}

// selectSites returns the requested sites with live cookies in order, and says if a value needs the key.
func selectSites(groups siteRows, sites []string, now time.Time) (selected []string, encrypted bool, err error) {
	for domain, rows := range groups {
		if sites != nil && !slices.Contains(sites, domain) || liveCount(rows, now) == 0 {
			continue
		}
		selected = append(selected, domain)
		for i := range rows {
			if len(rows[i].encrypted) == 0 || !rows[i].live(now) {
				continue
			}
			if !supportedValue(rows[i].encrypted) {
				return nil, false, fmt.Errorf("%w: value version", ErrFormatUnknown)
			}
			encrypted = true
		}
	}
	if len(selected) == 0 && sites == nil {
		return nil, false, fmt.Errorf("%w: no live cookies", ErrEmpty)
	}
	slices.Sort(selected)
	return selected, encrypted, nil
}

// openRows returns the live cookies of a site. complete is false if a value did not open.
func openRows(rows []row, keys decrypter, now time.Time) (cookies []Cookie, complete bool) {
	complete = true
	for i := range rows {
		if !rows[i].live(now) {
			continue
		}
		value, ok := rows[i].open(keys)
		if !ok {
			complete = false
			continue
		}
		if cookie, ok := rows[i].cookie(value); ok {
			cookies = append(cookies, cookie)
		}
	}
	return cookies, complete
}

// ProbeKey reads the key one time and drops it. Only an interactive read can open the macOS prompt.
func (r *Reader) ProbeKey(ctx context.Context, interactive bool) error {
	password, err := r.readKey(ctx, interactive)
	clear(password)
	return err
}

func (r *Reader) decrypter(ctx context.Context, interactive bool) (decrypter, error) {
	password, err := r.readKey(ctx, interactive)
	if err != nil {
		return nil, err
	}
	defer clear(password)
	keys, err := newDecrypter(password)
	if err != nil {
		return nil, fmt.Errorf("%w: derive the key: %w", ErrFormatUnknown, err)
	}
	return keys, nil
}

func (r *Reader) readKey(ctx context.Context, interactive bool) ([]byte, error) {
	read := r.keychain.ReadSilent
	if interactive {
		read = r.keychain.ReadInteractive
	}
	password, err := read(ctx, keychainItem)
	if err != nil {
		return nil, keyError(err, interactive)
	}
	return password, nil
}

type siteRows map[string][]row

func (g siteRows) clear() {
	for _, rows := range g {
		clearRows(rows)
	}
}

func (r *Reader) groups(ctx context.Context, profile string) (siteRows, string, error) {
	if !validProfile(profile) {
		return nil, "", ErrInvalidProfile
	}
	rows, version, err := r.load(ctx, profile)
	if err != nil {
		return nil, "", err
	}
	groups := make(siteRows)
	for i := range rows {
		site := cookiesite.Of(rows[i].host)
		groups[site] = append(groups[site], rows[i])
	}
	return groups, version, nil
}

// fingerprints covers all rows of a site, so the passage of time alone changes nothing. It leaves out the
// access and update times.
func (r *Reader) fingerprints(groups siteRows) (map[string][]byte, error) {
	key, err := r.fingerprintKey()
	if err != nil {
		return nil, fmt.Errorf("chrome: read the fingerprint key: %w", err)
	}
	defer clear(key)
	prints := make(map[string][]byte, len(groups))
	for site, rows := range groups {
		sums := make([][]byte, len(rows))
		for i := range rows {
			sums[i] = rows[i].sum(key)
		}
		// The row order follows the update time, so it must not count.
		slices.SortFunc(sums, func(a, b []byte) int { return strings.Compare(string(a), string(b)) })
		mac := hmac.New(sha256.New, key)
		for _, sum := range sums {
			mac.Write(sum)
		}
		prints[site] = mac.Sum(nil)
	}
	return prints, nil
}

func (r *row) sum(key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	field := func(data []byte) {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(data)))
		mac.Write(size[:])
		mac.Write(data)
	}
	for _, text := range []string{r.name, r.host, r.path, r.partition, r.value} {
		field([]byte(text))
	}
	field(r.encrypted)
	field(fmt.Appendf(nil, "%d %d %t %t %t", r.expires, r.sameSite, r.crossSite, r.secure, r.httpOnly))
	return mac.Sum(nil)
}

func liveCount(rows []row, now time.Time) int {
	count := 0
	for i := range rows {
		if rows[i].live(now) {
			count++
		}
	}
	return count
}

// open returns the value. Chrome itself drops a row with both a plain and an encrypted value.
func (r *row) open(keys decrypter) (string, bool) {
	if len(r.encrypted) == 0 {
		return r.value, true
	}
	if r.value != "" {
		return "", false
	}
	return keys.open(r.host, r.encrypted)
}

// cookie returns false for a cookie that a destination cannot represent. It never widens a partition.
func (r *row) cookie(value string) (Cookie, bool) {
	// The browser protocol is JSON, which would change other bytes.
	if !utf8.ValidString(r.name) || !utf8.ValidString(value) {
		return Cookie{}, false
	}
	cookie := Cookie{
		Name: r.name, Value: value, Domain: r.host, Path: r.path,
		Expires: r.expiry(), Secure: r.secure, HTTPOnly: r.httpOnly,
	}
	// Source: DBCookieSameSite in net/extras/sqlite/sqlite_persistent_cookie_store.cc.
	switch r.sameSite {
	case 0:
		cookie.SameSite = "None"
	case 1:
		cookie.SameSite = "Lax"
	case 2:
		cookie.SameSite = "Strict"
	}
	if r.partition != "" {
		site, err := url.Parse(r.partition)
		if err != nil || site.Host == "" || (site.Scheme != "https" && site.Scheme != "http") {
			return Cookie{}, false
		}
		cookie.Partition = &Partition{TopLevelSite: r.partition, HasCrossSiteAncestor: r.crossSite}
	}
	return cookie, true
}

func readLimited(path string, limit int64) (data []byte, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	data, err = io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("the file is too large")
	}
	return data, nil
}
