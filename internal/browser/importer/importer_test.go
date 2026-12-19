package importer

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type exportFixture struct {
	sources  []Source
	entries  []Entry
	selected []Entry
	err      error
}

func (f *exportFixture) ListSources(context.Context) ([]Source, error) { return f.sources, nil }
func (f *exportFixture) Entries(context.Context, string, string) ([]Entry, error) {
	return f.entries, f.err
}
func (f *exportFixture) AcceptSelection(_ context.Context, _ Destination, entries []Entry) error {
	f.selected = slices.Clone(entries)
	return nil
}

func importFixture() (*CookieImporter, *exportFixture, Authority, Selection) {
	f := &exportFixture{
		sources: []Source{{ID: "chrome", Status: Ready, Profiles: []SourceProfile{{ID: "Default"}}}},
		entries: []Entry{
			{ID: "a", Host: ".Example.org"},
			{ID: "b", Host: "other.example.org"},
			{ID: "c", Host: "example.org.evil"},
		},
	}
	auth := Authority{OperatorID: "op", Operator: true}
	selection := Selection{Source: "chrome", SourceProfile: "Default", HostFilter: "example.org",
		Destination: Destination{ComputerID: "local", ProfileID: "p", WorkspaceID: "ws", BrowserProfile: "default"}}
	return New(f, f, func() bool { return true }), f, auth, selection
}

func TestCookieImporter(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an import without a sink before consuming consent", func(t *testing.T) {
		t.Parallel()
		_, reader, auth, selection := importFixture()
		c := New(reader, nil, func() bool { return true })
		if _, err := c.Import(t.Context(), auth, selection, "missing"); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Import error = %v, want %v", err, ErrUnavailable)
		}
	})
	for _, tc := range []struct {
		name  string
		alter func(*Authority, *Selection)
		want  error
	}{
		{"agent", func(a *Authority, _ *Selection) { a.Operator = false }, ErrOperatorOnly},
		{"non-admin remote", func(a *Authority, _ *Selection) { a.Remote = true }, ErrAdminRequired},
		{"incognito", func(_ *Authority, s *Selection) { s.Destination.BrowserProfile = "incognito" }, ErrIncognito},
		{"path traversal", func(_ *Authority, s *Selection) { s.SourceProfile = "../Default" }, ErrInvalidSource},
		{"unlisted source", func(_ *Authority, s *Selection) { s.Source = "other" }, ErrInvalidSource},
		{"unlisted profile", func(_ *Authority, s *Selection) { s.SourceProfile = "Guest" }, ErrInvalidSource},
		{"wildcard filter", func(_ *Authority, s *Selection) { s.HostFilter = "*.example.org" }, ErrInvalidFilter},
	} {
		t.Run("Should reject "+tc.name+" before consent [UT-049]", func(t *testing.T) {
			t.Parallel()
			c, _, a, s := importFixture()
			tc.alter(&a, &s)
			if id, _, err := c.Consent(t.Context(), a, s); !errors.Is(err, tc.want) || id != "" {
				t.Fatalf("consent error = %v, want %v", err, tc.want)
			}
		})
	}
	for name, substitute := range map[string]func(*Authority, *Selection){
		"operator":                    func(a *Authority, _ *Selection) { a.OperatorID = "other" },
		"source":                      func(_ *Authority, s *Selection) { s.Source = "safari" },
		"source profile":              func(_ *Authority, s *Selection) { s.SourceProfile = "Profile 2" },
		"host filter":                 func(_ *Authority, s *Selection) { s.HostFilter = "" },
		"computer":                    func(_ *Authority, s *Selection) { s.Destination.ComputerID = "remote" },
		"profile":                     func(_ *Authority, s *Selection) { s.Destination.ProfileID = "other" },
		"workspace":                   func(_ *Authority, s *Selection) { s.Destination.WorkspaceID = "other" },
		"destination browser profile": func(_ *Authority, s *Selection) { s.Destination.BrowserProfile = "other" },
	} {
		t.Run("Should bind consent to the confirmed "+name, func(t *testing.T) {
			t.Parallel()
			c, f, a, s := importFixture()
			id, _, err := c.Consent(t.Context(), a, s)
			if err != nil {
				t.Fatal(err)
			}
			substitute(&a, &s)
			if _, err := c.Import(t.Context(), a, s, id); !errors.Is(err, ErrInvalidConsent) || len(f.selected) != 0 {
				t.Fatalf("substitution error = %v", err)
			}
		})
	}
	t.Run("Should consume consent once under concurrent use and select only the exact host", func(t *testing.T) {
		t.Parallel()
		c, f, a, s := importFixture()
		id, _, err := c.Consent(t.Context(), a, s)
		if err != nil {
			t.Fatal(err)
		}
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				got, err := c.Import(t.Context(), a, s, id)
				if err == nil && (got.ImportedCount != 1 || got.SkippedCount != 2) {
					t.Errorf("selection = %+v", got)
				}
				results <- err
			})
		}
		wg.Wait()
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		if first != nil || !errors.Is(second, ErrInvalidConsent) || !slices.Equal(f.selected, f.entries[:1]) {
			t.Fatalf("errors = %v, %v, selected = %v", first, second, f.selected)
		}
	})
	t.Run("Should expire consent at exactly sixty seconds", func(t *testing.T) {
		t.Parallel()
		c, _, a, s := importFixture()
		now := time.Unix(0, 0)
		c.now = func() time.Time { return now }
		id, expires, err := c.Consent(t.Context(), a, s)
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(60 * time.Second)
		if !expires.Equal(now) {
			t.Fatalf("consent expiration = %v, want %v", expires, now)
		}
		if _, err := c.Import(t.Context(), a, s, id); !errors.Is(err, ErrInvalidConsent) {
			t.Fatalf("expiration error = %v", err)
		}
	})
	for _, tc := range []struct {
		status Status
		want   ErrorCode
	}{
		{BrowserRunning, ErrRunning}, {NeedsFullDiskAccess, ErrFullDiskAccess}, {UnsupportedPlatform, ErrUnsupported},
		{NotInstalled, ErrInvalidSource}, {Ready, ErrKeychainDenied},
	} {
		t.Run("Should recheck the live source and report "+string(tc.want), func(t *testing.T) {
			t.Parallel()
			c, f, a, s := importFixture()
			id, _, err := c.Consent(t.Context(), a, s)
			if err != nil {
				t.Fatal(err)
			}
			f.sources[0].Status = tc.status
			f.err = ErrKeychainDenied
			if _, err := c.Import(t.Context(), a, s, id); !errors.Is(err, tc.want) || len(f.selected) != 0 {
				t.Fatalf("live source error = %v", err)
			}
		})
	}
	t.Run("Should recheck the operator setting after consent", func(t *testing.T) {
		t.Parallel()
		c, f, a, s := importFixture()
		id, _, err := c.Consent(t.Context(), a, s)
		if err != nil {
			t.Fatal(err)
		}
		c.enabled = func() bool { return false }
		if _, err := c.Import(t.Context(), a, s, id); !errors.Is(err, ErrDisabled) || len(f.selected) != 0 {
			t.Fatalf("setting error = %v", err)
		}
	})
}
