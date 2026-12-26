package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profiling"
)

func TestPyroscope(t *testing.T) {
	t.Parallel()
	t.Run("Should start no collector when either switch is off", func(t *testing.T) {
		t.Parallel()
		var slot telemetrySlot
		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}).Observability
		slot.startPyroscope(t.Context(), cfg, slog.Default())
		if slot.stopPyroscope != nil {
			t.Fatal("default settings started a collector")
		}
		cfg.Enabled = false
		cfg.Pyroscope.Enabled = true
		slot.startPyroscope(t.Context(), cfg, slog.Default())
		if slot.stopPyroscope != nil {
			t.Fatal("disabled observability started a collector")
		}
		slot.shutdownPyroscope()
	})
	t.Run("Should post complete CPU windows only and refuse redirects", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			query := r.URL.Query()
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != "filtered" || r.Method != http.MethodPost || r.URL.Path != "/ingest" ||
				query.Get("format") != "pprof" || query.Get("name") != "compozy-daemon{}" ||
				query.Get(
					"from",
				) == "" || query.Get("until") == "" || r.Header.Get("Content-Type") != "application/octet-stream" {
				t.Error("invalid profile request")
			}
			if calls.Load() == 2 {
				http.Redirect(w, r, "/redirect", http.StatusTemporaryRedirect)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)
		c := newPyroscopeClient(server.Listener.Addr().(*net.TCPAddr).Port)
		c.capture = func(_ context.Context, dst io.Writer, seconds int) error {
			if seconds != pyroscopeSeconds {
				t.Errorf("window = %d", seconds)
			}
			_, err := io.WriteString(dst, "filtered")
			return err
		}
		if err := c.collect(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := c.collect(t.Context()); err == nil || !strings.Contains(err.Error(), "rejected a CPU profile") ||
			calls.Load() != 2 {
			t.Fatalf("redirect error = %v, calls = %d", err, calls.Load())
		}
		c.capture = func(_ context.Context, dst io.Writer, _ int) error {
			if _, err := io.WriteString(dst, "partial"); err != nil {
				return err
			}
			return profiling.ErrBusy
		}
		if err := c.collect(t.Context()); !errors.Is(err, profiling.ErrBusy) || calls.Load() != 2 {
			t.Fatalf("interrupted capture error = %v, calls = %d", err, calls.Load())
		}
	})
	t.Run("Should cancel an active window and join the worker on shutdown", func(t *testing.T) {
		t.Parallel()
		started := make(chan struct{})
		stopped := make(chan struct{})
		c := newPyroscopeClient(4040)
		c.capture = func(ctx context.Context, _ io.Writer, _ int) error {
			close(started)
			<-ctx.Done()
			close(stopped)
			return ctx.Err()
		}
		slot := telemetrySlot{stopPyroscope: c.start(t.Context(), slog.Default())}
		t.Cleanup(slot.shutdownPyroscope)
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("collector did not start")
		}
		slot.shutdownPyroscope()
		select {
		case <-stopped:
		default:
			t.Fatal("shutdown returned before capture finished")
		}
		slot.shutdownPyroscope()
		if slot.stopPyroscope != nil {
			t.Fatal("collector still registered")
		}
	})
}
