package settings

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

func normalizeHookDeclaration(name string, declaration hookspkg.HookDecl) (hookspkg.HookDecl, error) {
	normalized := cloneHookDecl(declaration)
	normalized.Name = strings.TrimSpace(normalized.Name)
	if normalized.Name == "" {
		normalized.Name = name
	}
	if normalized.Name != name {
		return hookspkg.HookDecl{}, validationError(fmt.Errorf(
			"settings: hook payload name %q does not match request name %q",
			normalized.Name,
			name,
		))
	}
	if err := hookspkg.ValidateHookDecl(normalized); err != nil {
		return hookspkg.HookDecl{}, validationError(fmt.Errorf("settings: validate hook %q: %w", name, err))
	}
	return normalized, nil
}

func hookMatcherMap(declaration hookspkg.HookDecl) map[string]any {
	return compozyconfig.HookMatcherOverlayValues(declaration.Matcher)
}

func hookExecutorMap(declaration hookspkg.HookDecl) map[string]any {
	values := map[string]any{}
	if declaration.ExecutorKind != "" {
		values["kind"] = string(declaration.ExecutorKind)
	}
	if strings.TrimSpace(declaration.Command) != "" {
		values["command"] = declaration.Command
	}
	if len(declaration.Args) > 0 {
		values["args"] = append([]string(nil), declaration.Args...)
	}
	if len(declaration.Env) > 0 {
		values[settingsCredentialSourceEnv] = cloneStringMap(declaration.Env)
	}
	if len(declaration.SecretEnv) > 0 {
		values["secret_env"] = cloneStringMap(declaration.SecretEnv)
	}
	return values
}

func mcpAuthMap(auth compozyconfig.MCPAuthConfig) map[string]any {
	values := map[string]any{}
	if auth.Registration != "" {
		values["registration"] = string(auth.Registration)
	}
	if strings.TrimSpace(auth.IssuerURL) != "" {
		values["issuer_url"] = strings.TrimSpace(auth.IssuerURL)
	}
	if strings.TrimSpace(auth.ClientID) != "" {
		values["client_id"] = strings.TrimSpace(auth.ClientID)
	}
	if strings.TrimSpace(auth.ClientSecretRef) != "" {
		values["client_secret_ref"] = strings.TrimSpace(auth.ClientSecretRef)
	}
	if len(auth.Scopes) > 0 {
		values["scopes"] = append([]string(nil), auth.Scopes...)
	}
	return values
}

// providerLaunchAvailable reports resolvability of the command the start path would launch.
func (s *service) providerLaunchAvailable(name string, provider compozyconfig.ProviderConfig) bool {
	if provider.CommandIsBuiltin && compozyconfig.CanonicalProviderName(name) == "opencode" {
		_, err := s.commandLookPath("opencode")
		if err == nil {
			return true
		}
		if !errors.Is(err, exec.ErrNotFound) {
			return false
		}
		_, err = s.commandLookPath("npx")
		return err == nil
	}
	return s.commandAvailable(provider.Command)
}

func (s *service) commandAvailable(command string) bool {
	binary := firstCommandToken(command)
	if binary == "" {
		return false
	}
	_, err := s.commandLookPath(binary)
	return err == nil
}

func firstCommandToken(command string) string {
	fields := strings.Fields(strings.TrimSpace(command))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (s *service) envPresent(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return false
	}
	value, ok := s.lookupEnv(trimmed)
	return ok && strings.TrimSpace(value) != ""
}

func workspaceMCPSidecarPath(root string) string {
	return filepath.Join(strings.TrimSpace(root), compozyconfig.DirName, compozyconfig.MCPJSONName)
}
