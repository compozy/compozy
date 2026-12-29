//go:build windows

package procutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

func TestAddWindowsInheritedHandles(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve session flags and handle order across process group setup", func(t *testing.T) {
		t.Parallel()
		in, out, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := errors.Join(in.Close(), out.Close()); err != nil {
				t.Error(err)
			}
		})

		cmd := exec.CommandContext(t.Context(), "cmd.exe")
		ConfigureCommandSession(cmd)
		read, write := syscall.Handle(in.Fd()), syscall.Handle(out.Fd())
		if err := AddWindowsInheritedHandles(cmd, read, write); err != nil {
			t.Fatal(err)
		}
		ConfigureCommandProcessGroup(cmd)

		attr := cmd.SysProcAttr
		const flags = windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP
		if !attr.HideWindow || attr.CreationFlags&flags != flags {
			t.Fatalf("process attributes = %+v, want both session and process group flags", attr)
		}
		if got := attr.AdditionalInheritedHandles; len(got) != 2 || got[0] != read || got[1] != write {
			t.Fatalf("inherited handles = %v, want [%d %d]", got, read, write)
		}
	})
}

// Invariant: process inspection returns the target account, not the caller's account.
// Owner: procutil Windows process identity; canonical suite: native Windows process tests.
func TestWindowsProcessIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should report an exited process as gone while a handle keeps it alive", func(t *testing.T) {
		t.Parallel()
		cmd, finish := startWindowsJobCommand(t)
		pid := cmd.Process.Pid
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := windows.CloseHandle(handle); err != nil {
				t.Error(err)
			}
		})
		started, err := StartedAt(pid)
		if err != nil {
			t.Fatal(err)
		}
		child, err := InspectProcess(pid)
		if err != nil || child.PID != pid || child.PPID != os.Getpid() || !child.StartedAt.Equal(started) {
			t.Fatalf("child identity = %+v, error = %v, want parent %d and start %v", child, err, os.Getpid(), started)
		}
		if err := finish(); err != nil {
			t.Fatal(err)
		}
		if _, err := InspectProcess(pid); !errors.Is(err, ErrProcessIdentityGone) {
			t.Fatalf("inspect exited process = %v, want missing process", err)
		}
		if _, err := StartedAt(pid); !errors.Is(err, ErrProcessIdentityGone) || MatchesStartTime(pid, started) {
			t.Fatalf("exited process still matches its start time: %v", err)
		}
		if err := Signal(pid, syscall.SIGTERM); !IsProcessMissingError(err) {
			t.Fatalf("signal after exit = %v, want missing process", err)
		}
	})

	t.Run("Should inspect the owner of a running system service", func(t *testing.T) {
		t.Parallel()
		manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
		requireWindowsProcessQueryAccess(t, err)
		t.Cleanup(func() {
			if err := windows.CloseServiceHandle(manager); err != nil {
				t.Error(err)
			}
		})
		name, err := windows.UTF16PtrFromString("Schedule")
		if err != nil {
			t.Fatal(err)
		}
		handle, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
		requireWindowsProcessQueryAccess(t, err)
		service := mgr.Service{Handle: handle}
		t.Cleanup(func() {
			if err := service.Close(); err != nil {
				t.Error(err)
			}
		})
		config, err := service.Config()
		requireWindowsProcessQueryAccess(t, err)
		status, err := service.Query()
		requireWindowsProcessQueryAccess(t, err)
		if !strings.EqualFold(config.ServiceStartName, "LocalSystem") || status.ProcessId == 0 {
			t.Skip("Task Scheduler is not running as LocalSystem on this host")
		}
		caller, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			t.Fatal(err)
		}
		if caller.User.Sid.String() == "S-1-5-18" {
			t.Skip("the test itself is running as LocalSystem")
		}
		owner, executable, err := InspectWindowsProcess(status.ProcessId)
		requireWindowsProcessQueryAccess(t, err)
		if owner != "S-1-5-18" || owner == caller.User.Sid.String() || executable == "" {
			t.Fatalf("InspectWindowsProcess() = (%q, %q), want the LocalSystem service identity", owner, executable)
		}
	})
}

