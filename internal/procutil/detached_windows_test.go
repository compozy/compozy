//go:build windows

package procutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// not parallel: mutates the detached launch hook.
func TestSpawnDetachedLoggedProcessLeavesLauncherConsole(t *testing.T) {
	t.Run("Should run without the console and the process group of the launcher", func(t *testing.T) {
		startErr := errors.New("captured launch")
		originalStart := startDetachedProcess
		startDetachedProcess = func(_ string, _ []string, attr *os.ProcAttr) (*os.Process, error) {
			const flags = windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP
			if attr == nil || attr.Sys == nil || attr.Sys.CreationFlags&flags != flags {
				t.Fatalf("detached attributes = %#v, want no launcher console and a new process group", attr)
			}
			// A hidden start would also hide the first window of the desktop app.
			if attr.Sys.HideWindow {
				t.Fatalf("detached attributes = %#v, want a visible app window", attr.Sys)
			}
			return nil, startErr
		}
		t.Cleanup(func() { startDetachedProcess = originalStart })

		process, err := SpawnDetachedLoggedProcess(t.Context(), DetachedLaunchRequest{
			Binary:  os.Args[0],
			LogPath: filepath.Join(t.TempDir(), "detached.log"),
		})
		if process != nil || !errors.Is(err, startErr) {
			t.Fatalf("SpawnDetachedLoggedProcess() = %#v, %v, want captured launch error", process, err)
		}
	})
}
