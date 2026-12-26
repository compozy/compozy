package chrome

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/importer/chrome/chrometest"
	"github.com/compozy/compozy/internal/macsec"
	"github.com/compozy/compozy/internal/macsec/macsectest"
)

const testProfile = "Default"

var (
	testNow    = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	testExpiry = testNow.Add(30 * 24 * time.Hour)
)

type fixture struct {
	*Reader
	folder   chrometest.Folder
	local    *localFolder
	keychain *macsectest.Backend
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	backend := macsectest.New()
	backend.AddForeign(chrometest.Item, []byte(chrometest.Phrase))
	backend.SetAnswer(func(macsec.Item) macsectest.Answer { return macsectest.AlwaysAllow })
	folder := chrometest.New(t)
	reader := New(Config{
		Browser:        GoogleChrome(),
		UserDataDir:    string(folder),
		PrivateDir:     filepath.Join(t.TempDir(), "private"),
		Keychain:       macsec.New(backend),
		FingerprintKey: func() ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil },
	})
	reader.now = func() time.Time { return testNow }
	local := &localFolder{userDataDir: string(folder), copyFile: copyStoreFile}
	reader.folder = local
	return &fixture{Reader: reader, folder: folder, local: local, keychain: backend}
}

// requireNoCopies checks that the private folder has no file of the store.
func (f *fixture) requireNoCopies(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(f.privateDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("read the private folder: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("the private folder has %d entries after the read, want 0", len(entries))
	}
}

func siteNames(sites []SiteCookies) []string {
	names := make([]string, len(sites))
	for i := range sites {
		names[i] = sites[i].Site
	}
	return names
}

func TestReaderCookies(t *testing.T) {
	t.Parallel()

	t.Run("Should return every live cookie of three sites with all fields", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(
			t,
			testProfile,
			chrometest.Cookie{
				Host: ".alpha.example", Name: "lax", Value: "one", Path: "/app", Expires: testExpiry,
				Secure: true, HTTPOnly: true, SameSite: 1,
			},
			chrometest.Cookie{Host: "www.alpha.example", Name: "session", Value: "two", SameSite: 2, Updated: testNow},
			chrometest.Cookie{
				Host: "beta.example", Name: "partitioned", Value: "three", Expires: testExpiry, Secure: true,
				TopFrameSite: "https://alpha.example", CrossSite: true,
			},
			chrometest.Cookie{
				Host:     "beta.example",
				Name:     "plain",
				Value:    "four",
				SameSite: -1,
				Plain:    true,
				Updated:  testNow,
			},
			chrometest.Cookie{Host: "gamma.example", Name: "no-access", Value: "five", SameSite: -1, EmptyKey: true},
			chrometest.Cookie{Host: "gamma.example", Name: "expired", Value: "six", Expires: testNow.Add(-time.Second)},
			chrometest.Cookie{Host: "delta.example", Name: "expired", Value: "seven", Expires: testNow},
		)

		got, err := f.Cookies(t.Context(), testProfile, nil, true)
		if err != nil {
			t.Fatalf("Cookies() error = %v", err)
		}
		for i := range got {
			if len(got[i].Fingerprint) == 0 {
				t.Errorf("site %d has no fingerprint", i)
			}
			got[i].Fingerprint = nil
		}
		want := []SiteCookies{
			{Site: "alpha.example", Cookies: []Cookie{
				{
					Name: "lax", Value: "one", Domain: ".alpha.example", Path: "/app", SameSite: "Lax",
					Expires: testExpiry, Secure: true, HTTPOnly: true,
				},
				{Name: "session", Value: "two", Domain: "www.alpha.example", Path: "/", SameSite: "Strict"},
			}},
			{Site: "beta.example", Cookies: []Cookie{
				{
					Name: "partitioned", Value: "three", Domain: "beta.example", Path: "/", SameSite: "None",
					Expires: testExpiry, Secure: true,
					Partition: &Partition{TopLevelSite: "https://alpha.example", HasCrossSiteAncestor: true},
				},
				{Name: "plain", Value: "four", Domain: "beta.example", Path: "/"},
			}},
			{Site: "gamma.example", Cookies: []Cookie{
				{Name: "no-access", Value: "five", Domain: "gamma.example", Path: "/"},
			}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Cookies() = %+v, want %+v", got, want)
		}
		if prompts := f.keychain.Prompts(); prompts != 1 {
			t.Errorf("prompts = %d, want 1", prompts)
		}
		f.requireNoCopies(t)
	})

	t.Run("Should return only the requested sites and read no key for plain values", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile,
			chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"},
			chrometest.Cookie{Host: "beta.example", Name: "b", Value: "two", Plain: true},
		)
		got, err := f.Cookies(t.Context(), testProfile, []string{"beta.example", "absent.example"}, true)
		if err != nil {
			t.Fatalf("Cookies() error = %v", err)
		}
		if names := siteNames(got); !slices.Equal(names, []string{"beta.example"}) {
			t.Fatalf("sites = %v, want only beta.example", names)
		}
		if reads := f.keychain.Reads(); reads != 0 {
			t.Errorf("key reads = %d, want 0", reads)
		}
	})

	t.Run("Should open the store of Dia only with the key of Dia", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		f.keychainItem = Dia().item
		if got, err := f.Cookies(t.Context(), testProfile, nil, true); !errors.Is(err, ErrFormatUnknown) || got != nil {
			t.Fatalf("Cookies() without the key of Dia = %d sites, %v, want %v", len(got), err, ErrFormatUnknown)
		}
		f.keychain.AddForeign(macsec.Item{Service: "Dia Safe Storage", Account: "Dia"}, []byte(chrometest.Phrase))
		f.keychain.Remove(chrometest.Item)
		if got, err := f.Cookies(t.Context(), testProfile, nil, true); err != nil || len(got) != 1 {
			t.Fatalf("Cookies() = %d sites, %v, want 1", len(got), err)
		}
	})

	t.Run("Should leave out a value that belongs to a different host", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile,
			chrometest.Cookie{Host: "alpha.example", Name: "good", Value: "one"},
			chrometest.Cookie{
				Host: "beta.example", Name: "moved", Raw: chrometest.Encrypt(t, "alpha.example", "two", false),
			},
		)
		got, err := f.Cookies(t.Context(), testProfile, nil, true)
		if err != nil {
			t.Fatalf("Cookies() error = %v", err)
		}
		if names := siteNames(got); !slices.Equal(names, []string{"alpha.example"}) {
			t.Fatalf("sites = %v, want only alpha.example", names)
		}
	})
}

