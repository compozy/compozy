package config

import (
	"fmt"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

// LoadHookDeclarationsFile reads config-backed hooks from one concrete overlay
// without merging declarations from any other config layer.
func LoadHookDeclarationsFile(path string) ([]hookspkg.HookDecl, error) {
	overlay, err := loadConfigOverlayFile(path)
	if err != nil {
		return nil, err
	}
	declarations := make([]hookspkg.HookDecl, 0, len(overlay.Hooks.Declarations))
	for index := range overlay.Hooks.Declarations {
		decl, err := overlay.Hooks.Declarations[index].toHookDecl(hookspkg.HookSourceConfig, "")
		if err != nil {
			return nil, fmt.Errorf("hooks.declarations[%d]: %w", index, err)
		}
		declarations = append(declarations, decl)
	}
	return declarations, nil
}

// ProjectHookDigest reads the last declaration in the same overlay that the writer will edit.
func (e *OverlayEditor) ProjectHookDigest(name string) (string, error) {
	overlay, err := loadConfigOverlayBytes(e.content, e.source)
	if err != nil {
		return "", err
	}
	for i := len(overlay.Hooks.Declarations) - 1; i >= 0; i-- {
		raw := &overlay.Hooks.Declarations[i]
		if strings.TrimSpace(raw.Name) != name {
			continue
		}
		decl, err := raw.toHookDecl(hookspkg.HookSourceConfig, "")
		if err != nil {
			return "", fmt.Errorf("%s: hooks.declarations[%d]: %w", e.source, i, err)
		}
		return ProjectHookDigest(decl), nil
	}
	return "", nil
}
