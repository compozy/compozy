//go:build windows

package procutil

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsProcessJob struct {
	mu      sync.Mutex
	command *exec.Cmd
	pid     int
	handle  windows.Handle
	closed  bool
}

// windowsJobAccounting matches JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type windowsJobAccounting struct {
	_               [4]int64  // User and kernel times.
	_               [2]uint32 // Page faults and total processes.
	activeProcesses uint32
	_               uint32 // Terminated processes.
}

const windowsJobPollInterval = 10 * time.Millisecond

var windowsProcessJobs sync.Map

// ConfigureCommandProcessGroup prepares the command for Windows process-tree management.
func ConfigureCommandProcessGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
}

// RegisterCommandProcessGroup attaches the started command to a kill-on-close job object.
func RegisterCommandProcessGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}

	registration := &windowsProcessJob{command: cmd, pid: cmd.Process.Pid}
	return registration.register()
}

// ReleaseCommandProcessGroup closes the Windows job and terminates its remaining processes.
func ReleaseCommandProcessGroup(cmd *exec.Cmd) error {
	if job, ok := windowsJobForCommand(cmd); ok {
		return job.close()
	}
	return nil
}

// SignalCommandProcessGroup terminates the command's Windows job object.
func SignalCommandProcessGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	if sig == 0 {
		return signalZeroWindowsCommandProcess(cmd)
	}
	if job, ok := windowsJobForCommand(cmd); ok {
		return job.signal(sig)
	}
	return killWindowsCommandProcess(cmd)
}

// SignalProcessGroupID terminates the Windows job object identified by pgid.
func SignalProcessGroupID(pgid int, sig syscall.Signal) error {
	if pgid <= 0 {
		return fmt.Errorf("procutil: invalid process group id %d", pgid)
	}
	if sig == 0 {
		return Signal(pgid, sig)
	}
	if job, ok := windowsJobForPID(pgid); ok {
		return job.signal(sig)
	}
	return Signal(pgid, sig)
}

// SignalProcessGroupIDStrict reports a missing recovered process instead of accepting it.
// Windows job handles are process-local, so a post-restart lookup falls through to Signal.
func SignalProcessGroupIDStrict(pgid int, sig syscall.Signal) error {
	if pgid <= 0 {
		return fmt.Errorf("procutil: invalid process group id %d", pgid)
	}
	if sig == 0 {
		return Signal(pgid, sig)
	}
	if job, ok := windowsJobForPID(pgid); ok {
		return job.signalStrict(sig)
	}
	return Signal(pgid, sig)
}

// WaitForCommandProcessGroupExit blocks until the command's Windows job exits.
func WaitForCommandProcessGroupExit(cmd *exec.Cmd, timeout time.Duration) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	if job, ok := windowsJobForCommand(cmd); ok {
		return job.wait(timeout)
	}
	return nil
}

// WaitForProcessGroupIDExit blocks until the Windows job object exits.
func WaitForProcessGroupIDExit(pgid int, timeout time.Duration) error {
	if pgid <= 0 {
		return fmt.Errorf("procutil: invalid process group id %d", pgid)
	}
	if job, ok := windowsJobForPID(pgid); ok {
		return job.wait(timeout)
	}
	return waitForWindowsRootProcessExit(pgid, timeout)
}

// KillCommandProcessGroupAndWait forcefully terminates the command's Windows job.
func KillCommandProcessGroupAndWait(cmd *exec.Cmd, timeout time.Duration) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	if job, ok := windowsJobForCommand(cmd); ok {
		return job.killAndWait(timeout)
	}
	return killWindowsCommandProcess(cmd)
}

// KillProcessGroupIDAndWait forcefully terminates the Windows job object and waits for exit.
func KillProcessGroupIDAndWait(pgid int, timeout time.Duration) error {
	if pgid <= 0 {
		return fmt.Errorf("procutil: invalid process group id %d", pgid)
	}
	var signalErr error
	if job, ok := windowsJobForPID(pgid); ok {
		return job.killAndWait(timeout)
	}
	if err := Signal(pgid, syscall.SIGKILL); err != nil {
		signalErr = err
	}
	waitErr := waitForWindowsRootProcessExit(pgid, timeout)
	return errors.Join(signalErr, waitErr)
}

