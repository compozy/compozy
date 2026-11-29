package daemon

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/procutil"
	compozyupdate "github.com/compozy/compozy/internal/update"
)

const (
	installedVersionProbeTimeout   = 2 * time.Second
	installedVersionProbeWaitDelay = time.Second
	installedVersionProbeRetry     = 30 * time.Second
	installedVersionProbeLimit     = 256
)

// runtimeInstall keeps the launch path and file identity from before any update.
type runtimeInstall struct {
	runningPath string
	runningFile os.FileInfo
	installPath string

	mu            sync.Mutex
	probedFile    os.FileInfo
	probedVersion string
	probeRetryAt  time.Time
}

func newRuntimeInstall(runningPath, launchPath string, runningFile os.FileInfo) *runtimeInstall {
	installPath := compozyupdate.RuntimeInstallPath(runningPath)
	if installPath == runningPath && runningFile != nil {
		if launch := matchingLaunchPath(launchPath, runningFile); launch != "" {
			installPath = compozyupdate.RuntimeInstallPath(launch)
		}
	}
	return &runtimeInstall{runningPath: runningPath, runningFile: runningFile, installPath: installPath}
}

func matchingLaunchPath(launchPath string, runningFile os.FileInfo) string {
	path, err := exec.LookPath(launchPath)
	if err != nil && !errors.Is(err, exec.ErrDot) {
		return ""
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	info, err := statResolvedExecutable(absolute)
	if err != nil || !os.SameFile(info, runningFile) {
		return ""
	}
	return absolute
}

func statResolvedExecutable(path string) (os.FileInfo, error) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(target))
	if err != nil {
		return nil, err
	}
	info, statErr := root.Stat(filepath.Base(target))
	return info, errors.Join(statErr, root.Close())
}

func currentExecutableFile(path string) os.FileInfo {
	if runtime.GOOS == "linux" {
		if info, err := os.Stat("/proc/self/exe"); err == nil {
			return info
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return info
}

func (d *Daemon) installedExecutable() (string, error) {
	path, err := d.executable()
	if err != nil {
		return "", err
	}
	if d.runtimeInstall != nil && d.runtimeInstall.runningPath == path {
		return d.runtimeInstall.installPath, nil
	}
	return compozyupdate.RuntimeInstallPath(path), nil
}

// RuntimeRestartStatus reports a displaced executable and the available replacement.
func (d *Daemon) RuntimeRestartStatus(ctx context.Context) *contract.RuntimeRestartPayload {
	if d.runtimeInstall == nil {
		return nil
	}
	return d.runtimeInstall.restartStatus(ctx)
}

func (r *runtimeInstall) restartStatus(ctx context.Context) *contract.RuntimeRestartPayload {
	_, runningErr := os.Stat(r.runningPath)
	missing := errors.Is(runningErr, os.ErrNotExist)
	backup := compozyupdate.RuntimeInstallPath(r.runningPath) != r.runningPath
	installed, err := os.Stat(r.installPath)
	if err != nil || !installed.Mode().IsRegular() {
		if missing || backup {
			return &contract.RuntimeRestartPayload{}
		}
		return nil
	}
	if !missing && !backup && (r.runningFile == nil || sameExecutableFile(r.runningFile, installed)) {
		return nil
	}
	if _, err := exec.LookPath(r.installPath); err != nil {
		return &contract.RuntimeRestartPayload{}
	}
	return &contract.RuntimeRestartPayload{
		ReplacementAvailable: true,
		InstalledVersion:     r.installedVersion(ctx, installed),
	}
}

func sameExecutableFile(first, second os.FileInfo) bool {
	return os.SameFile(first, second) && first.Size() == second.Size() && first.ModTime().Equal(second.ModTime())
}

func (r *runtimeInstall) installedVersion(ctx context.Context, installed os.FileInfo) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.probedFile != nil && sameExecutableFile(r.probedFile, installed) &&
		(r.probedVersion != "" || time.Now().Before(r.probeRetryAt)) {
		return r.probedVersion
	}
	r.probedFile = installed
	r.probedVersion = probeInstalledVersion(ctx, r.installPath)
	r.probeRetryAt = time.Now().Add(installedVersionProbeRetry)
	return r.probedVersion
}

func probeInstalledVersion(ctx context.Context, path string) string {
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), installedVersionProbeTimeout)
	defer cancel()
	// #nosec G204 -- the binary is this daemon's install path and the argument is fixed.
	command := exec.CommandContext(probeCtx, path, "--version")
	command.Env = procutil.FilteredDaemonEnv(nil)
	command.WaitDelay = installedVersionProbeWaitDelay
	output := &restartPreflightOutput{limit: installedVersionProbeLimit}
	command.Stdout = output
	if err := command.Run(); err != nil || output.truncated {
		return ""
	}
	fields := strings.Fields(string(output.data))
	if len(fields) != 2 || fields[0] != "compozy" {
		return ""
	}
	return fields[1]
}
