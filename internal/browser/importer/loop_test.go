package importer

import (
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/macsec/macsectest"
	"github.com/compozy/compozy/internal/testutil"
)

const loopWait = 10 * time.Second

// newLoopHome has an active sync of two sites, and one check already ran.
func newLoopHome(t *testing.T) *testHome {
	t.Helper()
	h := newTestHome(t, macsectest.AlwaysAllow)
	h.source.put("alpha.example", "one")
	h.source.put("beta.example", "one")
	h.importAll(t)
	h.tick(t)
	return h
}

// loopSites returns the sites of each change that the sync applied.
func (h *testHome) loopSites() [][]string {
	var changes [][]string
	for _, change := range h.jars.changes() {
		if change.Kind != browser.LoginChangeSync {
			continue
		}
		sites := make([]string, len(change.Set))
		for i := range change.Set {
			sites[i] = change.Set[i].Site
		}
		changes = append(changes, sites)
	}
	return changes
}

func (h *testHome) requireLoopSites(t *testing.T, want ...[]string) {
	t.Helper()
	if got := h.loopSites(); !reflect.DeepEqual(got, want) {
		t.Fatalf("sites of the sync = %v, want %v", got, want)
	}
}

// requireStored compares the record of a site in each destination with a value of the source.
func (h *testHome) requireStored(t *testing.T, site, value string) {
	t.Helper()
	for _, target := range destinationProfiles() {
		rows, err := h.logins.Logins(t.Context(), testProfile, target)
		if err != nil {
			t.Fatal(err)
		}
		var prints []string
		for _, record := range rows.Records {
			if record.Site == site {
				prints = append(prints, string(record.Fingerprint))
			}
		}
		if want := []string{site + "=" + value + ";"}; !reflect.DeepEqual(prints, want) {
			t.Errorf("records of %s in %s = %q, want %q", site, target, prints, want)
		}
	}
}

func TestSyncLoop(t *testing.T) {
	t.Parallel()

	t.Run("Should copy only a changed site to both destinations [IT-005]", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		h.source.put("alpha.example", "two")
		h.tick(t)
		h.tick(t)
		h.requireLoopSites(t, []string{"alpha.example"})
		h.requireStored(t, "alpha.example", "two")
		h.requireStored(t, "beta.example", "one")
	})

	t.Run("Should keep the logins that the source deleted [IT-005]", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		h.source.mu.Lock()
		delete(h.source.cookies[testSourceID], "alpha.example")
		h.source.version++
		h.source.mu.Unlock()
		h.tick(t)
		h.requireLoopSites(t)
		h.requireStored(t, "alpha.example", "one")
		if row := h.row(t); row.State != browserdata.LoginImportActive {
			t.Errorf("state = %s, want active", row.State)
		}
	})

	t.Run("Should copy at the start a change from the time without a daemon [US-005.AC-3]", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		h.stop(t, h.service)
		h.source.put("beta.example", "two")
		h.start(t)
		h.service.StartSync()
		testutil.Eventually(t, "the first check of the sync", loopWait, func() bool { return len(h.loopSites()) > 0 })
		h.requireLoopSites(t, []string{"beta.example"})
		h.requireStored(t, "beta.example", "two")
	})

	t.Run("Should do nothing while an operator action has the turn", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		release, err := h.service.hold(testProfile)
		if err != nil {
			t.Fatal(err)
		}
		h.source.put("alpha.example", "two")
		reads := h.keychain.Reads()
		h.tick(t)
		h.requireLoopSites(t)
		if got := h.keychain.Reads(); got != reads {
			t.Errorf("the check made %d key reads, want none", got-reads)
		}
		release()
		h.tick(t)
		h.requireLoopSites(t, []string{"alpha.example"})
	})

	t.Run("Should write nothing after the operator turns the sync off during a key read [IT-005]", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		h.source.put("alpha.example", "two")
		reading, finish := make(chan struct{}, 1), make(chan struct{})
		release := sync.OnceFunc(func() { close(finish) })
		t.Cleanup(release)
		h.source.mu.Lock()
		h.source.reading = func() {
			reading <- struct{}{}
			<-finish
		}
		h.source.mu.Unlock()
		checked := make(chan struct{})
		go func() {
			defer close(checked)
			h.tick(t)
		}()
		testutil.Receive(t, "the key read of the sync", loopWait, reading)
		status, err := h.service.Update(t.Context(), testOperator, LoginImportUpdate{KeepInSync: new(false)})
		if err != nil || status.State != StateImported {
			t.Fatalf("Update() = %+v, %v, want an import without a sync", status, err)
		}
		release()
		testutil.Receive(t, "the end of the check", loopWait, checked)
		h.requireLoopSites(t)
		h.requireStored(t, "alpha.example", "one")
	})
}

