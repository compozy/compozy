package daemon

import (
	"context"
	"encoding/json"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/components"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/tools"
)

func newComponentLifetimeID() string { return "dl_" + ulid.Make().String() }

func (d *Daemon) bootTranscriptComponents(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	storage, ok := state.sessions.(components.Store)
	if !ok {
		return
	}
	state.transcriptComponents = components.NewService(
		ctx, state.componentLifetimeID, storage, func() components.Renderer {
			renderer, ok := state.currentExtensionRuntime().(components.Renderer)
			if !ok {
				return nil
			}
			return renderer
		}, state.logger, components.WithActions(func() components.ActionDependencies {
			return components.ActionDependencies{
				Sessions: state.sessions, Tools: state.toolRegistry, Approvals: state.approvalCoordinator,
				Tokens: state.toolApprovals, Now: d.now, ApprovalTTL: state.cfg.Tools.Policy.ApprovalTimeout(),
			}
		}),
	)
	cleanup.add(state.transcriptComponents.Shutdown)
}

type hostedComponentRenderer struct{ state *bootState }

func (r hostedComponentRenderer) RenderForTool(ctx context.Context, req mcppkg.ToolComponentRequest) {
	if service := r.state.transcriptComponents; service != nil {
		service.RenderForTool(ctx, req)
	}
}

func (s *bootState) hostedComponentTurnID(ctx context.Context, sessionID, runID string, generation int64) string {
	if s.sessions == nil {
		return ""
	}
	active, err := s.sessions.ActivePromptRun(ctx, sessionID)
	if err != nil || active.RunID != runID || active.Generation != generation {
		return ""
	}
	return active.TurnID
}

func sessionComponentService(state *bootState) core.SessionComponentService {
	if state.transcriptComponents == nil {
		return nil
	}
	return state.transcriptComponents
}

type transcriptApprovalDispatcher struct {
	components *components.Service
	palette    tools.ApprovalDispatcher
}

var _ tools.ApprovalDispatcher = transcriptApprovalDispatcher{}

func (d transcriptApprovalDispatcher) DispatchApproval(
	ctx context.Context, status tools.ApprovalStatus,
) (json.RawMessage, error) {
	if components.IsComponentApproval(status) {
		if d.components == nil {
			return nil, components.ErrActionForbidden
		}
		return d.components.DispatchApproval(ctx, status)
	}
	return d.palette.DispatchApproval(ctx, status)
}