func TestReaderFormat(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *fixture)
	}{
		{"Should refuse an unknown value version", func(t *testing.T, f *fixture) {
			t.Helper()
			raw := chrometest.Encrypt(t, "beta.example", "two", false)
			copy(raw, "v11")
			f.folder.WriteCookies(t, testProfile,
				chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"},
				chrometest.Cookie{Host: "beta.example", Name: "b", Raw: raw},
			)
		}},
		{"Should refuse a newer store schema", func(t *testing.T, f *fixture) {
			t.Helper()
			f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
			chrometest.Exec(t, f.folder.Open(t, testProfile),
				"UPDATE meta SET value = ? WHERE key = 'version'", chrometest.Schema+1)
		}},
		{"Should refuse a file that is not a database", func(t *testing.T, f *fixture) {
			t.Helper()
			path := filepath.Join(string(f.folder), testProfile, "Cookies")
			if err := os.WriteFile(path, bytes.Repeat([]byte("not a database "), 512), 0o600); err != nil {
				t.Fatalf("write the store: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tc.prepare(t, f)
			got, err := f.Cookies(t.Context(), testProfile, nil, true)
			if !errors.Is(err, ErrFormatUnknown) || len(got) != 0 {
				t.Fatalf("Cookies() = %d sites, error %v, want %v and no cookies", len(got), err, ErrFormatUnknown)
			}
			if reads := f.keychain.Reads(); reads != 0 {
				t.Errorf("key reads = %d, want 0 before the format is known", reads)
			}
			f.requireNoCopies(t)
		})
	}

	t.Run("Should refuse a store that a different key sealed", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		f.keychain.AddForeign(chrometest.Item, []byte("a different synthetic key"))
		if _, err := f.Cookies(t.Context(), testProfile, nil, true); !errors.Is(err, ErrFormatUnknown) {
			t.Fatalf("Cookies() error = %v, want %v", err, ErrFormatUnknown)
		}
	})
}

