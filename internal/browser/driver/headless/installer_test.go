package headless

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(
	t *testing.T,
	name string,
	content []byte,
	wait <-chan struct{},
) (*Installer, *atomic.Int32, <-chan struct{}) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: "chrome-headless-shell-linux64/" + name}
	h.SetMode(0700)
	f, err := w.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(content); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	requests := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(started)
		}
		if wait != nil {
			select {
			case <-wait:
			case <-r.Context().Done():
				return
			}
		}
		w.(http.Flusher).Flush()
		if _, err := w.Write(buf.Bytes()); err != nil {
			t.Errorf("serve archive: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	i := NewInstaller(t.TempDir(), "")
	i.archive = archive{"linux64", int64(buf.Len()), fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))}
	i.url = server.URL
	t.Cleanup(func() {
		if err := i.Close(); err != nil {
			t.Errorf("close installer: %v", err)
		}
	})
	return i, requests, started
}

func TestInstaller(t *testing.T) {
	t.Run("Should share one download and publish only the verified executable", func(t *testing.T) {
		t.Parallel()
		gate := make(chan struct{})
		i, count, started := fixture(t, "chrome-headless-shell", []byte("fixture"), gate)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if i.Status().State != "idle" {
			t.Fatal(i.Status())
		}
		results := make(chan error, 4)
		for range 4 {
			go func() { _, err := i.Ensure(ctx); results <- err }()
		}
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if i.Status().State != "installing" {
			t.Fatal(i.Status())
		}
		path, err := i.path()
		if err != nil || executable(path) {
			t.Fatalf("published early: %s %v", path, err)
		}
		close(gate)
		for range 4 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		cached, err := i.Ensure(ctx)
		if err != nil || cached != path || count.Load() != 1 || !executable(path) {
			t.Fatal(cached, err, count.Load())
		}
		if status := i.Status(); status.State != "installed" || status.BytesDownloaded != i.archive.size {
			t.Fatal(status)
		}
	})
	t.Run("Should continue one installation after the first caller stops waiting", func(t *testing.T) {
		t.Parallel()
		gate := make(chan struct{})
		i, count, started := fixture(t, "chrome-headless-shell", []byte("fixture"), gate)
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		result := make(chan error, 1)
		go func() { _, err := i.Ensure(ctx); result <- err }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("download did not start")
		}
		cancel(ErrEngineInstalling)
		if err := <-result; !errors.Is(err, ErrEngineInstalling) || i.Status().State != "installing" {
			t.Fatal(err, i.Status())
		}
		close(gate)
		if _, err := i.Ensure(t.Context()); err != nil || count.Load() != 1 {
			t.Fatal(err, count.Load())
		}
	})
	for _, tc := range []struct {
		name, entry       string
		corrupt, overflow bool
	}{
		{"Should reject a checksum mismatch", "chrome-headless-shell", true, false},
		{"Should limit a chunked download", "chrome-headless-shell", false, true},
		{"Should reject traversal", "../evil", false, false},
		{"Should reject an archive without the shell", "README", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			i, _, _ := fixture(t, tc.entry, []byte("invalid"), nil)
			if tc.corrupt {
				i.archive.sha256 = "invalid"
			}
			if tc.overflow {
				i.archive.size--
			}
			if _, err := i.Ensure(t.Context()); err == nil || i.Status().State != "failed" {
				t.Fatal(err, i.Status())
			}
			entries, err := os.ReadDir(filepath.Join(i.dir, i.archive.platform))
			if err != nil || len(entries) != 0 {
				t.Fatal(entries, err)
			}
		})
	}
	t.Run("Should use an executable override without a manifest", func(t *testing.T) {
		t.Parallel()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		i := NewInstaller(t.TempDir(), exe)
		i.archive = archive{}
		if path, err := i.Ensure(t.Context()); err != nil || path != exe {
			t.Fatal(path, err)
		}
	})
}

func TestRemoveLeftovers(t *testing.T) {
	folders := func(t *testing.T, dir string, names ...string) {
		t.Helper()
		for _, name := range names {
			if err := os.MkdirAll(filepath.Join(dir, name, "Default"), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	names := func(t *testing.T, dir string) string {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(entries)
	}
	t.Run("Should delete only the partial downloads that no installation can use", func(t *testing.T) {
		t.Parallel()
		i, _, _ := fixture(t, "chrome-headless-shell", nil, nil)
		base := filepath.Join(i.dir, i.archive.platform)
		folders(t, base, ".install-new", Version)
		kept := names(t, base)
		folders(t, base, ".install-old")
		now := time.Now()
		for name, age := range map[string]time.Duration{".install-old": 3 * time.Hour, Version: 90 * 24 * time.Hour} {
			if err := os.Chtimes(filepath.Join(base, name), time.Time{}, now.Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
		if err := i.removeAbandonedStaging(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		if got := names(t, base); got != kept {
			t.Fatalf("got %s, want %s", got, kept)
		}
	})
	t.Run("Should delete only the private profiles of a daemon that has ended", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		folders(t, dir, fmt.Sprintf("%s%d-1", privateDirPrefix, os.Getpid()), privateDirPrefix+"2147483647", "other")
		kept := names(t, dir)
		folders(t, dir, privateDirPrefix+"2147483647-1")
		if err := removeAbandonedProfiles(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
		if got := names(t, dir); got != kept {
			t.Fatalf("got %s, want %s", got, kept)
		}
	})
}

func TestClassifyHostFailure(t *testing.T) {
	for _, tc := range []struct {
		name, arch, msg string
		uid             int
		want            error
	}{
		{"Should classify AppArmor", "amd64", "No usable sandbox! Ubuntu AppArmor userns", 1000, ErrHostSetupRequired},
		{"Should classify missing libraries", "arm64", "libnss3.so => not found", 1000, ErrHostSetupRequired},
		{"Should classify root", "amd64", "", 0, ErrHostSetupRequired},
		{"Should reject unsupported platforms", "386", "", 1000, ErrUnsupportedPlatform},
		{"Should preserve unrelated failures", "amd64", "unexpected exit", 1000, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ClassifyHostFailure("linux", tc.arch, tc.uid, tc.msg)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if failure, ok := errors.AsType[*HostFailure](
				err,
			); ok &&
				failure.RemediationCommand != "compozy browser setup" {
				t.Fatal(failure)
			}
		})
	}
}
