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
	if installPath == runningPath && filepath.IsAbs(launchPath) && runningFile != nil {
		if info, err := os.Stat(launchPath); err == nil && os.SameFile(info, runningFile) {
			installPath = compozyupdate.RuntimeInstallPath(launchPath)
		}
	}
	return &runtimeInstall{runningPath: runningPath, runningFile: runningFile, installPath: installPath}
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
	r.probeRetryAt = time.Now().Add(30 * time.Second)
	return r.probedVersion
}

func probeInstalledVersion(ctx context.Context, path string) string {
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	// #nosec G204 -- the binary is this daemon's install path and the argument is fixed.
	command := exec.CommandContext(probeCtx, path, "--version")
	command.Env = procutil.FilteredDaemonEnv(nil)
	command.WaitDelay = time.Second
	output := &restartPreflightOutput{limit: 256}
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
