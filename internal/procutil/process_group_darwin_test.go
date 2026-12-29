package procutil

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Invariant: forced cleanup can finish before reaping, but must account for live members.
func TestDarwinProcessGroupExit(t *testing.T) {
	t.Parallel()

	t.Run("Should accept a killed group with an unreaped leader", func(t *testing.T) {
		t.Parallel()
		leader := startUnreapedDarwinGroup(t)
		pgid := leader.Process.Pid

		if err := KillProcessGroupIDAndWait(pgid, time.Second); err != nil {
			t.Fatal(err)
		}
		row, err := unix.SysctlKinfoProc("kern.proc.pid", pgid)
		if err != nil {
			t.Fatal(err)
		}
		if row.Proc.P_stat != darwinZombieState {
			t.Fatalf("process %d state = %d, want zombie before reaping", pgid, row.Proc.P_stat)
		}
		if err := KillProcessGroupIDAndWait(pgid, time.Second); err != nil {
			t.Fatalf("repeat group cleanup: %v", err)
		}
	})

	t.Run("Should report the state of a surviving group member", func(t *testing.T) {
		t.Parallel()
		leader := startUnreapedDarwinGroup(t)
		pgid := leader.Process.Pid
		member := startScannedGroupHelper(t, pgid)
		if err := leader.Process.Kill(); err != nil {
			t.Fatal(err)
		}

		err := waitForProcessGroupIDExit(pgid, time.Second, true)
		want := fmt.Sprintf("remaining member pid %d, state ", member)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("group exit wait = %v, want %q", err, want)
		}
	})
}

func startUnreapedDarwinGroup(t *testing.T) *exec.Cmd {
	t.Helper()
	//nolint:noctx // The test controls when to reap this group leader.
	command := exec.Command("sleep", "600")
	ConfigureCommandProcessGroup(command)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		if err := command.Wait(); err != nil {
			if _, signaled := errors.AsType[*exec.ExitError](err); !signaled {
				t.Error(err)
			}
		}
	})
	return command
}