func TestReaderCopy(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// journal is the SQLite journal mode of the writer.
		journal string
		moved   bool
	}{
		{name: "Should read a store in a write transaction with a rollback journal", journal: "DELETE"},
		{name: "Should read a store in a write transaction with a write-ahead log", journal: "WAL"},
		{name: "Should read a store that Chrome moved to the network folder", journal: "DELETE", moved: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			storePath := testProfile
			if tc.moved {
				storePath = filepath.Join(testProfile, "Network")
				dir := filepath.Join(string(f.folder), storePath)
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatalf("create the network folder: %v", err)
				}
				if err := os.WriteFile(filepath.Join(dir, "NetworkDataMigrated"), nil, 0o600); err != nil {
					t.Fatalf("write the marker: %v", err)
				}
			}
			writer := f.folder.Open(t, storePath)
			var mode string
			if err := writer.QueryRowContext(t.Context(), "PRAGMA journal_mode="+tc.journal).Scan(&mode); err != nil {
				t.Fatalf("set the journal mode: %v", err)
			}
			// A full cache makes SQLite write pages before the commit.
			chrometest.Exec(t, writer, "PRAGMA cache_size=1")
			chrometest.Put(t, writer, &chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "committed"})
			transaction, err := writer.BeginTx(t.Context(), nil)
			if err != nil {
				t.Fatalf("begin the transaction: %v", err)
			}
			for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
				value := string(bytes.Repeat([]byte(name), 3000))
				chrometest.Put(t, transaction, &chrometest.Cookie{Host: "alpha.example", Name: name, Value: value})
			}
			before := readFolder(t, string(f.folder))

			got, err := f.Cookies(t.Context(), testProfile, nil, true)
			if err != nil {
				t.Fatalf("Cookies() error = %v", err)
			}
			if after := readFolder(t, string(f.folder)); !reflect.DeepEqual(before, after) {
				t.Error("the read changed the bytes or the times of the Chrome folder")
			}
			if err := transaction.Rollback(); err != nil {
				t.Fatalf("roll back the writer: %v", err)
			}
			if len(got) != 1 || len(got[0].Cookies) != 1 || got[0].Cookies[0].Value != "committed" {
				t.Fatalf("Cookies() returned %d sites, want only the committed cookie", len(got))
			}
			f.requireNoCopies(t)
		})
	}

	t.Run("Should copy again when the store changes during the copy", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "old"})
		changed := false
		f.local.copyFile = func(target, source string) error {
			if err := copyStoreFile(target, source); err != nil {
				return err
			}
			if !changed {
				changed = true
				f.folder.WriteCookies(t, testProfile,
					chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "new"},
					chrometest.Cookie{Host: "beta.example", Name: "b", Value: "new"},
				)
				touch(t, filepath.Join(string(f.folder), testProfile, "Cookies"), testNow)
			}
			return nil
		}
		got, err := f.Cookies(t.Context(), testProfile, nil, true)
		if err != nil {
			t.Fatalf("Cookies() error = %v", err)
		}
		if len(got) != 2 || got[0].Cookies[0].Value != "new" {
			t.Fatalf("Cookies() returned %d sites, want the two new ones", len(got))
		}
	})
}

// fileState has the parts of a file that a read must not change.
type fileState struct {
	data     []byte
	modified time.Time
}

func readFolder(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	states := make(map[string]fileState)
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		state := fileState{modified: info.ModTime()}
		if !entry.IsDir() {
			if state.data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		states[path] = state
		return nil
	}); err != nil {
		t.Fatalf("read the Chrome folder: %v", err)
	}
	return states
}

func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatalf("set the file time: %v", err)
	}
}

