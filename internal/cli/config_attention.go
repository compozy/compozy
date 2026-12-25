package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const configAttentionKey = "attention"

func attentionConfigSetPathKinds() map[string]configSetValueKind {
	return map[string]configSetValueKind{
		"attention.toasts": configSetBool,
		"attention.sound":  configSetBool,
		"attention.system": configSetBool,
	}
}

func applyAttentionConfigValue(cfg *compozyconfig.AttentionConfig, path []string, value any) error {
	if cfg == nil || len(path) != 2 || path[0] != configAttentionKey {
		return cliErrorf("cli: unsupported attention config path %q", strings.Join(path, "."))
	}
	switch path[1] {
	case "toasts":
		return assignConfigValue(path, value, &cfg.Toasts, "boolean")
	case "sound":
		return assignConfigValue(path, value, &cfg.Sound, "boolean")
	case "system":
		return assignConfigValue(path, value, &cfg.System, "boolean")
	default:
		return cliErrorf("cli: unsupported attention config path %q", strings.Join(path, "."))
	}
}

func assignConfigValue[T any](path []string, value any, target *T, want string) error {
	typed, ok := value.(T)
	if !ok {
		key := strings.Join(path, ".")
		return &cliContextError{render: func(format OutputFormat) string {
			const message = "cli: config set %q expects %s, got %T"
			return fmt.Sprintf(format.label(message), key, format.label(want), value)
		}}
	}
	*target = typed
	return nil
}

func settingsAttentionPayloadFromConfig(
	cfg compozyconfig.AttentionConfig,
) contract.UpdateSettingsAttentionPayload {
	return contract.UpdateSettingsAttentionPayload{
		Toasts: cfg.Toasts,
		Sound:  cfg.Sound,
		System: cfg.System,
	}
}
