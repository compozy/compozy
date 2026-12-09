package daemon

import (
	"context"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/components"
	mcppkg "github.com/compozy/compozy/internal/mcp"
)

func newComponentLifetimeID() string { return "dl_" + ulid.Make().String() }

func bootTranscriptComponents(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	storage, ok := state.sessions.(components.Store)
	if !ok {
		return
	}
	state.transcriptComponents = components.NewService(
		ctx, state.componentLifetimeID, storage, func() components.Renderer {
			renderer, _ := state.currentExtensionRuntime().(components.Renderer)
			return renderer
		}, state.logger,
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
