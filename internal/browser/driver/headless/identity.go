package headless

import (
	"context"
	"errors"
	"runtime"
	"strings"
)

const overrideUserAgent = "Emulation.setUserAgentOverride"

type browserVersion struct {
	Product   string `json:"product"`
	UserAgent string `json:"userAgent"`
}

// The operator can supply another Chromium binary. Its product version is
// authoritative even if the user agent contains only the major version.
func (v browserVersion) identity() (map[string]any, error) {
	_, version, ok := strings.Cut(v.Product, "/")
	major, _, dotted := strings.Cut(version, ".")
	const marker = "(KHTML, like Gecko)"
	prefix, _, found := strings.Cut(v.UserAgent, marker)
	if !ok || !dotted || major == "" || !found || strings.Trim(version, "0123456789.") != "" {
		return nil, errors.New("the Chromium browser did not report its version and platform")
	}
	platform := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[runtime.GOOS]
	architecture := "x86"
	if runtime.GOARCH == "arm64" {
		architecture = "arm"
	}
	brands := func(ver string) []map[string]string {
		return []map[string]string{{"brand": "Chromium", "version": ver}}
	}
	return map[string]any{
		"userAgent": prefix + marker + " Chrome/" + version + " Safari/537.36",
		"userAgentMetadata": map[string]any{
			"brands": brands(major), "fullVersionList": brands(version), "fullVersion": version,
			"platform": platform, "platformVersion": "", "architecture": architecture,
			"model": "", "mobile": false, "bitness": "64",
		},
	}, nil
}

func (d *Driver) configureIdentity(ctx context.Context) error {
	var version browserVersion
	if err := d.proc.client.Call(ctx, "", 0, "Browser.getVersion", nil, &version); err != nil {
		return err
	}
	identity, err := version.identity()
	if err != nil {
		return err
	}
	d.identity = identity
	return nil
}

func (d *Driver) pageSession(session string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return session == d.root || d.pages[session]
}