func TestReaderProfiles(t *testing.T) {
	t.Parallel()

	t.Run("Should list profile names with the last used profile first", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		names := map[string]string{"Default": "Home", "Profile 1": "Work"}
		f.folder.WriteProfiles(t, "Profile 1", names, "Default", "Profile 1")
		got, err := f.Profiles(t.Context())
		if err != nil {
			t.Fatalf("Profiles() error = %v", err)
		}
		want := []Profile{{ID: "Profile 1", Name: "Work", LastUsed: true}, {ID: "Default", Name: "Home"}}
		if !slices.Equal(got, want) {
			t.Fatalf("Profiles() = %+v, want %+v", got, want)
		}
	})

	t.Run("Should list the profiles of Dia in the order that Dia shows", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.ownOrder = Dia().ownOrder
		names := map[string]string{"Default": "Work", "Profile 1": "Added", "Profile 2": "Home", "Profile 10": "Client"}
		f.folder.WriteProfiles(t, "Profile 10", names, "Default", "Profile 2", "Profile 10")
		got, err := f.Profiles(t.Context())
		if err != nil {
			t.Fatalf("Profiles() error = %v", err)
		}
		want := []Profile{
			{ID: "Default", Name: "Work"},
			{ID: "Profile 2", Name: "Home"},
			{ID: "Profile 10", Name: "Client", LastUsed: true},
			{ID: "Profile 1", Name: "Added"},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Profiles() = %+v, want %+v", got, want)
		}
	})

	t.Run("Should reject a profile ID that is not a folder name", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		for _, id := range []string{"", ".", "..", "../Default", "Default/Network", `a\b`, "a\x00b"} {
			if _, err := f.Sites(t.Context(), id); !errors.Is(err, ErrInvalidProfile) {
				t.Errorf("Sites(%q) error = %v, want %v", id, err, ErrInvalidProfile)
			}
		}
	})

	t.Run("Should report a missing profile and a missing Chrome folder", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		if _, err := f.Sites(t.Context(), "Profile 9"); !errors.Is(err, ErrSourceMissing) {
			t.Errorf("Sites() error = %v, want %v", err, ErrSourceMissing)
		}
		f.local.userDataDir = filepath.Join(string(f.folder), "absent")
		if _, err := f.Profiles(t.Context()); !errors.Is(err, ErrSourceMissing) {
			t.Errorf("Profiles() error = %v, want %v", err, ErrSourceMissing)
		}
	})
}

func TestReaderErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		interactive bool
		prepare     func(*macsectest.Backend)
		want        error
		prompts     int
	}{
		{
			name: "Should report a denied key", interactive: true, want: ErrKeychainDenied, prompts: 1,
			prepare: func(b *macsectest.Backend) {
				b.SetAnswer(func(macsec.Item) macsectest.Answer { return macsectest.Deny })
			},
		},
		{
			name: "Should report a locked keychain with no prompt", interactive: true, want: ErrKeychainDenied,
			prepare: func(b *macsectest.Backend) { b.SetLocked(true) },
		},
		{
			name: "Should ask for a prompt when a silent read has no access", want: ErrPromptRequired,
			prepare: func(*macsectest.Backend) {},
		},
		{
			name: "Should report an unknown format when Chrome has no key", interactive: true, want: ErrFormatUnknown,
			prepare: func(b *macsectest.Backend) { b.Remove(chrometest.Item) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
			tc.prepare(f.keychain)
			got, err := f.Cookies(t.Context(), testProfile, nil, tc.interactive)
			if !errors.Is(err, tc.want) || len(got) != 0 {
				t.Fatalf("Cookies() = %d sites, error %v, want %v and no cookies", len(got), err, tc.want)
			}
			if prompts := f.keychain.Prompts(); prompts != tc.prompts {
				t.Errorf("prompts = %d, want %d", prompts, tc.prompts)
			}
			f.requireNoCopies(t)
		})
	}

	t.Run("Should report a store that the system denies", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		f.local.copyFile = func(_, source string) error {
			return fileError("open a store file", &fs.PathError{Op: "open", Path: source, Err: fs.ErrPermission})
		}
		_, err := f.Cookies(t.Context(), testProfile, nil, true)
		if !errors.Is(err, ErrFileAccess) {
			t.Fatalf("Cookies() error = %v, want %v", err, ErrFileAccess)
		}
		if bytes.Contains([]byte(err.Error()), []byte(testProfile)) {
			t.Error("the error text contains the Chrome profile")
		}
		if reads := f.keychain.Reads(); reads != 0 {
			t.Errorf("key reads = %d, want 0", reads)
		}
		f.requireNoCopies(t)
	})

	for _, tc := range []struct {
		name    string
		cookies []chrometest.Cookie
		noStore bool
	}{
		{name: "Should report a profile with no cookie store", noStore: true},
		{name: "Should report an empty store"},
		{
			name:    "Should report a store with only expired cookies",
			cookies: []chrometest.Cookie{{Host: "alpha.example", Name: "a", Value: "one", Expires: testNow}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if !tc.noStore {
				f.folder.WriteCookies(t, testProfile, tc.cookies...)
			}
			if _, err := f.Sites(t.Context(), testProfile); !errors.Is(err, ErrEmpty) {
				t.Errorf("Sites() error = %v, want %v", err, ErrEmpty)
			}
			if _, err := f.Cookies(t.Context(), testProfile, nil, true); !errors.Is(err, ErrEmpty) {
				t.Errorf("Cookies() error = %v, want %v", err, ErrEmpty)
			}
			if prompts := f.keychain.Prompts(); prompts != 0 {
				t.Errorf("prompts = %d, want 0", prompts)
			}
		})
	}
}

