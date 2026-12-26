package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/profiling"
)

func TestDaemonProfileTraceAndList(t *testing.T) {
	t.Parallel()
	t.Run("Should pass a trace duration to the local client", func(t *testing.T) {
		t.Parallel()
		client := &profileTestClient{capture: func(_ context.Context, kind string, seconds int, dst io.Writer) error {
			if kind != "trace" || seconds != 5 {
				t.Fatalf("capture = %s %d", kind, seconds)
			}
			_, err := io.WriteString(dst, "trace bytes")
			return err
		}}
		path := filepath.Join(t.TempDir(), "execution.trace")
		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"daemon",
			"profile",
			"trace",
			"--file",
			path,
			"--seconds",
			"5",
		)
		if err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "trace bytes" {
			t.Fatalf("trace = %q, %v", data, err)
		}
	})
	t.Run("Should list local metadata in JSON without a daemon or archive content", func(t *testing.T) {
		t.Parallel()
		deps := newTestDeps(t, &profileTestClient{})
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		store, err := profiling.OpenArchiveStore(home.HomeDir, 1, 100)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := store.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := store.Save(time.Unix(1, 0), "write", []byte("private")); err != nil {
			t.Fatal(err)
		}
		out, _, err := executeRootCommand(t, deps, "--computer", "local", "daemon", "profile", "list", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got []profiling.SavedCapture
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Trigger != "write" || got[0].Bytes != 7 || strings.Contains(out, "private") ||
			strings.Contains(out, home.HomeDir) {
			t.Fatalf("list = %s", out)
		}
	})
}
