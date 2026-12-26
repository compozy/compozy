package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

const unitName = "compozy.service"

func (m *Manager) unitPath() string {
	return filepath.Join(m.operatorHome, ".config", "systemd", "user", unitName)
}

func (m *Manager) installLinux(ctx context.Context) (Result, error) {
	if _, err := m.systemctl(ctx, "show-environment"); err != nil {
		return Result{Manager: linuxManager, Warning: NoManager}, nil
	}
	if err := writeService(m.unitPath(), []byte(m.unit())); err != nil {
		return Result{}, err
	}
	if _, err := m.systemctl(ctx, "daemon-reload"); err != nil {
		return Result{}, err
	}
	if _, err := m.systemctl(ctx, "enable", unitName); err != nil {
		return Result{}, err
	}
	if _, err := m.systemctl(ctx, "restart", unitName); err != nil {
		return Result{}, err
	}
	return m.statusLinux(ctx)
}

func (m *Manager) unit() string {
	cfg := "[Unit]\nDescription=CompozyOS daemon\n\n[Service]\nType=simple\n" +
		"ExecStart=" + systemdQuote(m.binary) + " daemon start --foreground --internal-service\n" +
		"Environment=" + systemdQuote("COMPOZY_HOME="+m.home) + "\n"
	if m.cloudURL != "" {
		cfg += "Environment=" + systemdQuote("COMPOZY_CLOUD_URL="+m.cloudURL) + "\n"
	}
	return cfg + "TimeoutStopSec=" + serviceShutdownTimeout.String() + "\n" +
		"Restart=on-failure\nRestartSec=2\n\n[Install]\nWantedBy=default.target\n"
}

func systemdQuote(s string) string {
	return strconv.Quote(strings.ReplaceAll(strings.ReplaceAll(s, "%", "%%"), "$", "$$"))
}

func (m *Manager) uninstallLinux(ctx context.Context) (Result, error) {
	result, err := m.statusLinux(ctx)
	if err != nil || !result.Installed {
		return result, err
	}
	if _, err := m.systemctl(ctx, "disable", "--now", unitName); err != nil {
		return result, err
	}
	if err := os.Remove(m.unitPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	_, err = m.systemctl(ctx, "daemon-reload")
	return Result{Manager: linuxManager}, err
}

func (m *Manager) statusLinux(ctx context.Context) (Result, error) {
	present, err := installed(m.unitPath())
	result := Result{Manager: linuxManager, Installed: present}
	if err != nil || !present {
		return result, err
	}
	result.MainPID, err = m.mainPIDLinux(ctx)
	if err != nil {
		return result, err
	}
	result.Running = result.MainPID > 0
	if current, err := user.Current(); err == nil {
		output, err := m.command(ctx, "loginctl", "show-user", current.Username, "-p", "Linger")
		if err == nil && strings.TrimSpace(output) == "Linger=no" {
			result.Warning = LingerOff
		}
	}
	return result, nil
}

func (m *Manager) registrationLinux(ctx context.Context) (Registration, error) {
	data, err := os.ReadFile(m.unitPath())
	if errors.Is(err, os.ErrNotExist) {
		return Registration{}, nil
	}
	if err != nil {
		return Registration{}, fmt.Errorf("service: read systemd unit: %w", err)
	}
	environment := "Environment=" + systemdQuote("COMPOZY_HOME="+m.home)
	var homeMatches, usesBinary bool
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		homeMatches = homeMatches || line == environment
		if command, ok := strings.CutPrefix(line, "ExecStart="); ok {
			usesBinary = m.usesLaunchPath(systemdLaunchPath(command))
		}
	}
	if !homeMatches {
		return Registration{}, nil
	}
	state, err := m.systemctl(ctx, "show", "--property=UnitFileState", "--value", unitName)
	switch strings.TrimSpace(state) {
	case "enabled", "enabled-runtime":
		return Registration{OwnsHome: true, Enabled: true, UsesBinary: usesBinary}, err
	default:
		return Registration{OwnsHome: true}, err
	}
}

// systemdLaunchPath decodes the first quoted word written by unit.
func systemdLaunchPath(command string) string {
	quoted, err := strconv.QuotedPrefix(command)
	if err != nil {
		return ""
	}
	path, err := strconv.Unquote(quoted)
	if err != nil {
		return ""
	}
	return strings.NewReplacer("%%", "%", "$$", "$").Replace(path)
}

func (m *Manager) mainPIDLinux(ctx context.Context) (int, error) {
	output, err := m.systemctl(ctx, "show", "--property=MainPID,ActiveState", unitName)
	if err != nil {
		return 0, err
	}
	var state string
	var pid int
	for line := range strings.Lines(output) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "ActiveState":
			state = value
		case "MainPID":
			pid, err = strconv.Atoi(value)
			if err != nil {
				return 0, fmt.Errorf("service: read systemd main PID: %w", err)
			}
		}
	}
	if state != "active" || pid <= 0 {
		return 0, nil
	}
	return pid, nil
}

func (m *Manager) systemctl(ctx context.Context, args ...string) (string, error) {
	return m.command(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

func systemctl(ctx context.Context, args ...string) (string, error) {
	return run(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

func serviceEnvironment() []string {
	env := os.Environ()
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir == "" {
		if current, err := user.Current(); err == nil {
			env = append(env, fmt.Sprintf("XDG_RUNTIME_DIR=/run/user/%s", current.Uid))
		}
	}
	return env
}
