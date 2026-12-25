//go:build windows

package procutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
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

	// CREATE_NEW_PROCESS_GROUP keeps Ctrl+C of the launcher away from the daemon.
	// CREATE_NO_WINDOW gives the daemon its own console without a window, because
	// Windows ends every process of a console that closes. Unix uses Setsid for
	// both. HideWindow stays off: this launch also starts the desktop app.
	process, err := startDetachedProcess(binary, launchArgv(binary, req.Args), &os.ProcAttr{
		Env:   launchSandbox(req.Sandbox),
		Files: []*os.File{stdinFile, logFile, logFile},
		Sys: &syscall.SysProcAttr{
			CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
		},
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
	killErr := process.Kill()
	_, waitErr := process.Wait()
	return errors.Join(killErr, waitErr)
}
