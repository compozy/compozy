package acp

import (
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

var sensitiveHomeLocations = []string{
	".ssh", ".aws", ".gnupg", ".kube", ".docker", ".config/gh", ".config/gcloud",
	".profile", ".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".zshenv",
	".zprofile", ".zshrc", ".zlogin", ".zlogout", ".kshrc", ".cshrc", ".tcshrc", ".login",
	".config/fish", ".config/powershell", ".config/nushell", ".gitconfig", ".config/git/config",
	"Library/LaunchAgents", ".config/systemd/user", ".local/share/systemd/user", ".config/autostart",
	"AppData/Roaming/Microsoft/Windows/Start Menu/Programs/Startup", compozyconfig.DirName,
}

func (p permissionPolicy) guardsHomeEdits(mode compozyconfig.PermissionMode) bool {
	return p.homeRoot != "" && (mode == compozyconfig.PermissionModeApproveEdits || mode == compozyconfig.PermissionModeAuto)
}

func (p permissionPolicy) sensitiveHomeEdit(path string) bool {
	if !p.guardsHomeEdits(p.mode) {
		return false
	}
	if fileutil.Sensitive(path) {
		return true
	}
	if home, err := compozyconfig.ResolveHomePaths(); err == nil && containsHomeLocation(home.HomeDir, path) {
		return true
	}
	for _, location := range sensitiveHomeLocations {
		if containsHomeLocation(filepath.Join(p.homeRoot, filepath.FromSlash(location)), path) {
			return true
		}
	}
	return false
}

func containsHomeLocation(location, path string) bool {
	if isWithinRoot(strings.ToLower(location), strings.ToLower(path)) {
		return true
	}
	resolved, err := filepath.EvalSymlinks(location)
	return err == nil && isWithinRoot(strings.ToLower(resolved), strings.ToLower(path))
}

func (p permissionPolicy) providerMode(modes []string, mode compozyconfig.PermissionMode, gateway bool, provider, reviewer string) string {
	if p.guardsHomeEdits(mode) {
		if mode == compozyconfig.PermissionModeAuto && reviewer != "" {
			for _, candidate := range modes {
				if strings.EqualFold(strings.TrimSpace(candidate), strings.TrimSpace(reviewer)) &&
					!compozyconfig.IsUnrestrictedACPOption(provider, sessionConfigModeKey, candidate) {
					return strings.TrimSpace(candidate)
				}
			}
		}
		return preferredSessionMode(modes, compozyconfig.PermissionModeApproveReads, true, provider, "")
	}
	return preferredSessionMode(modes, mode, gateway, provider, reviewer)
}
