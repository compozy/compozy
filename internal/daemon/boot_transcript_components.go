package daemon

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/components"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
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
				Sessions:    state.sessions,
				Tools:       state.toolRegistry,
				Approvals:   state.approvalCoordinator,
				Tokens:      state.toolApprovals,
				Now:         d.now,
				ApprovalTTL: state.currentConfig().Tools.Policy.ApprovalTimeout(),
			}
		}), components.WithLiveViews(func() components.LiveViews {
			if views, ok := state.cmdPalette.(components.LiveViews); ok {
				return views
			}
			return nil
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
	hosted     tools.ApprovalDispatcher
	components *components.Service
	palette    tools.ApprovalDispatcher
}

var _ tools.ApprovalDispatcher = transcriptApprovalDispatcher{}

func (d transcriptApprovalDispatcher) DispatchApproval(
	ctx context.Context, status *tools.ApprovalStatus,
) (json.RawMessage, error) {
	if status.Origin == tools.ApprovalOriginHostedTool {
		if d.hosted == nil {
			return nil, tools.ErrApprovalInvalid
		}
		return d.hosted.DispatchApproval(ctx, status)
	}
	if status.Origin == tools.ApprovalOriginProviderRequest {
		return nil, tools.ErrApprovalInvalid
	}
	if components.IsComponentApproval(status) {
		if d.components == nil {
			return nil, components.ErrActionForbidden
		}
		return d.components.DispatchApproval(ctx, status)
	}
	return d.palette.DispatchApproval(ctx, status)
}

func registerTranscriptLiveSessionObserver(state *bootState, views components.LiveViews) {
	if state.lifecycleObservers != nil {
		state.lifecycleObservers.Add(transcriptLiveSessionObserver{views: views, logger: state.logger})
	}
}

type transcriptLiveSessionObserver struct {
	views  components.LiveViews
	logger *slog.Logger
}

func (transcriptLiveSessionObserver) OnSessionCreated(context.Context, *session.Session) {}

func (o transcriptLiveSessionObserver) OnSessionStopped(ctx context.Context, stopped *session.Session) {
	if err := o.views.CloseTranscriptViews(ctx, stopped.ID); err != nil {
		o.logger.WarnContext(
			ctx,
			"close stopped session's live transcript views",
			"session_id",
			stopped.ID,
			"error",
			err,
		)
	}
}