func TestSyncLoopPause(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		lose   func(*testHome)
		reason browserdata.LoginPausedReason
	}{
		{
			"Should pause one time when macOS needs an answer for the key [UT-010]",
			func(h *testHome) { h.keychain.Revoke(testChromeKey) },
			browserdata.LoginPausedKeyAccess,
		},
		{
			"Should pause when the source profile is gone [UT-010]",
			func(h *testHome) {
				h.source.mu.Lock()
				defer h.source.mu.Unlock()
				h.source.profiles = nil
			},
			browserdata.LoginPausedSourceMissing,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newLoopHome(t)
			prompts := h.keychain.Prompts()
			tc.lose(h)
			h.source.put("alpha.example", "two")
			h.tick(t)
			row := h.row(t)
			if row.State != browserdata.LoginImportPaused || row.PausedReason != tc.reason {
				t.Fatalf("import = %s %q, want paused %q", row.State, row.PausedReason, tc.reason)
			}
			reads := h.keychain.Reads()
			h.source.put("alpha.example", "three")
			h.tick(t)
			if got := h.keychain.Reads(); got != reads {
				t.Errorf("the next check made %d key reads, want none", got-reads)
			}
			if got := h.keychain.Prompts(); got != prompts {
				t.Errorf("the sync opened %d macOS prompts, want none", got-prompts)
			}
			h.requireLoopSites(t)
			h.requireStored(t, "alpha.example", "one")
		})
	}

	t.Run("Should wait for a locked keychain and log it one time", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		for i, value := range []string{"two", "three"} {
			h.keychain.SetLocked(true)
			h.source.put("alpha.example", value)
			h.tick(t)
			h.tick(t)
			if row := h.row(t); row.State != browserdata.LoginImportActive {
				t.Fatalf("state = %s, want active", row.State)
			}
			if got := strings.Count(h.log.String(), "The browser login sync will try again."); got != i+1 {
				t.Errorf("the log has %d lines after lock %d, want one for each lock", got, i+1)
			}
			h.keychain.SetLocked(false)
			h.tick(t)
			h.requireStored(t, "alpha.example", value)
		}
	})

	t.Run("Should wait for the desktop app and copy the change after it connects", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		h.source.put("alpha.example", "two")
		h.source.setFailure(ErrAppRequired)
		h.tick(t)
		if row := h.row(t); row.State != browserdata.LoginImportActive {
			t.Fatalf("state = %s %q, want active", row.State, row.PausedReason)
		}
		h.source.setFailure(nil)
		h.tick(t)
		h.requireStored(t, "alpha.example", "two")
	})

	t.Run("Should continue after an unlock when the record key was locked at the start", func(t *testing.T) {
		t.Parallel()
		h := newLoopHome(t)
		h.stop(t, h.service)
		h.keychain.SetLocked(true)
		h.key.set(browser.LoginKeyLocked)
		h.source.put("alpha.example", "two")
		h.start(t)
		h.tick(t)
		h.requireLoopSites(t)
		h.keychain.SetLocked(false)
		h.tick(t)
		h.requireLoopSites(t, []string{"alpha.example"})
	})
}
