package localmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestStore(t *testing.T, dir string, opts ...Option) *Store {
	t.Helper()
	store := NewStore(t.Context(), dir, opts...)
	t.Cleanup(func() {
		if err := store.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return store
}

func writeBody(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write fixture %q: %v", body, err)
	}
}

// blockingTransport holds every request until release closes, ignoring cancellation, so a
// download outlives the context that should stop it.
type blockingTransport struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	b.entered <- struct{}{}
	<-b.release
	return nil, req.Context().Err()
}

func fixture(t *testing.T, name, body string, server *httptest.Server) File {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	return File{Name: name, URL: server.URL + "/" + name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
}

func waitFor(t *testing.T, store *Store, want State) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if status := store.Status(); status.State == want {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state = %+v, want %s", store.Status(), want)
	return Status{}
}

func TestStore(t *testing.T) {
	t.Parallel()

	t.Run("Should download, verify and serve only manifest files", func(t *testing.T) {
		t.Parallel()
		bodies := map[string]string{"/model/config.json": `{"a":1}`, "/runtime/ort.wasm": "wasm-bytes"}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeBody(t, w, bodies[r.URL.Path])
		}))
		t.Cleanup(server.Close)
		files := []File{
			fixture(t, "model/config.json", bodies["/model/config.json"], server),
			fixture(t, "runtime/ort.wasm", bodies["/runtime/ort.wasm"], server),
		}
		store := newTestStore(t, t.TempDir(), WithFiles(files), WithHTTPClient(server.Client()))
		if got := store.Status(); got.State != StateAbsent || got.Total != 17 {
			t.Fatalf("initial status = %+v, want absent with total 17", got)
		}
		if _, err := store.Path("model/config.json"); !errors.Is(err, ErrNotReady) {
			t.Fatalf("Path() before download error = %v, want ErrNotReady", err)
		}
		store.Start()
		status := waitFor(t, store, StateReady)
		if status.Downloaded != status.Total {
			t.Fatalf("ready status = %+v, want downloaded == total", status)
		}
		path, err := store.Path("model/config.json")
		if err != nil {
			t.Fatalf("Path() error = %v", err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read stored file: %v", err)
		}
		if string(raw) != `{"a":1}` {
			t.Fatalf("stored file = %q", raw)
		}
		for _, name := range []string{"model/../complete", "complete", "model/other.json"} {
			if _, err := store.Path(name); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Path(%q) error = %v, want ErrNotExist", name, err)
			}
		}
		if reopened := newTestStore(
			t,
			filepath.Dir(store.dir),
			WithFiles(files),
		); reopened.Status().State != StateReady {
			t.Fatal("a new store over the same directory must find the model ready")
		}
	})

	t.Run("Should refuse a file whose content does not match the pinned digest", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeBody(t, w, "tampered")
		}))
		t.Cleanup(server.Close)
		file := fixture(t, "model/config.json", "original", server)
		store := newTestStore(t, t.TempDir(), WithFiles([]File{file}), WithHTTPClient(server.Client()))
		store.Start()
		status := waitFor(t, store, StateFailed)
		if !strings.Contains(status.Error, "content does not match the pinned digest") {
			t.Fatalf("failed status error = %q, want the digest mismatch", status.Error)
		}
		target := filepath.Join(store.dir, "model", "config.json")
		for _, path := range []string{target, target + ".partial"} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("%s must not exist after a digest mismatch", path)
			}
		}
	})

	t.Run("Should resume after the files already verified and remove everything", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		fail := atomic.Bool{}
		fail.Store(true)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			if r.URL.Path == "/b" && fail.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			writeBody(t, w, r.URL.Path)
		}))
		t.Cleanup(server.Close)
		files := []File{fixture(t, "a", "/a", server), fixture(t, "b", "/b", server)}
		store := newTestStore(t, t.TempDir(), WithFiles(files), WithHTTPClient(server.Client()))
		store.Start()
		waitFor(t, store, StateFailed)
		fail.Store(false)
		store.Start()
		waitFor(t, store, StateReady)
		if got := requests.Load(); got != 3 {
			t.Fatalf("requests = %d, want 3 (a once, b twice)", got)
		}
		if err := store.Remove(t.Context()); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if got := store.Status(); got.State != StateAbsent {
			t.Fatalf("status after Remove = %+v, want absent", got)
		}
		if _, err := os.Stat(store.dir); !os.IsNotExist(err) {
			t.Fatal("Remove() must delete the model directory")
		}
	})

	t.Run("Should not report ready when a stored file is missing or cut short", func(t *testing.T) {
		t.Parallel()
		damage := map[string]func(path string) error{
			"missing":   os.Remove,
			"cut short": func(path string) error { return os.Truncate(path, 1) },
		}
		for name, harm := range damage {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				writeBody(t, w, r.URL.Path)
			}))
			t.Cleanup(server.Close)
			files := []File{fixture(t, "a", "/a", server), fixture(t, "b", "/b", server)}
			root := t.TempDir()
			store := newTestStore(t, root, WithFiles(files), WithHTTPClient(server.Client()))
			store.Start()
			waitFor(t, store, StateReady)
			if err := harm(filepath.Join(store.dir, "b")); err != nil {
				t.Fatalf("%s: damage stored file: %v", name, err)
			}

			if got := store.Status(); got.State != StateAbsent {
				t.Fatalf("%s: status = %+v, want absent", name, got)
			}
			if _, err := store.Path("a"); !errors.Is(err, ErrNotReady) {
				t.Fatalf("%s: Path() error = %v, want ErrNotReady", name, err)
			}
			reopened := newTestStore(t, root, WithFiles(files), WithHTTPClient(server.Client()))
			if got := reopened.Status(); got.State != StateAbsent {
				t.Fatalf("%s: status after reopening = %+v, want absent", name, got)
			}
			reopened.Start()
			waitFor(t, reopened, StateReady)
			if got := requests.Load(); got != 3 {
				t.Fatalf("%s: requests = %d, want 3 (only the damaged file again)", name, got)
			}
		}
	})

	t.Run("Should not start a download while a removal is in progress", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			writeBody(t, w, r.URL.Path)
		}))
		t.Cleanup(server.Close)
		store := newTestStore(t, t.TempDir(), WithFiles([]File{fixture(t, "a", "/a", server)}),
			WithHTTPClient(server.Client()))
		store.beforeRemoveFiles = func() {
			store.Start()
			if got := store.Status(); got.State == StateDownloading {
				t.Errorf("Start() during Remove() began a download: %+v", got)
			}
		}
		if err := store.Remove(t.Context()); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if got := requests.Load(); got != 0 {
			t.Fatalf("requests = %d, want none while removing", got)
		}
		store.beforeRemoveFiles = nil
		store.Start()
		waitFor(t, store, StateReady)
	})

	t.Run("Should stop waiting for the download when the removal context ends", func(t *testing.T) {
		t.Parallel()
		transport := &blockingTransport{entered: make(chan struct{}, 1), release: make(chan struct{})}
		store := newTestStore(t, t.TempDir(), WithFiles([]File{{Name: "a", URL: "http://model.test/a", Size: 1}}),
			WithHTTPClient(&http.Client{Transport: transport}))
		store.Start()
		<-transport.entered
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := store.Remove(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Remove() error = %v, want context.Canceled", err)
		}
		close(transport.release)
		waitFor(t, store, StateAbsent)
	})

	t.Run("Should stop a running download on Close and refuse to start again", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{}, 1)
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			entered <- struct{}{}
			<-r.Context().Done()
		}))
		t.Cleanup(server.Close)
		store := NewStore(t.Context(), t.TempDir(), WithFiles([]File{fixture(t, "a", "/a", server)}),
			WithHTTPClient(server.Client()))
		store.Start()
		<-entered
		if err := store.Close(t.Context()); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if got := store.Status(); got.State != StateAbsent {
			t.Fatalf("status after Close = %+v, want absent", got)
		}
		store.Start()
		if got := store.Status(); got.State != StateAbsent {
			t.Fatalf("Start() after Close changed the state: %+v", got)
		}
	})

	t.Run("Should fail a file that exceeds the configured timeout", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		t.Cleanup(server.Close)
		store := newTestStore(t, t.TempDir(), WithFiles([]File{fixture(t, "a", "/a", server)}),
			WithHTTPClient(server.Client()), WithFileTimeout(50*time.Millisecond))
		store.Start()
		status := waitFor(t, store, StateFailed)
		if !strings.Contains(status.Error, context.DeadlineExceeded.Error()) {
			t.Fatalf("failed status error = %q, want the file timeout", status.Error)
		}
	})

	t.Run("Should pin every manifest file to a digest and a size", func(t *testing.T) {
		t.Parallel()
		for _, file := range Files() {
			if len(file.SHA256) != 64 || file.Size <= 0 {
				t.Fatalf("file %s is not pinned: %+v", file.Name, file)
			}
		}
	})
}
