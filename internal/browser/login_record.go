package browser

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver"
)

// heldLogin is a login that a lease received from the record, or saved in it.
type heldLogin struct {
	revision string
	// cookies have their real expiry. The headless browser has no expiry for them.
	cookies []Cookie
}

func newLoginRevision() string { return rand.Text() }

// The associated data binds a sealed login to its place, so a row cannot move to another profile or site.
func loginAAD(key ProcessKey, site, revision string) ([]byte, error) {
	return json.Marshal([]string{key.ProfileID, key.BrowserProfile, site, revision})
}

func sealLogin(c LoginRecordCipher, key ProcessKey, site, revision string, cookies []Cookie) ([]byte, error) {
	aad, err := loginAAD(key, site, revision)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(cookies)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	return c.Seal(raw, aad)
}

func openLogin(c LoginRecordCipher, key ProcessKey, record *browserdata.LoginRecord) ([]Cookie, error) {
	aad, err := loginAAD(key, record.Site, record.Revision)
	if err != nil {
		return nil, err
	}
	raw, err := c.Open(record.Sealed, aad)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	var cookies []Cookie
	if err := json.Unmarshal(raw, &cookies); err != nil {
		// The JSON error can quote a part of the value.
		return nil, errors.New("the record of an imported login is invalid")
	}
	return cookies, nil
}

func sessionCookie(c Cookie) bool { return c.Session || c.Expires <= 0 }

// recordCookies puts cookies into the form of the record: only live cookies that a browser can set again,
// one form for a session cookie, and a fixed order.
func recordCookies(cookies []Cookie, now time.Time) []Cookie {
	out := make([]Cookie, 0, len(cookies))
	for _, c := range liveCookies(cookies, now) {
		if c.Opaque {
			continue
		}
		if sessionCookie(c) {
			c.Session, c.Expires = true, 0
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Cookie) int {
		return cmp.Or(
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.Domain, b.Domain),
			cmp.Compare(a.Path, b.Path), cmp.Compare(a.PartitionKey, b.PartitionKey),
		)
	})
	return out
}

func cookiesByID(cookies []Cookie) map[driver.CookieID]Cookie {
	out := make(map[driver.CookieID]Cookie, len(cookies))
	for _, c := range cookies {
		out[c.ID()] = c
	}
	return out
}

// mergeLogin adds and replaces cookies. The sync deletes none, because Chrome no longer has it (ADR-004).
func mergeLogin(record, changed []Cookie, now time.Time) []Cookie {
	next := cookiesByID(changed)
	merged := slices.Clone(changed)
	for _, c := range record {
		if _, ok := next[c.ID()]; !ok {
			merged = append(merged, c)
		}
	}
	return recordCookies(merged, now)
}

// updateLogin copies the state of one site from the jar to its record (ADR-005, rule 11). A cookie that the
// site deleted leaves the record, and a new expiry wins. A session cookie keeps the expiry of the record.
// The second result has the headless cookies that are past their real expiry, because Chromium cannot know it.
func updateLogin(record, jar []Cookie, runtime LoginRuntime, now time.Time) (next, expired []Cookie) {
	known := cookiesByID(record)
	seen := make(map[driver.CookieID]bool, len(jar))
	hidden := make(map[driver.CookieID]bool)
	for _, c := range jar {
		if c.Opaque {
			c.PartitionKey = ""
			hidden[c.ID()] = true
			continue
		}
		id := c.ID()
		seen[id] = true
		if old, ok := known[id]; ok && sessionCookie(c) && !sessionCookie(old) {
			alive := old.Expires > float64(now.Unix())
			if !alive && runtime == browserdata.LoginRuntimeHeadless {
				expired = append(expired, c)
				continue
			}
			if alive {
				c.Session, c.Expires = false, old.Expires
			}
		}
		next = append(next, c)
	}
	for _, c := range record {
		id := c.ID()
		if seen[id] {
			continue
		}
		// The browser has a cookie with this name that it cannot export, so its absence proves no deletion.
		id.Partition = ""
		if hidden[id] {
			next = append(next, c)
		}
	}
	return recordCookies(next, now), expired
}
