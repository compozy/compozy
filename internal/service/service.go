// Package service manages the per-user daemon service.
package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

const (
	linuxPlatform          = "linux"
	darwinPlatform         = "darwin"
	linuxManager           = "systemd --user"
	macManager             = "launchd"
	LingerOff              = "linger_off"
	NoManager              = "no_service_manager"
	serviceCommandTimeout  = 20 * time.Second
	serviceShutdownTimeout = 90 * time.Second

	InstallOwnerFlag = "require-owner"
	ConflictExitCode = 75
	NotReadyExitCode = 76
	ConflictMessage  = "Quit the desktop app on the host. If its daemon still runs, run 'compozy daemon stop'. Then retry"
)

var ErrDaemonConflict = errors.New("cli: a daemon outside the user service owns this home. " + ConflictMessage)

type Result struct {
	Manager   string `json:"manager"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Warning   string `json:"warning,omitempty"`
	MainPID   int    `json:"-"`
}

type Registration struct {
	// OwnsHome reports a service definition for this home, although the manager can have it disabled.
	OwnsHome   bool
	Enabled    bool
	UsesBinary bool
}

type Manager struct {
	home, operatorHome, binary, platform, cloudURL string
	command                                        func(context.Context, string, ...string) (string, error)
}

func New(paths config.HomePaths, executable string) (*Manager, error) {
	home, err := config.ResolveOperatorHomeDir(paths)
	if err != nil {
		return nil, err
	}
	binary, err := executablePath(executable)
	if err != nil {
		return nil, err
	}
	return &Manager{home: paths.HomeDir, operatorHome: home, binary: binary,
		platform: runtime.GOOS, cloudURL: os.Getenv("COMPOZY_CLOUD_URL"), command: run}, nil
}

func executablePath(executable string) (string, error) {
	if filepath.IsAbs(executable) {
		return filepath.Clean(executable), nil
	}
	if strings.ContainsRune(executable, os.PathSeparator) {
		return filepath.Abs(executable)
	}
	return exec.LookPath(executable)
}

func (m *Manager) requireServiceHome(ctx context.Context) error {
	var path string
	switch m.platform {
	case linuxPlatform:
		path = m.unitPath()
	case darwinPlatform:
		path = m.plistPath()
	default:
		return nil
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	registration, err := m.Registration(ctx)
	if err != nil {
		return err
	}
	if !registration.OwnsHome {
		return errors.New("service: the registered service does not match COMPOZY_HOME. Select the original home first")
	}
	return nil
}

func (m *Manager) Install(ctx context.Context) (Result, error) {
	if err := m.requireServiceHome(ctx); err != nil {
		return Result{}, err
	}
	switch m.platform {
	case linuxPlatform:
		return m.installLinux(ctx)
	case darwinPlatform:
		return m.installMac(ctx)
	default:
		return Result{Warning: NoManager}, nil
	}
}

func (m *Manager) Uninstall(ctx context.Context) (Result, error) {
	if err := m.requireServiceHome(ctx); err != nil {
		return Result{}, err
	}
	switch m.platform {
	case linuxPlatform:
		return m.uninstallLinux(ctx)
	case darwinPlatform:
		return m.uninstallMac(ctx)
	default:
		return Result{Warning: NoManager}, nil
	}
}

func (m *Manager) Status(ctx context.Context) (Result, error) {
	switch m.platform {
	case linuxPlatform:
		return m.statusLinux(ctx)
	case darwinPlatform:
		return m.statusMac(ctx)
	default:
		return Result{Warning: NoManager}, nil
	}
}

func (m *Manager) Registration(ctx context.Context) (Registration, error) {
	switch m.platform {
	case linuxPlatform:
		return m.registrationLinux(ctx)
	case darwinPlatform:
		return m.registrationMac(ctx)
	default:
		return Registration{}, nil
	}
}

func (m *Manager) MainPID(ctx context.Context) (int, error) {
	switch m.platform {
	case linuxPlatform:
		return m.mainPIDLinux(ctx)
	case darwinPlatform:
		return m.mainPIDMac(ctx)
	default:
		return 0, nil
	}
}

func (m *Manager) Start(ctx context.Context) error {
	switch m.platform {
	case linuxPlatform:
		_, err := m.systemctl(ctx, "start", unitName)
		return err
	case darwinPlatform:
		return m.startMac(ctx)
	default:
		return errors.New("service: no supported user service manager")
	}
}

// Stop asks the manager to stop the daemon and keep it stopped until the next login or Start. A signal
// alone does not: launchd starts its job again on each exit. The caller waits for the process to exit.
func (m *Manager) Stop(ctx context.Context) error {
	switch m.platform {
	case linuxPlatform:
		// A blocking stop outlasts the command timeout when the daemon drains active turns.
		_, err := m.systemctl(ctx, "--no-block", "stop", unitName)
		return err
	case darwinPlatform:
		domain, err := launchDomain()
		if err != nil {
			return err
		}
		_, err = m.unloadMac(ctx, domain)
		return err
	default:
		return errors.New("service: no supported user service manager")
	}
}

func (m *Manager) usesLaunchPath(path string) bool {
	if path == m.binary {
		return true
	}
	if !filepath.IsAbs(path) {
		return false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	binary, err := filepath.EvalSymlinks(m.binary)
	return err == nil && target == binary
}

func writeService(path string, contents []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("service: create directory for %q: %w", path, err)
	}
	if err := fileutil.AtomicWriteFile(path, contents, 0o600); err != nil {
		return fmt.Errorf("service: write %q: %w", path, err)
	}
	return nil
}

func installed(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func run(ctx context.Context, program string, args ...string) (string, error) {
	timeout := serviceCommandTimeout
	if program == "systemctl" && (slices.Contains(args, "restart") || slices.Contains(args, "--now")) {
		timeout = serviceShutdownTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// #nosec G204 -- callers use fixed service-manager programs and structured arguments.
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = serviceEnvironment()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w", program, strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}
