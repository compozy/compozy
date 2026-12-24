package driver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"
)

const (
	alphaSite = "alpha.example"
	betaSite  = "beta.example"
	gammaSite = "gamma.example"

	loginExpiry float64 = 4102444800
)

// testBrowser is one cookie jar with the rules of Chromium.
type testBrowser struct {
	cookies  []Cookie
	commands []string
	// refused names a cookie that Chromium cannot parse again. It refuses each command that has the cookie.
	refused string
	// ignored names a cookie that a command does not change, and Chromium reports no error.
	ignored string
	// locked is a browser that deletes no single cookie.
	locked bool
}

func (b *testBrowser) store(sessionOnly bool) CookieStore {
	return CookieStore{Read: b.read, Set: b.set, Delete: b.remove, Clear: b.clear, SessionOnly: sessionOnly}
}

func (b *testBrowser) read(_ context.Context, list *CookieList) error {
	b.commands = append(b.commands, "read")
	wire := make([]map[string]any, 0, len(b.cookies))
	for _, c := range b.cookies {
		w := map[string]any{
			"name": c.Name, "value": c.Value, "domain": c.Domain, "path": c.Path, "sameSite": c.SameSite,
			"expires": c.Expires, "httpOnly": c.HTTPOnly, "secure": c.Secure, "session": c.Session,
			"partitionKeyOpaque": c.Opaque,
		}
		if c.PartitionKey != "" {
			w["partitionKey"] = json.RawMessage(c.PartitionKey)
		}
		wire = append(wire, w)
	}
	raw, err := json.Marshal(map[string]any{"cookies": wire})
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, list)
}

func (b *testBrowser) set(_ context.Context, params []CookieParam) error {
	b.commands = append(b.commands, "set")
	if slices.ContainsFunc(params, func(p CookieParam) bool { return p.Name == b.refused }) {
		return errors.New("the browser refused the command")
	}
	for _, p := range params {
		if p.Name == b.ignored {
			continue
		}
		c := Cookie{
			Name: p.Name, Value: p.Value, Domain: p.Domain, Path: p.Path, SameSite: p.SameSite,
			PartitionKey: string(p.Partition), Expires: p.Expires, HTTPOnly: p.HTTPOnly, Secure: p.Secure,
		}
		if c.Expires == 0 {
			c = inMemory(c)
		}
		b.cookies = slices.DeleteFunc(b.cookies, func(old Cookie) bool { return !old.Opaque && old.ID() == c.ID() })
		if c.Session || c.Expires > float64(time.Now().Unix()) {
			b.cookies = append(b.cookies, c)
		}
	}
	return nil
}

func (b *testBrowser) remove(_ context.Context, params map[string]any) error {
	b.commands = append(b.commands, "delete")
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	var p CookieParam
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	id := Cookie{Name: p.Name, Domain: p.Domain, Path: p.Path, PartitionKey: string(p.Partition)}.ID()
	b.cookies = slices.DeleteFunc(b.cookies, func(c Cookie) bool { return !b.locked && !c.Opaque && c.ID() == id })
	return nil
}

func (b *testBrowser) clear(context.Context) error {
	b.commands = append(b.commands, "clear")
	b.cookies = nil
	return nil
}

func testCookie(domain, name, value string) Cookie {
	return Cookie{
		Name: name, Value: value, Domain: domain, Path: "/", SameSite: "Lax", Expires: loginExpiry,
		HTTPOnly: true, Secure: true,
	}
}

func inMemory(c Cookie) Cookie {
	c.Session, c.Expires = true, -1
	return c
}

func sameCookies(got, want []Cookie) bool {
	order := func(a, b Cookie) int {
		return cmp.Or(
			cmp.Compare(a.Domain, b.Domain), cmp.Compare(a.Name, b.Name), cmp.Compare(a.PartitionKey, b.PartitionKey),
		)
	}
	return slices.Equal(slices.SortedFunc(slices.Values(got), order), slices.SortedFunc(slices.Values(want), order))
}