func requireWindowsProcessQueryAccess(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) && os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("this account cannot query the system service identity")
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Invariant: a Windows job belongs to one command and its registration ends with release.
// Owner: procutil Windows process-group lifecycle; canonical suite: native Windows job tests.
func TestWindowsProcessJobIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should not resolve a reused PID to a different command owner", func(t *testing.T) {
		t.Parallel()

		const pid = 987654
		first := &exec.Cmd{Process: &os.Process{Pid: pid}}
		second := &exec.Cmd{Process: &os.Process{Pid: pid}}
		job := &windowsProcessJob{command: first, pid: pid}
		windowsProcessJobs.Store(pid, job)
		t.Cleanup(func() { windowsProcessJobs.CompareAndDelete(pid, job) })

		if got, ok := windowsJobForCommand(first); !ok || got != job {
			t.Fatalf("windowsJobForCommand(owner) = (%p, %t), want (%p, true)", got, ok, job)
		}
		if got, ok := windowsJobForCommand(second); ok || got != nil {
			t.Fatalf("windowsJobForCommand(reused PID) = (%p, %t), want (nil, false)", got, ok)
		}
	})

	t.Run("Should release each registration after repeated natural exits", func(t *testing.T) {
		t.Parallel()

		for range 16 {
			cmd, finish := startWindowsJobCommand(t)
			if err := RegisterCommandProcessGroup(cmd); err != nil {
				t.Fatal(err)
			}
			if err := finish(); err != nil {
				t.Fatalf("Wait() error = %v", err)
			}
			if err := KillCommandProcessGroupAndWait(cmd, time.Second); err != nil {
				t.Fatalf("KillCommandProcessGroupAndWait() error = %v", err)
			}
			if _, registered := windowsJobForCommand(cmd); registered {
				t.Fatalf("process %d is still registered after exit", cmd.Process.Pid)
			}
		}
	})

	t.Run("Should replace an empty job when the PID is reused", func(t *testing.T) {
		t.Parallel()

		cmd, finish := startWindowsJobCommand(t)
		pid := cmd.Process.Pid
		stale := seedWindowsJobCollision(t, pid, nil)

		if err := RegisterCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		if job, ok := windowsJobForCommand(cmd); !ok || job == stale || !stale.closed {
			t.Fatalf("process %d did not replace and close the stale job", pid)
		}
		if err := finish(); err != nil {
			t.Fatalf("replacement command failed: %v", err)
		}
		if err := ReleaseCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		if _, registered := windowsJobForCommand(cmd); registered {
			t.Fatalf("process %d is still registered after release", pid)
		}
	})

	t.Run("Should replace the reaped owner's job with a member still running", func(t *testing.T) {
		t.Parallel()

		oldOwner, reapOwner := startWindowsJobCommand(t)
		if err := reapOwner(); err != nil {
			t.Fatal(err)
		}
		member, reapMember := startWindowsJobCommand(t)
		cmd, finish := startWindowsJobCommand(t)
		stale := seedWindowsJobCollision(t, cmd.Process.Pid, oldOwner)
		var assignErr error
		handleErr := member.Process.WithHandle(func(handle uintptr) {
			assignErr = windows.AssignProcessToJobObject(stale.handle, windows.Handle(handle))
		})
		if err := errors.Join(handleErr, assignErr); err != nil {
			t.Fatal(err)
		}
		if active, err := stale.activeProcessesLocked(); err != nil || active != 1 {
			t.Fatalf("stale job active processes = %d, error = %v, want 1", active, err)
		}

		if err := RegisterCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		requireWindowsJobProcessExit(t, member)
		if err := reapMember(); member.ProcessState == nil {
			t.Fatalf("could not reap the stale job member: %v", err)
		}
		if err := finish(); err != nil {
			t.Fatalf("replacement command failed: %v", err)
		}
	})

	t.Run("Should reject a live collision and preserve its command", func(t *testing.T) {
		t.Parallel()

		cmd, finish := startWindowsJobCommand(t)
		if err := RegisterCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		if err := RegisterCommandProcessGroup(cmd); err == nil || !strings.Contains(err.Error(), "already registered") {
			t.Fatalf("duplicate registration error = %v, want live collision", err)
		}
		if err := finish(); err != nil {
			t.Fatalf("duplicate registration affected the live command: %v", err)
		}
		if err := WaitForCommandProcessGroupExit(cmd, time.Second); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should keep a live job available after a passive wait timeout", func(t *testing.T) {
		t.Parallel()

		cmd, reap := startWindowsJobCommand(t)
		if err := RegisterCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		err := WaitForCommandProcessGroupExit(cmd, 50*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
			t.Fatalf("WaitForCommandProcessGroupExit() error = %v, want deadline exceeded", err)
		}
		if _, registered := windowsJobForCommand(cmd); !registered {
			t.Fatal("passive wait removed the live job")
		}
		if err := SignalCommandProcessGroup(cmd, 0); err != nil {
			t.Fatalf("command exited during passive wait: %v", err)
		}

		if err := KillCommandProcessGroupAndWait(cmd, time.Second); err != nil {
			t.Fatal(err)
		}
		requireWindowsJobProcessExit(t, cmd)
		if _, registered := windowsJobForCommand(cmd); registered {
			t.Fatal("forced cleanup left the job registered")
		}
		if err := reap(); cmd.ProcessState == nil {
			t.Fatalf("could not reap the stopped command: %v", err)
		}
	})

	t.Run("Should close and unregister the job when termination fails", func(t *testing.T) {
		t.Parallel()

		cmd, finish := startWindowsJobCommand(t)
		if err := RegisterCommandProcessGroup(cmd); err != nil {
			t.Fatal(err)
		}
		job, ok := windowsJobForCommand(cmd)
		if !ok {
			t.Fatal("command has no registered job")
		}
		const jobObjectQuery = 0x0004
		var queryHandle windows.Handle
		self := windows.CurrentProcess()
		if err := windows.DuplicateHandle(self, job.handle, self, &queryHandle, jobObjectQuery, false, 0); err != nil {
			t.Fatal(err)
		}
		handle := job.handle
		job.handle = queryHandle
		if err := windows.CloseHandle(handle); err != nil {
			t.Fatal(err)
		}

		if err := KillCommandProcessGroupAndWait(cmd, time.Second); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatalf("KillCommandProcessGroupAndWait() error = %v, want access denied", err)
		}
		if _, registered := windowsJobForCommand(cmd); registered {
			t.Fatalf("process %d is still registered after termination failed", cmd.Process.Pid)
		}
		requireWindowsJobProcessExit(t, cmd)
		if err := finish(); cmd.ProcessState == nil {
			t.Fatalf("could not reap the stopped command: %v", err)
		}
	})
}

