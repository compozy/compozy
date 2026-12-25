package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

const (
	launchLabel = "com.compozy.daemon"
	// launchdInProgress is EINPROGRESS, which launchctl returns as its exit code.
	launchdInProgress = 36
)

func (m *Manager) plistPath() string {
	return filepath.Join(m.operatorHome, "Library", "LaunchAgents", launchLabel+".plist")
}

func launchDomain() (string, error) {
	current, err := user.Current()
	if err != nil {
		return "", err
	}
	return "gui/" + current.Uid, nil
}

func (m *Manager) installMac(ctx context.Context) (Result, error) {
	domain, err := launchDomain()
	if err != nil {
		return Result{}, err
	}
	target := domain + "/" + launchLabel
	plist, err := m.plist()
	if err != nil {
		return Result{}, err
	}
	path := m.plistPath()
	if err := writeService(path, plist); err != nil {
		return Result{}, err
	}
	if _, err := m.command(ctx, "launchctl", "enable", target); err != nil {
		return Result{}, err
	}
	if err := m.restartMac(ctx, domain); err != nil {
		return Result{}, err
	}
	return m.statusMac(ctx)
}

func (m *Manager) restartMac(ctx context.Context, domain string) error {
	if err := m.stopMac(ctx, domain); err != nil {
		return err
	}
	_, err := m.command(ctx, "launchctl", "bootstrap", domain, m.plistPath())
	return err
}

func (m *Manager) stopMac(ctx context.Context, domain string) error {
	pid, err := m.unloadMac(ctx, domain)
	if err != nil {
		return err
	}
	return waitForLaunchdExit(ctx, pid)
}

// unloadMac removes the job from launchd and returns the PID that launchd asked to stop.
func (m *Manager) unloadMac(ctx context.Context, domain string) (int, error) {
	output, loaded, err := m.launchdJob(ctx, domain)
	if err != nil || !loaded {
		return 0, err
	}
	pid, err := launchdMainPID(output)
	if err != nil {
		return 0, err
	}
	_, err = m.command(ctx, "launchctl", "bootout", domain+"/"+launchLabel)
	// launchd reports a removal in progress while the daemon still shuts down.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == launchdInProgress {
		err = nil
	}
	return pid, err
}

func (m *Manager) plist() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString("<plist version=\"1.0\"><dict><key>Label</key><string>" + launchLabel + "</string>")
	b.WriteString("<key>RunAtLoad</key><true/><key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>")
	b.WriteString("<key>ProgramArguments</key><array><string>")
	if err := xml.EscapeText(&b, []byte(m.binary)); err != nil {
		return nil, err
	}
	b.WriteString("</string><string>daemon</string><string>start</string>")
	b.WriteString("<string>--foreground</string><string>--internal-service</string></array>")
	b.WriteString("<key>EnvironmentVariables</key><dict><key>COMPOZY_HOME</key><string>")
	if err := xml.EscapeText(&b, []byte(m.home)); err != nil {
		return nil, err
	}
	b.WriteString("</string>")
	if m.cloudURL != "" {
		b.WriteString("<key>COMPOZY_CLOUD_URL</key><string>")
		if err := xml.EscapeText(&b, []byte(m.cloudURL)); err != nil {
			return nil, err
		}
		b.WriteString("</string>")
	}
	b.WriteString("</dict></dict></plist>\n")
	return b.Bytes(), nil
}

func (m *Manager) uninstallMac(ctx context.Context) (Result, error) {
	present, err := installed(m.plistPath())
	result := Result{Manager: macManager, Installed: present}
	if err != nil || !present {
		return result, err
	}
	domain, err := launchDomain()
	if err != nil {
		return result, err
	}
	target := domain + "/" + launchLabel
	if _, err := m.command(ctx, "launchctl", "print", target); err == nil {
		if _, err := m.command(ctx, "launchctl", "bootout", target); err != nil {
			return result, err
		}
	}
	err = os.Remove(m.plistPath())
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return Result{Manager: macManager}, err
}

func (m *Manager) statusMac(ctx context.Context) (Result, error) {
	present, err := installed(m.plistPath())
	result := Result{Manager: macManager, Installed: present}
	if err != nil || !present {
		return result, err
	}
	result.MainPID, err = m.mainPIDMac(ctx)
	result.Running = result.MainPID > 0
	return result, err
}

