//go:build integration && !windows

package headless

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The archive fixture launches this test binary with Chromium's inherited descriptors.
func TestInstallerProcess(t *testing.T) {
	t.Run("Should exchange CDP messages over inherited pipes", func(t *testing.T) {
		t.Parallel()
		if !slices.Contains(os.Args, "--remote-debugging-pipe") {
			t.Skip("subprocess fixture")
		}
		in, out := os.NewFile(3, "cdp-in"), os.NewFile(4, "cdp-out")
		if in == nil || out == nil {
			t.Fatal("missing Chromium pipes")
		}
		t.Cleanup(func() {
			if err := errors.Join(in.Close(), out.Close()); err != nil {
				t.Errorf("close descriptors: %v", err)
			}
		})
		reader := bufio.NewReader(in)
		for {
			raw, err := reader.ReadBytes(0)
			if errors.Is(err, io.EOF) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var req command
			if err := json.Unmarshal(raw[:len(raw)-1], &req); err != nil {
				t.Fatal(err)
			}
			result := "{}"
			switch req.Method {
			case "Browser.getVersion":
				result = `{"product":"HeadlessChrome/158.0.8127.88",` +
					`"userAgent":"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) ` +
					`HeadlessChrome/158.0.0.0 Safari/537.36"}`
			case "Target.createBrowserContext":
				result = fmt.Sprintf(`{"browserContextId":"ctx-%d"}`, req.ID)
			case "Target.createTarget":
				result = fmt.Sprintf(`{"targetId":"target-%d"}`, req.ID)
				if _, err := fmt.Fprintf(
					out,
					`{"method":"Target.attachedToTarget","params":{"sessionId":"page-%d","targetInfo":{"type":"page","targetId":"target-%d"}}}`+"\x00",
					req.ID,
					req.ID,
				); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := fmt.Fprintf(
				out,
				`{"id":%d,"sessionId":%q,"result":%s}`+"\x00",
				req.ID,
				req.Session,
				result,
			); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestInstallerLaunch(t *testing.T) {
	t.Run("Should download and launch once per persistent profile and isolate private contexts", func(t *testing.T) {
		t.Parallel()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		wrapper := "#!/bin/sh\nexec '" + strings.ReplaceAll(
			exe,
			"'",
			"'\\''",
		) + "' -test.run=^TestInstallerProcess$ -- \"$@\"\n"
		i, count, _ := fixture(t, "chrome-headless-shell", []byte(wrapper), nil)
		pool := NewPool(Config{Installer: i, ProfileRoot: t.TempDir(), MaxBrowserProcesses: 1})
		t.Cleanup(func() {
			if err := pool.Close(); err != nil {
				t.Errorf("close pool: %v", err)
			}
		})
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		profile := Profile{ProfileID: "profile", WorkspaceID: "a", BrowserProfile: "default"}
		dir := pool.ProfileDir(profile)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		host, err := os.Hostname()
		if err != nil {
			t.Fatal(err)
		}
		lock := filepath.Join(dir, "SingletonLock")
		if err := os.Symlink(host+"-2147483647", lock); err != nil {
			t.Fatal(err)
		}
		if err := pool.ReconcileSingletonLocks(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("stale lock remains after boot", err)
		}
		open := func(profile Profile) *Driver {
			t.Helper()
			d, err := pool.Open(ctx, profile)
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		first, second := open(profile), open(profile)
		if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("stale lock remains", err)
		}
		if first.proc != second.proc || first.root == second.root || i.Status().State != "installed" {
			t.Fatal("profile reuse failed")
		}
		profile.WorkspaceID = "b"
		shared := open(profile)
		if shared.proc != first.proc || pool.ProfileDir(profile) != dir {
			t.Fatal("workspace split the profile")
		}
		if err := shared.Close(ctx); err != nil {
			t.Fatal(err)
		}
		profile.ProfileID = "other"
		if _, err := pool.Open(ctx, profile); !errors.Is(err, ErrProcessLimitReached) {
			t.Fatal(err)
		}
		profile.ProfileID = "profile"
		profile.Ephemeral = true
		a := open(profile)
		profile.WorkspaceID = "a"
		b := open(profile)
		if a.proc == first.proc || a.proc != b.proc || a.contextID == b.contextID || count.Load() != 1 {
			t.Fatal("private context sharing failed")
		}
		for _, d := range []*Driver{a, b, first, second} {
			if err := d.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(a.proc.temp); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("private process directory remains", err)
		}
		if err := pool.ReapIdle(time.Now().Add(6 * time.Minute)); err != nil || len(pool.processes) != 0 {
			t.Fatal("idle process remains", err)
		}
	})
}

func TestCachedChromium(t *testing.T) {
	t.Run("Should navigate a real page through a flattened pipe session", func(t *testing.T) {
		t.Parallel()
		installer := NewInstaller("", "")
		if installer.Status().State != "installed" {
			if os.Getenv("COMPOZY_GO_INTEGRATION_GROUP") == "other" {
				t.Fatal("CI did not provision Chromium")
			}
			t.Skip("requires the preinstalled Chrome for Testing archive")
		}
		// The disposable CI runner can restrict user namespaces. The page has no network resources.
		pool := NewPool(
			Config{
				Installer:      installer,
				ProfileRoot:    t.TempDir(),
				DisableSandbox: os.Getenv("GITHUB_ACTIONS") == "true",
			},
		)
		t.Cleanup(func() {
			if err := errors.Join(pool.Close(), installer.Close()); err != nil {
				t.Errorf("stop Chromium: %v", err)
			}
		})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		page, err := pool.Open(ctx, Profile{ProfileID: "test", WorkspaceID: "test", Ephemeral: true})
		if err != nil {
			t.Fatal(err)
		}
		events, err := page.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := page.Navigate(ctx, "", 1, "data:text/html,<title>fixture</title>"); err != nil {
			t.Fatal(err)
		}
		loaded := false
		for e := range events {
			if e.SessionID == "" && e.Method == "Page.loadEventFired" {
				loaded = true
				break
			}
		}
		if !loaded {
			t.Fatal("missing page load event")
		}
		var value struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if err := page.Call(
			ctx,
			"",
			1,
			"Runtime.evaluate",
			map[string]string{"expression": "document.title"},
			&value,
		); err != nil ||
			value.Result.Value != "fixture" {
			t.Fatal(value, err)
		}
		if err := page.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
}