// refusedFolder fails each read with one error.
type refusedFolder struct{ err error }

func (r refusedFolder) LocalState(context.Context) ([]byte, []string, error) {
	return nil, nil, r.err
}

func (r refusedFolder) StoreVersion(context.Context, string) (string, error) { return "", r.err }

func (r refusedFolder) CopyStore(context.Context, string, string) (string, error) { return "", r.err }

func TestReaderSharedFolder(t *testing.T) {
	t.Parallel()

	t.Run("Should read through the app if the system denies the folder to the daemon", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		f.folder.WriteProfiles(t, testProfile, map[string]string{testProfile: "Work"})
		f.Reader.folder = sharedFolder{own: refusedFolder{ErrFileAccess}, app: f.local}
		if profiles, err := f.Profiles(t.Context()); err != nil || len(profiles) != 1 {
			t.Errorf("Profiles() = %d profiles, error %v, want 1 profile", len(profiles), err)
		}
		if _, changed, err := f.Changed(t.Context(), testProfile, State{}); err != nil || len(changed) != 1 {
			t.Errorf("Changed() = %d sites, error %v, want 1 site", len(changed), err)
		}
		if got, err := f.Cookies(t.Context(), testProfile, nil, true); err != nil || len(got) != 1 {
			t.Errorf("Cookies() = %d sites, error %v, want 1 site", len(got), err)
		}
		f.requireNoCopies(t)
	})

	t.Run("Should read only the copy of the app after a denial during the first copy", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		own := &localFolder{userDataDir: string(f.folder), copyFile: func(target, source string) error {
			if err := os.WriteFile(target, []byte("partial"), 0o600); err != nil {
				return err
			}
			if strings.HasSuffix(source, "-wal") {
				return fileError("copy a store file", fs.ErrPermission)
			}
			return nil
		}}
		f.Reader.folder = sharedFolder{own: own, app: f.local}
		if got, err := f.Cookies(t.Context(), testProfile, nil, true); err != nil || len(got) != 1 {
			t.Errorf("Cookies() = %d sites, error %v, want 1 site", len(got), err)
		}
		f.requireNoCopies(t)
	})

	t.Run("Should ask the app if the system denies only the list of the profile folders", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" || os.Getuid() == 0 {
			t.Skip("the file mode does not limit this user")
		}
		f := newFixture(t)
		f.folder.WriteProfiles(t, testProfile, map[string]string{testProfile: "Work"})
		if err := os.Chmod(string(f.folder), 0o300); err != nil {
			t.Fatalf("deny the list: %v", err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(string(f.folder), 0o700); err != nil {
				t.Errorf("allow the list: %v", err)
			}
		})
		f.Reader.folder = sharedFolder{own: f.local, app: refusedFolder{ErrAppRequired}}
		if _, err := f.Profiles(t.Context()); !errors.Is(err, ErrAppRequired) {
			t.Errorf("Profiles() error = %v, want %v", err, ErrAppRequired)
		}
	})

	for _, tc := range []struct {
		name     string
		own, app error
		want     error
	}{
		{"Should report the denial of the app", ErrFileAccess, ErrFileAccess, ErrFileAccess},
		{"Should report that the app is not open", ErrFileAccess, ErrAppRequired, ErrAppRequired},
		{"Should not ask the app for a missing folder", ErrSourceMissing, ErrAppRequired, ErrSourceMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Reader.folder = sharedFolder{own: refusedFolder{tc.own}, app: refusedFolder{tc.app}}
			_, profilesErr := f.Profiles(t.Context())
			_, _, changedErr := f.Changed(t.Context(), testProfile, State{})
			_, cookiesErr := f.Cookies(t.Context(), testProfile, nil, true)
			for _, err := range []error{profilesErr, changedErr, cookiesErr} {
				if !errors.Is(err, tc.want) {
					t.Errorf("error = %v, want %v", err, tc.want)
				}
			}
		})
	}
}