func createKillOnCloseJob(pid int) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("procutil: create windows job for process %d: %w", pid, err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		return 0, errors.Join(
			fmt.Errorf("procutil: set kill-on-close for process %d job: %w", pid, err),
			closeWindowsHandle(job, fmt.Sprintf("job for process %d", pid)),
		)
	}
	return job, nil
}

func (j *windowsProcessJob) register() error {
	// Reserve the PID before assignment so a duplicate cannot terminate a live job.
	j.mu.Lock()
	defer j.mu.Unlock()
	for {
		value, loaded := windowsProcessJobs.LoadOrStore(j.pid, j)
		if !loaded {
			break
		}
		evicted, err := value.(*windowsProcessJob).closeIfStale()
		if err != nil {
			return err
		}
		if !evicted {
			return fmt.Errorf("procutil: process group already registered for pid %d", j.pid)
		}
	}

	handle, err := createKillOnCloseJob(j.pid)
	if err != nil {
		return errors.Join(err, j.closeLocked())
	}
	j.handle = handle
	var assignErr error
	handleErr := j.command.Process.WithHandle(func(process uintptr) {
		assignErr = windows.AssignProcessToJobObject(j.handle, windows.Handle(process))
	})
	if err := errors.Join(handleErr, assignErr); err != nil {
		return errors.Join(fmt.Errorf("procutil: assign process %d to job: %w", j.pid, err), j.closeLocked())
	}
	return nil
}

func (j *windowsProcessJob) closeIfStale() (bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.handle == 0 {
		return true, j.closeLocked()
	}
	if j.command != nil && windowsProcessHandleReleased(j.command.Process) {
		return true, j.closeLocked()
	}
	active, err := j.activeProcessesLocked()
	if err != nil || active != 0 {
		return false, err
	}
	return true, j.closeLocked()
}

func windowsProcessHandleReleased(process *os.Process) bool {
	// Wait releases the handle. Reading exec.Cmd.ProcessState here would race with Wait.
	err := process.WithHandle(func(uintptr) {})
	return err != nil && !errors.Is(err, os.ErrNoHandle)
}

func windowsJobForPID(pid int) (*windowsProcessJob, bool) {
	value, ok := windowsProcessJobs.Load(pid)
	if !ok {
		return nil, false
	}
	job, ok := value.(*windowsProcessJob)
	return job, ok && job != nil
}

func windowsJobForCommand(cmd *exec.Cmd) (*windowsProcessJob, bool) {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil, false
	}
	job, ok := windowsJobForPID(cmd.Process.Pid)
	if !ok || job.command != cmd {
		return nil, false
	}
	return job, true
}

func killWindowsCommandProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	err := cmd.Process.Kill()
	if err == nil || errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.EINVAL) {
		return nil
	}
	// TerminateProcess returns access denied when the target has already exited.
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) &&
		errors.Is(signalZeroWindowsCommandProcess(cmd), os.ErrProcessDone) {
		return nil
	}
	return err
}

func signalZeroWindowsCommandProcess(cmd *exec.Cmd) error {
	var probeErr error
	handleErr := cmd.Process.WithHandle(func(handle uintptr) {
		event, err := windows.WaitForSingleObject(windows.Handle(handle), 0)
		if err != nil {
			probeErr = fmt.Errorf("procutil: probe process %d: %w", cmd.Process.Pid, err)
			return
		}
		if event == uint32(syscall.WAIT_TIMEOUT) {
			return
		}
		probeErr = fmt.Errorf("procutil: probe process %d: %w", cmd.Process.Pid, os.ErrProcessDone)
	})
	return errors.Join(handleErr, probeErr)
}

func closeWindowsHandle(handle windows.Handle, name string) error {
	if handle == 0 {
		return nil
	}
	if err := windows.CloseHandle(handle); err != nil {
		return fmt.Errorf("procutil: close %s: %w", name, err)
	}
	return nil
}

