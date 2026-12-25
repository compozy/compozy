//go:build !windows

package procutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
)

func spawnDetachedLoggedProcess(
	ctx context.Context,
	req DetachedLaunchRequest,
) (*DetachedProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	binary, err := resolveLaunchBinary(req.Binary)
	if err != nil {
		return nil, err
	}
	logFile, err := OpenBoundedLog(req.LogPath)
	if err != nil {
		return nil, err
	}

	logInfo, err := logFile.Stat()
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("procutil: stat log %q: %w", req.LogPath, err),
			closeDetachedLaunchHandles(nil, logFile, req.LogPath),
		)
	}

	stdinFile, err := os.Open(os.DevNull)
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("procutil: open %q: %w", os.DevNull, err),
			closeDetachedLaunchHandles(nil, logFile, req.LogPath),
		)
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, closeDetachedLaunchHandles(stdinFile, logFile, req.LogPath))
	}

	process, err := startDetachedProcess(binary, launchArgv(binary, req.Args), &os.ProcAttr{
		Env:   launchSandbox(req.Sandbox),
		Files: []*os.File{stdinFile, logFile, logFile},
		// A detached daemon must leave the launcher's session as well as its
		// process group. Setpgid alone still lets an SSH session hang up the
		// daemon after the remote start command exits.
		Sys: &syscall.SysProcAttr{Setsid: true},
	})
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("procutil: spawn detached process: %w", err),
			closeDetachedLaunchHandles(stdinFile, logFile, req.LogPath),
		)
	}
	if err := closeDetachedLaunchHandles(stdinFile, logFile, req.LogPath); err != nil {
		return nil, errors.Join(err, cleanupStartedDetachedProcess(process))
	}

	return newDetachedProcess(process, req.LogPath, logInfo.Size()), nil
}

func cleanupStartedDetachedProcess(process *os.Process) error {
	if process == nil || process.Pid <= 0 {
		return nil
	}
	signalErr := SignalProcessGroupID(process.Pid, syscall.SIGKILL)
	_, waitErr := process.Wait()
	drainErr := WaitForProcessGroupIDExit(process.Pid, processGroupDrainDeadline)
	return joinProcessGroupKillResult(signalErr, errors.Join(waitErr, drainErr))
}
