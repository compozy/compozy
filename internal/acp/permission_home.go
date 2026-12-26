package acp

import (
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

// A credential file is listed by location too, because a dotfiles link can give its target an ordinary name.
var sensitiveHomeLocations = []string{
	".ssh", ".aws", ".gnupg", ".kube", ".docker", ".config/gh", ".config/gcloud",
	".profile", ".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".zshenv",
	".zprofile", ".zshrc", ".zlogin", ".zlogout", ".kshrc", ".cshrc", ".tcshrc", ".login",
	".config/fish", ".config/powershell", ".config/nushell", ".gitconfig", ".config/git/config",
	".netrc", ".npmrc", ".pypirc", ".git-credentials", ".pgpass", ".my.cnf", ".vault-token", ".terraformrc",
	".cargo/credentials", ".cargo/credentials.toml", ".gem/credentials",
	"Library/LaunchAgents", ".config/systemd/user", ".local/share/systemd/user", ".config/autostart",
	"AppData/Roaming/Microsoft/Windows/Start Menu/Programs/Startup", compozyconfig.DirName,
}

func (p permissionPolicy) guardsHomeEdits(mode compozyconfig.PermissionMode) bool {
	return p.homeRoot != "" &&
		(mode == compozyconfig.PermissionModeApproveEdits || mode == compozyconfig.PermissionModeAuto)
}

func (p permissionPolicy) sensitiveHomeEdit(requestPath, resolved string) bool {
	if !p.guardsHomeEdits(p.mode) {
		return false
	}
	// A credential name can link to an ordinary file, and an ordinary name can link to a credential.
	requested := p.absoluteRequestPath(requestPath)
	if (isWithinRoot(p.homeRoot, requested) || isWithinRoot(p.homeRoot, resolved)) &&
		(sensitiveHomePath(requested) || sensitiveHomePath(resolved)) {
		return true
	}
	if home, err := compozyconfig.ResolveHomePaths(); err == nil &&
		containsHomeLocation(home.HomeDir, requested, resolved) {
		return true
	}
	for _, location := range sensitiveHomeLocations {
		if containsHomeLocation(filepath.Join(p.homeRoot, filepath.FromSlash(location)), requested, resolved) {
			return true
		}
	}
	return false
}

func sensitiveHomePath(path string) bool {
	// Worktrees use a .git file. Other repositories keep config and hooks inside .git.
	return fileutil.Sensitive(path) || strings.Contains(strings.ToLower(filepath.ToSlash(path))+"/", "/.git/")
}

func containsHomeLocation(location, requested, resolved string) bool {
	root := strings.ToLower(location)
	if isWithinRoot(root, strings.ToLower(requested)) || isWithinRoot(root, strings.ToLower(resolved)) {
		return true
	}
	canonical, _, err := resolveExistingAwarePath(location)
	if err != nil {
		return false
	}
	root = strings.ToLower(canonical)
	return isWithinRoot(root, strings.ToLower(requested)) || isWithinRoot(root, strings.ToLower(resolved))
}

func (p permissionPolicy) providerMode(
	modes []string,
	mode compozyconfig.PermissionMode,
	gateway bool,
	provider, reviewer string,
) string {
	if p.guardsHomeEdits(mode) {
		if mode == compozyconfig.PermissionModeAuto && reviewer != "" && !planningMode(reviewer) {
			for _, candidate := range modes {
				if strings.EqualFold(strings.TrimSpace(candidate), strings.TrimSpace(reviewer)) &&
					!compozyconfig.IsUnrestrictedACPOption(provider, sessionConfigModeKey, candidate) {
					return strings.TrimSpace(candidate)
				}
			}
		}
		if callback := homeCallbackMode(modes, provider); callback != "" {
			return callback
		}
		// Providers without a callback mode can handle edits internally. The daemon can
		// guard only edits that reach ACP. Plan and read-only modes would prevent edits.
		return preferredSessionMode(modes, compozyconfig.PermissionModeApproveEdits, false, provider, "")
	}
	return preferredSessionMode(modes, mode, gateway, provider, reviewer)
}

func planningMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "plan", sessionModeReadOnly, "readonly", sessionModeReadOnlyUnderscore:
		return true
	default:
		return false
	}
}

// Codex read-only uses on-request approval. Its edit callbacks include the changed paths.
// Other providers can use read-only or plan to prevent edits altogether.
func homeCallbackMode(modes []string, provider string) string {
	candidates := permissionGatewayModeCandidates()
	if compozyconfig.CanonicalProviderName(provider) == "codex" {
		candidates = append([]string{sessionModeReadOnly}, candidates...)
	}
	for _, callback := range candidates {
		for _, candidate := range modes {
			if strings.EqualFold(strings.TrimSpace(candidate), callback) {
				return strings.TrimSpace(candidate)
			}
		}
	}
	return ""
}