func (j *windowsProcessJob) signal(sig syscall.Signal) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.handle == 0 {
		return nil
	}
	if sig == 0 {
		return nil
	}
	if err := windows.TerminateJobObject(j.handle, 1); err != nil {
		return fmt.Errorf("terminate windows job (pid %d, sig %v): %w", j.pid, sig, err)
	}
	return nil
}

func (j *windowsProcessJob) signalStrict(sig syscall.Signal) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.handle == 0 {
		return fmt.Errorf("terminate windows job (pid %d, sig %v): %w", j.pid, sig, os.ErrProcessDone)
	}
	if sig == 0 {
		return nil
	}
	if err := windows.TerminateJobObject(j.handle, 1); err != nil {
		return fmt.Errorf("terminate windows job (pid %d, sig %v): %w", j.pid, sig, err)
	}
	return nil
}

func (j *windowsProcessJob) wait(timeout time.Duration) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.handle == 0 {
		return nil
	}
	if err := j.waitLocked(timeout); err != nil {
		return err
	}
	return j.closeLocked()
}

func (j *windowsProcessJob) killAndWait(timeout time.Duration) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.handle == 0 {
		return nil
	}
	if active, err := j.activeProcessesLocked(); err == nil && active == 0 {
		return j.closeLocked()
	}
	if err := windows.TerminateJobObject(j.handle, 1); err != nil {
		return errors.Join(fmt.Errorf("terminate windows job (pid %d): %w", j.pid, err), j.closeLocked())
	}
	return errors.Join(j.waitLocked(timeout), j.closeLocked())
}

func (j *windowsProcessJob) waitLocked(timeout time.Duration) error {
	// A job handle is not signaled when its last process exits normally.
	active, err := j.activeProcessesLocked()
	if err != nil || active == 0 {
		return err
	}
	if timeout > 0 {
		ticker := time.NewTicker(windowsJobPollInterval)
		defer ticker.Stop()
		deadline := time.NewTimer(timeout)
		defer deadline.Stop()
		for active != 0 {
			select {
			case <-ticker.C:
				active, err = j.activeProcessesLocked()
				if err != nil {
					return err
				}
			case <-deadline.C:
				active, err = j.activeProcessesLocked()
				if err != nil || active == 0 {
					return err
				}
				return j.waitTimeoutError(timeout)
			}
		}
		return nil
	}
	return j.waitTimeoutError(timeout)
}

func (j *windowsProcessJob) waitTimeoutError(timeout time.Duration) error {
	return fmt.Errorf("wait for process group exit (pid %d): deadline exceeded after %s", j.pid, timeout)
}

func (j *windowsProcessJob) activeProcessesLocked() (uint32, error) {
	return ActiveJobProcesses(j.handle, j.pid)
}

// ActiveJobProcesses counts live processes in a job while the caller owns its handle.
func ActiveJobProcesses(handle windows.Handle, pid int) (uint32, error) {
	var info windowsJobAccounting
	if err := windows.QueryInformationJobObject(
		handle,
		windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	); err != nil {
		return 0, fmt.Errorf("procutil: query windows job for process %d: %w", pid, err)
	}
	return info.activeProcesses, nil
}

func (j *windowsProcessJob) close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.closeLocked()
}

func (j *windowsProcessJob) closeLocked() error {
	defer windowsProcessJobs.CompareAndDelete(j.pid, j)
	if j.closed {
		return nil
	}
	handle := j.handle
	j.handle = 0
	j.closed = true
	return closeWindowsHandle(handle, fmt.Sprintf("job for process %d", j.pid))
}

func waitForWindowsRootProcessExit(pid int, timeout time.Duration) error {
	if timeout <= 0 {
		if Alive(pid) {
			return fmt.Errorf("wait for process group exit (pid %d): deadline exceeded after %s", pid, timeout)
		}
		return nil
	}
	ticker := time.NewTicker(windowsJobPollInterval)
	defer ticker.Stop()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for Alive(pid) {
		select {
		case <-ticker.C:
		case <-deadline.C:
			return fmt.Errorf("wait for process group exit (pid %d): deadline exceeded after %s", pid, timeout)
		}
	}
	return nil
}