func TestReaderChanged(t *testing.T) {
	t.Parallel()

	t.Run("Should report only a changed site and never read the key", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		store := filepath.Join(string(f.folder), testProfile, "Cookies")
		alpha := chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one", Expires: testExpiry}
		beta := chrometest.Cookie{Host: "beta.example", Name: "b", Value: "two", Expires: testExpiry}
		f.folder.WriteCookies(t, testProfile, alpha, beta)
		copies := 0
		f.local.copyFile = func(target, source string) error {
			copies++
			return copyStoreFile(target, source)
		}
		check := func(step string, prev State, wantScan bool, want ...string) State {
			t.Helper()
			copies = 0
			next, changed, err := f.Changed(t.Context(), testProfile, prev)
			if err != nil {
				t.Fatalf("%s: Changed() error = %v", step, err)
			}
			if !slices.Equal(changed, want) {
				t.Fatalf("%s: changed sites = %v, want %v", step, changed, want)
			}
			if scanned := copies > 0; scanned != wantScan {
				t.Fatalf("%s: scan = %t, want %t", step, scanned, wantScan)
			}
			return next
		}

		state := check("first scan", State{}, true, "alpha.example", "beta.example")
		state = check("unchanged file", state, false)

		db := f.folder.Open(t, testProfile)
		chrometest.Exec(t, db, "UPDATE cookies SET last_access_utc = 1, last_update_utc = 1")
		touch(t, store, testNow.Add(time.Second))
		state = check("new access time", state, true)

		beta.Value = "three"
		chrometest.Put(t, db, &beta)
		touch(t, store, testNow.Add(2*time.Second))
		state = check("one changed site", state, true, "beta.example")

		chrometest.Exec(t, db, "DELETE FROM cookies WHERE host_key = 'alpha.example'")
		touch(t, store, testNow.Add(3*time.Second))
		check("one deleted site", state, true)

		// After a restart the caller has the stored fingerprints and no version.
		check("restart", State{Sites: state.Sites}, true)

		if reads := f.keychain.Reads(); reads != 0 {
			t.Errorf("key reads = %d, want 0", reads)
		}
	})

	t.Run("Should return the fingerprint that the next scan compares", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.folder.WriteCookies(t, testProfile, chrometest.Cookie{Host: "alpha.example", Name: "a", Value: "one"})
		sites, err := f.Cookies(t.Context(), testProfile, nil, true)
		if err != nil {
			t.Fatalf("Cookies() error = %v", err)
		}
		prev := State{Sites: map[string][]byte{sites[0].Site: sites[0].Fingerprint}}
		if _, changed, err := f.Changed(t.Context(), testProfile, prev); err != nil || len(changed) != 0 {
			t.Fatalf("Changed() = %v, error %v, want no change", changed, err)
		}
	})
}
