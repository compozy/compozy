package headless

import (
	"errors"
	"strings"
)

var (
	ErrUnsupportedPlatform = errors.New("browser_unsupported_platform")
	ErrHostSetupRequired   = errors.New("browser_host_setup_required")
)

const RemediationCommand = "compozy browser setup"

type HostFailure struct {
	Reason             string
	RemediationCommand string
}

var _ error = (*HostFailure)(nil)

func (e *HostFailure) Error() string {
	return ErrHostSetupRequired.Error() + ": " + e.Reason + ". Run " + e.RemediationCommand + "."
}
func (e *HostFailure) Unwrap() error { return ErrHostSetupRequired }

// ClassifyHostFailure accepts Chromium stderr or ldd output. It never returns raw host output.
func ClassifyHostFailure(goos, arch string, uid int, output string) error {
	if _, ok := archives[goos+"/"+arch]; !ok {
		return ErrUnsupportedPlatform
	}
	if goos != "linux" {
		return nil
	}
	msg := strings.ToLower(output)
	var reason string
	switch {
	case strings.Contains(msg, "error while loading shared libraries"), strings.Contains(msg, "=> not found"):
		reason = "Chromium requires missing shared libraries"
	case uid == 0, strings.Contains(msg, "running as root without --no-sandbox"):
		reason = "Run Chromium as a nonroot user"
	case strings.Contains(msg, "apparmor"),
		strings.Contains(msg, "userns"),
		strings.Contains(msg, "no usable sandbox"),
		strings.Contains(msg, "failed to move to new namespace"):
		reason = "The host blocks Chromium user namespaces"
	default:
		return nil
	}
	return &HostFailure{reason, RemediationCommand}
}