// UT-012: both drivers run each case. Only the headless one writes a login of the record without its expiry.
func TestCookieStore(t *testing.T) {
	t.Parallel()
	const refused, ignored = "refused", "ignored"
	var (
		alpha       = testCookie("."+alphaSite, "sid", "1")
		alphaZone   = testCookie("www."+alphaSite, "zone", "1")
		alphaNew    = testCookie("."+alphaSite, "sid", "2")
		beta        = testCookie("."+betaSite, "sid", "1")
		betaNew     = testCookie("."+betaSite, "sid", "2")
		gamma       = testCookie(gammaSite, "sid", "1")
		partitioned = testCookie("."+alphaSite, "sid", "3")
		sameKey     = testCookie("."+alphaSite, "sid", "4")
		opaque      = testCookie("."+alphaSite, "sid", "5")
	)
	partitioned.PartitionKey = `{"topLevelSite":"https://beta.example","hasCrossSiteAncestor":true}`
	sameKey.PartitionKey = `{"hasCrossSiteAncestor":true,"topLevelSite":"https://beta.example"}`
	opaque.Opaque = true
	withPartition := func(name string) Cookie {
		c := partitioned
		c.Name = name
		return c
	}
	for _, tc := range []struct {
		name string
		jar  []Cookie
		use  func(context.Context, CookieStore) error
		// want has the exact cookies after the call. merged has the cookies that came from the login record.
		want, merged []Cookie
	}{
		{
			name: "Should add and replace the cookies of a login",
			jar:  []Cookie{alpha, alphaZone, beta},
			use: func(ctx context.Context, s CookieStore) error {
				return s.Merge(ctx, []Cookie{alphaNew, gamma}, nil)
			},
			want: []Cookie{alphaZone, beta}, merged: []Cookie{alphaNew, gamma},
		},
		{
			name: "Should delete only the other cookies of the given sites",
			jar:  []Cookie{alpha, alphaZone, beta, gamma},
			use: func(ctx context.Context, s CookieStore) error {
				return s.Merge(ctx, []Cookie{alphaNew}, []string{alphaSite, gammaSite})
			},
			want: []Cookie{beta}, merged: []Cookie{alphaNew},
		},
		{
			name: "Should replace each site of a runtime switch with its expiry except the kept sites",
			jar:  []Cookie{alpha, alphaZone, beta, gamma},
			use: func(ctx context.Context, s CookieStore) error {
				return s.Replace(ctx, []Cookie{betaNew}, []string{alphaSite})
			},
			want: []Cookie{alpha, alphaZone, betaNew},
		},
		{
			name: "Should replace a cookie of the same partition only",
			jar:  []Cookie{alpha, partitioned},
			use:  func(ctx context.Context, s CookieStore) error { return s.Merge(ctx, []Cookie{sameKey}, nil) },
			want: []Cookie{alpha}, merged: []Cookie{sameKey},
		},
		{
			name: "Should skip a cookie that no client can name",
			jar:  []Cookie{alpha, opaque, beta},
			use:  func(ctx context.Context, s CookieStore) error { return s.Merge(ctx, nil, []string{alphaSite}) },
			want: []Cookie{opaque, beta},
		},
		{
			name: "Should delete one cookie at a time after the browser refused the command",
			jar:  []Cookie{withPartition(refused), alpha, beta},
			use:  func(ctx context.Context, s CookieStore) error { return s.Merge(ctx, nil, []string{alphaSite}) },
			want: []Cookie{beta},
		},
		{
			name: "Should delete a cookie that the browser ignored without an error",
			jar:  []Cookie{withPartition(ignored), alpha, beta},
			use:  func(ctx context.Context, s CookieStore) error { return s.Merge(ctx, nil, []string{alphaSite}) },
			want: []Cookie{beta},
		},
		{
			name: "Should not remove a cookie that the browser changed after its export",
			jar:  []Cookie{alphaNew, beta, inMemory(gamma)},
			use: func(ctx context.Context, s CookieStore) error {
				return s.Remove(ctx, []Cookie{alpha, beta, gamma})
			},
			want: []Cookie{alphaNew, inMemory(gamma)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, sessionOnly := range []bool{false, true} {
				b := &testBrowser{cookies: slices.Clone(tc.jar), refused: refused, ignored: ignored}
				if err := tc.use(t.Context(), b.store(sessionOnly)); err != nil {
					t.Fatal(err)
				}
				want := slices.Clone(tc.want)
				for _, c := range tc.merged {
					if sessionOnly {
						c = inMemory(c)
					}
					want = append(want, c)
				}
				if !sameCookies(b.cookies, want) {
					t.Errorf("session only = %t: the jar has %d cookies and not the %d correct ones",
						sessionOnly, len(b.cookies), len(want))
				}
				if slices.Contains(b.commands, "clear") {
					t.Errorf("session only = %t: the call cleared the store", sessionOnly)
				}
			}
		})
	}
	t.Run("Should restore a checkpoint with each expiry", func(t *testing.T) {
		t.Parallel()
		for _, sessionOnly := range []bool{false, true} {
			b := &testBrowser{cookies: []Cookie{gamma}}
			if err := b.store(sessionOnly).Import(t.Context(), []Cookie{alpha, inMemory(beta)}); err != nil {
				t.Fatal(err)
			}
			if !sameCookies(b.cookies, []Cookie{alpha, inMemory(beta)}) {
				t.Errorf("session only = %t: the jar does not equal its checkpoint", sessionOnly)
			}
		}
	})
	t.Run("Should report a cookie that the browser keeps and then write nothing", func(t *testing.T) {
		t.Parallel()
		for _, page := range []bool{false, true} {
			b := &testBrowser{cookies: []Cookie{withPartition(ignored), beta}, ignored: ignored, locked: true}
			s := b.store(true)
			if !page {
				s.Delete = nil
			}
			if err := s.Merge(t.Context(), []Cookie{alphaNew}, []string{alphaSite}); err == nil {
				t.Errorf("page = %t: the deletion reported no error", page)
			}
			if !sameCookies(b.cookies, []Cookie{withPartition(ignored), beta}) {
				t.Errorf("page = %t: the call changed the jar after a failed deletion", page)
			}
		}
	})
	t.Run("Should send no command for a cookie with an invalid partition", func(t *testing.T) {
		t.Parallel()
		invalid := alphaNew
		invalid.PartitionKey = `{"topLevelSite":""}`
		b := &testBrowser{cookies: []Cookie{alpha}}
		if err := b.store(false).Merge(t.Context(), []Cookie{invalid}, []string{alphaSite}); err == nil {
			t.Error("the merge accepted the cookie")
		}
		if len(b.commands) != 0 {
			t.Errorf("the merge sent %d commands", len(b.commands))
		}
	})
}
