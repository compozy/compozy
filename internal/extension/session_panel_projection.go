package extensionpkg

import (
	"fmt"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
)

type SessionPanelContribution struct {
	Panel        extensionprotocol.SessionPanelManifest
	Extension    string
	Healthy      bool
	Tools        map[string]bool
	OperatorOnly map[string]bool
}

// SessionPanels projects enabled panel declarations even while their provider is unhealthy.
func (m *Manager) SessionPanels(workspaceID string, profile ProfileLens) ([]SessionPanelContribution, error) {
	profile = profile.normalize()
	if !profile.valid() {
		return nil, fmt.Errorf("extension: session panel profile id and name are required")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	instances, err := m.contributionInstancesLocked(workspaceID, profile, false, func(resources ResourcesConfig) bool {
		return len(resources.SessionPanels) != 0
	})
	if err != nil {
		return nil, err
	}
	var result []SessionPanelContribution
	for _, instance := range instances {
		extension := instance.extension
		status := m.statusLocked(extension)
		tools, err := ResolveManifestToolDescriptors(extension.manifest)
		if err != nil {
			return nil, err
		}
		visible := make(map[string]bool)
		restricted := make(map[string]bool)
		for i := range tools {
			tool := &tools[i]
			if tool.Profile == "" || tool.Profile == profile.Name {
				visible[tool.Tool.ID.String()] = tool.Tool.Destructive
				if tool.Tool.OperatorOnly {
					restricted[tool.Tool.ID.String()] = true
				}
			}
		}
		for _, panel := range cloneSessionPanels(extension.manifest.Resources.SessionPanels) {
			if _, exists := visible[panel.Source.Tool]; exists {
				result = append(result, SessionPanelContribution{
					Panel: panel, Extension: extension.info.Name, Tools: visible,
					OperatorOnly: restricted,
					Healthy:      status.Registered && status.Active && status.Healthy,
				})
			}
		}
	}
	return result, nil
}