type plistValue struct {
	XMLName  xml.Name
	Text     string       `xml:",chardata"`
	Children []plistValue `xml:",any"`
}

func (v plistValue) field(key string) plistValue {
	for i := 0; i+1 < len(v.Children); i += 2 {
		if entry := v.Children[i]; entry.XMLName.Local == "key" && entry.Text == key {
			return v.Children[i+1]
		}
	}
	return plistValue{}
}

func (m *Manager) registrationMac(ctx context.Context) (Registration, error) {
	data, err := os.ReadFile(m.plistPath())
	if errors.Is(err, os.ErrNotExist) {
		return Registration{}, nil
	}
	if err != nil {
		return Registration{}, fmt.Errorf("service: read LaunchAgent: %w", err)
	}
	if bytes.HasPrefix(data, []byte("bplist")) {
		output, err := m.command(ctx, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", m.plistPath())
		if err != nil {
			return Registration{}, err
		}
		data = []byte(output)
	}
	var plist struct {
		Settings plistValue `xml:"dict"`
	}
	if err := xml.Unmarshal(data, &plist); err != nil {
		return Registration{}, fmt.Errorf("service: read LaunchAgent configuration: %w", err)
	}
	if plist.Settings.field("EnvironmentVariables").field("COMPOZY_HOME").Text != m.home {
		return Registration{}, nil
	}
	domain, err := launchDomain()
	if err != nil {
		return Registration{}, err
	}
	output, err := m.command(ctx, "launchctl", "print-disabled", domain)
	if err != nil {
		return Registration{}, err
	}
	if launchdDisabled(output) {
		return Registration{OwnsHome: true}, nil
	}
	program := plist.Settings.field("Program").Text
	if program == "" {
		args := plist.Settings.field("ProgramArguments").Children
		if len(args) > 0 {
			program = args[0].Text
		}
	}
	return Registration{OwnsHome: true, Enabled: true, UsesBinary: m.usesLaunchPath(program)}, nil
}

func launchdDisabled(output string) bool {
	for line := range strings.Lines(output) {
		key, value, _ := strings.Cut(line, "=>")
		if strings.Trim(strings.TrimSpace(key), `"`) == launchLabel {
			state := strings.TrimSuffix(strings.TrimSpace(value), ";")
			return state == "disabled" || state == "true"
		}
	}
	return false
}

func (m *Manager) mainPIDMac(ctx context.Context) (int, error) {
	domain, err := launchDomain()
	if err != nil {
		return 0, err
	}
	output, loaded, err := m.launchdJob(ctx, domain)
	if err != nil || !loaded {
		return 0, err
	}
	return launchdMainPID(output)
}

func launchdMainPID(output string) (int, error) {
	for line := range strings.Lines(output) {
		if value, ok := strings.CutPrefix(line, "\tpid = "); ok {
			return strconv.Atoi(strings.TrimSpace(value))
		}
	}
	return 0, nil
}

func waitForLaunchdExit(ctx context.Context, pid int) error {
	ctx, cancel := context.WithTimeout(ctx, serviceCommandTimeout)
	defer cancel()
	ticks := time.NewTicker(100 * time.Millisecond)
	defer ticks.Stop()
	for procutil.Alive(pid) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("service: previous LaunchAgent process did not exit: %w", ctx.Err())
		case <-ticks.C:
		}
	}
	return nil
}

func (m *Manager) startMac(ctx context.Context) error {
	domain, err := launchDomain()
	if err != nil {
		return err
	}
	_, loaded, err := m.launchdJob(ctx, domain)
	if err != nil {
		return err
	}
	if loaded {
		_, err = m.command(ctx, "launchctl", "kickstart", domain+"/"+launchLabel)
	} else {
		_, err = m.command(ctx, "launchctl", "bootstrap", domain, m.plistPath())
	}
	return err
}

func (m *Manager) launchdJob(ctx context.Context, domain string) (string, bool, error) {
	output, err := m.command(ctx, "launchctl", "print", domain+"/"+launchLabel)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 113 {
		return "", false, nil
	}
	return output, err == nil, err
}
