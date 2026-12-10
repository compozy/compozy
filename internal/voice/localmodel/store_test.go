package localmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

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
			_, _ = w.Write([]byte(bodies[r.URL.Path]))
		}))
		t.Cleanup(server.Close)
		files := []File{
			fixture(t, "model/config.json", bodies["/model/config.json"], server),
			fixture(t, "runtime/ort.wasm", bodies["/runtime/ort.wasm"], server),
		}
		store := NewStore(t.TempDir(), WithFiles(files), WithHTTPClient(server.Client()))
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
		if raw, _ := os.ReadFile(path); string(raw) != `{"a":1}` {
			t.Fatalf("stored file = %q", raw)
		}
		for _, name := range []string{"model/../complete", "complete", "model/other.json"} {
			if _, err := store.Path(name); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Path(%q) error = %v, want ErrNotExist", name, err)
			}
		}
		if reopened := NewStore(filepath.Dir(store.dir), WithFiles(files)); reopened.Status().State != StateReady {
			t.Fatal("a new store over the same directory must find the model ready")
		}
	})

	t.Run("Should refuse a file whose content does not match the pinned digest", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("tampered"))
		}))
		t.Cleanup(server.Close)
		file := fixture(t, "model/config.json", "original", server)
		store := NewStore(t.TempDir(), WithFiles([]File{file}), WithHTTPClient(server.Client()))
		store.Start()
		status := waitFor(t, store, StateFailed)
		if status.Error == "" {
			t.Fatal("failed status must say why")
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
			_, _ = w.Write([]byte(r.URL.Path))
		}))
		t.Cleanup(server.Close)
		files := []File{fixture(t, "a", "/a", server), fixture(t, "b", "/b", server)}
		store := NewStore(t.TempDir(), WithFiles(files), WithHTTPClient(server.Client()))
		store.Start()
		waitFor(t, store, StateFailed)
		fail.Store(false)
		store.Start()
		waitFor(t, store, StateReady)
		if got := requests.Load(); got != 3 {
			t.Fatalf("requests = %d, want 3 (a once, b twice)", got)
		}
		if err := store.Remove(); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if got := store.Status(); got.State != StateAbsent {
			t.Fatalf("status after Remove = %+v, want absent", got)
		}
		if _, err := os.Stat(store.dir); !os.IsNotExist(err) {
			t.Fatal("Remove() must delete the model directory")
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
