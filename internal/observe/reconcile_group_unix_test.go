//go:build linux || darwin

package observe

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/testutil"
)

// Own both processes so the test can reap the last member before the next
// reconciliation. A zombie keeps its group visible and requires a full Linux
// scan, which must fail closed if an unrelated PID exits during attribution.
func startReconcileGroup(t *testing.T, env []string) (procutil.ScannedProcess, func()) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := func(pgid int) (procutil.ScannedProcess, func()) {
		t.Helper()
		// macOS can hide the environment markers of a system binary.
		cmd := exec.CommandContext(testutil.Context(t), executable, observeOrphanArg)
		cmd.Env = env
		procutil.ConfigureCommandProcessGroup(cmd)
		cmd.SysProcAttr.Pgid = pgid
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stop := func() {
			t.Helper()
			if cmd.ProcessState != nil {
				return
			}
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill group member %d: %v", cmd.Process.Pid, err)
			}
			if err := cmd.Wait(); err != nil {
				exit, ok := errors.AsType[*exec.ExitError](err)
				if !ok || !killedGroupMember(exit) {
					t.Errorf("wait for group member %d: %v", cmd.Process.Pid, err)
				}
			}
		}
		t.Cleanup(stop)
		var pid int
		if _, err := fmt.Fscanln(stdout, &pid); err != nil || pid != cmd.Process.Pid {
			t.Fatalf("group member readiness: got pid %d, want %d, error %v", pid, cmd.Process.Pid, err)
		}
		proc, err := procutil.InspectProcess(pid)
		if err != nil || proc.Zombie || (pgid != 0 && proc.PGID != pgid) {
			t.Fatalf("inspect fixture process: %+v, %v", proc, err)
		}
		return proc, stop
	}
	launcher, stopLauncher := start(0)
	_, stopChild := start(launcher.PID)
	stopLauncher()
	return launcher, stopChild
}

func killedGroupMember(exit *exec.ExitError) bool {
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGKILL
}