func seedWindowsJobCollision(t *testing.T, pid int, owner *exec.Cmd) *windowsProcessJob {
	t.Helper()

	handle, err := createKillOnCloseJob(pid)
	if err != nil {
		t.Fatal(err)
	}
	stale := &windowsProcessJob{command: owner, pid: pid, handle: handle}
	t.Cleanup(func() {
		if err := stale.close(); err != nil {
			t.Error(err)
		}
	})
	if _, loaded := windowsProcessJobs.LoadOrStore(pid, stale); loaded {
		t.Fatalf("test process %d already has a job", pid)
	}
	return stale
}

func requireWindowsJobProcessExit(t *testing.T, cmd *exec.Cmd) {
	t.Helper()

	var status uint32
	var probeErr error
	handleErr := cmd.Process.WithHandle(func(handle uintptr) {
		status, probeErr = windows.WaitForSingleObject(windows.Handle(handle), 5000)
	})
	if status != windows.WAIT_OBJECT_0 || probeErr != nil || handleErr != nil {
		t.Fatalf("job member did not exit: status=%d probe=%v handle=%v", status, probeErr, handleErr)
	}
}

func startWindowsJobCommand(t *testing.T) (*exec.Cmd, func() error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "cmd.exe", "/d", "/q", "/c", "set /p COMPOZY_TEST_INPUT= & exit /b 0")
	ConfigureCommandProcessGroup(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	t.Cleanup(func() {
		if err := ReleaseCommandProcessGroup(cmd); err != nil {
			t.Errorf("release job: %v", err)
		}
		if !waited {
			cancel()
			if err := cmd.Wait(); err != nil && cmd.ProcessState == nil {
				t.Errorf("reap command: %v", err)
			}
		}
	})
	return cmd, func() error {
		closeErr := input.Close()
		waitErr := cmd.Wait()
		waited = true
		return errors.Join(closeErr, waitErr)
	}
}

