package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/redact"
)

// RunFirstTask admits the durable run only after the driver verifies the mode and model.
func (m *Manager) RunFirstTask(
	ctx context.Context, profile, workspace string, agent *config.ResolvedAgent, reads *acp.FirstTaskScope, prompt string, ready func() error,
) (string, error) {
	launch := BackgroundLaunch{ProfileID: profile, WorkspaceID: workspace, Agent: *agent, SpawnRole: SpawnRoleBackground,
		firstTaskScope: reads, firstTaskReady: ready}
	raw, _, err := m.RunBackgroundModel(ctx, &launch, prompt)
	if err != nil {
		return "", err
	}
	return redact.String(string(raw)), nil
}
