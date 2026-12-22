package settings

import (
	"context"
	"errors"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const pathProviderAdaptersAutoUpdate = "provider_adapters.auto_update"

// ProviderAdaptersSection exposes the managed ACP adapter policy.
type ProviderAdaptersSection struct {
	Config compozyconfig.ProviderAdaptersConfig
}

func (s *service) updateProviderAdaptersSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.ProviderAdapters == nil {
		return MutationResult{}, validationError(errors.New("settings: provider-adapters section payload is required"))
	}
	desired := *req.ProviderAdapters
	changed := diffProviderAdaptersSettings(cfg.ProviderAdapters, desired)
	return s.updateConfigSection(ctx, req.Section, changed, target, func(editor *compozyconfig.OverlayEditor) error {
		return editor.SetTable([]string{compozyconfig.ProviderAdaptersConfigKey}, map[string]any{
			"auto_update": desired.AutoUpdate,
		})
	})
}

func diffProviderAdaptersSettings(current, desired compozyconfig.ProviderAdaptersConfig) []string {
	if current.AutoUpdate == desired.AutoUpdate {
		return nil
	}
	return []string{pathProviderAdaptersAutoUpdate}
}