func TestWindowsStrictProcessGroupSignals(t *testing.T) {
	t.Parallel()

	t.Run("Should report a closed registered job as missing", func(t *testing.T) {
		t.Parallel()

		const pid = 1 << 29
		job := &windowsProcessJob{pid: pid, closed: true}
		windowsProcessJobs.Store(pid, job)
		t.Cleanup(func() {
			windowsProcessJobs.CompareAndDelete(pid, job)
		})

		err := SignalProcessGroupIDStrict(pid, syscall.SIGTERM)
		if !errors.Is(err, os.ErrProcessDone) {
			t.Fatalf("SignalProcessGroupIDStrict() error = %v, want os.ErrProcessDone", err)
		}
	})

	t.Run("Should classify Windows invalid-parameter errors as missing", func(t *testing.T) {
		t.Parallel()

		err := fmt.Errorf("open process: %w", windows.ERROR_INVALID_PARAMETER)
		if !IsProcessMissingError(err) {
			t.Fatalf("IsProcessMissingError(%v) = false, want true", err)
		}
	})

	t.Run("Should classify a completed Windows process as missing", func(t *testing.T) {
		t.Parallel()

		err := fmt.Errorf("closed job: %w", os.ErrProcessDone)
		if !IsProcessMissingError(err) {
			t.Fatalf("IsProcessMissingError(%v) = false, want true", err)
		}
	})

	t.Run("Should preserve Windows access-denied errors", func(t *testing.T) {
		t.Parallel()

		err := fmt.Errorf("open process: %w", windows.ERROR_ACCESS_DENIED)
		if IsProcessMissingError(err) {
			t.Fatalf("IsProcessMissingError(%v) = true, want false", err)
		}
	})
}

func TestWindowsProcessHandleTermination(t *testing.T) {
	t.Parallel()

	t.Run("Should terminate the process owned by the supplied handle", func(t *testing.T) {
		t.Parallel()

		command := exec.Command(
			"powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Seconds 300",
		)
		if err := command.Start(); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		waited := false
		t.Cleanup(func() {
			if waited {
				return
			}
			killErr := command.Process.Kill()
			waitErr := command.Wait()
			if killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
				t.Errorf("Kill() cleanup error = %v", killErr)
			}
			if _, ok := errors.AsType[*exec.ExitError](waitErr); waitErr != nil && !ok {
				t.Errorf("Wait() cleanup error = %v", waitErr)
			}
		})

		var terminateErr error
		handleErr := command.Process.WithHandle(func(handle uintptr) {
			terminateErr = TerminateProcessHandle(handle, 23)
		})
		if handleErr != nil || terminateErr != nil {
			t.Fatalf("TerminateProcessHandle() handle_error=%v terminate_error=%v", handleErr, terminateErr)
		}
		waitErr := command.Wait()
		waited = true
		if _, ok := errors.AsType[*exec.ExitError](waitErr); !ok {
			t.Fatalf("Wait() error = %v, want exec.ExitError", waitErr)
		}
		if code := command.ProcessState.ExitCode(); code != 23 {
			t.Fatalf("ExitCode() = %d, want 23", code)
		}
	})
}
