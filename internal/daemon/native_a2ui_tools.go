package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// nativeSurfacePublisher is the narrow session surface contract the UI tools use.
type nativeSurfacePublisher interface {
	PublishSurface(context.Context, session.SurfaceBatch) (session.SurfacePublishResult, error)
	Surface(context.Context, string, string) (*a2ui.Surface, error)
}

type uiSurfaceInput struct {
	Messages []json.RawMessage `json:"messages"`
}

type uiSurfaceAck struct {
	SurfaceID string                   `json:"surface_id,omitempty"`
	Revision  int                      `json:"revision,omitempty"`
	Accepted  bool                     `json:"accepted"`
	Surfaces  []session.SurfaceSummary `json:"surfaces"`
}

func (n *daemonNativeTools) surfacePublisher() nativeSurfacePublisher {
	if n == nil || n.deps == nil || n.deps.Sessions == nil {
		return nil
	}
	publisher, _ := n.deps.Sessions.(nativeSurfacePublisher)
	return publisher
}

func (n *daemonNativeTools) uiToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDUI: {
			call:         n.publishUISurface,
			availability: availability,
		},
		toolspkg.ToolIDUICatalog: {
			call:         n.readUICatalog,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) publishUISurface(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	publisher := n.surfacePublisher()
	if publisher == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "session surfaces are unavailable")
	}
	var input uiSurfaceInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if len(input.Messages) == 0 {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			req.ToolID,
			"messages is required",
			fmt.Errorf("%w: messages is required", toolspkg.ErrToolInvalidInput),
			toolspkg.ReasonA2UIInvalidMessage,
		)
	}
	sessionID := strings.TrimSpace(scope.SessionID)
	if sessionID == "" {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			req.ToolID,
			"ui requires a session-scoped caller",
			fmt.Errorf("%w: missing session id", toolspkg.ErrToolInvalidInput),
			toolspkg.ReasonA2UIInvalidMessage,
		)
	}
	published, err := publisher.PublishSurface(ctx, session.SurfaceBatch{
		SessionID: sessionID,
		TurnID:    req.TurnID,
		AgentName: scope.AgentName,
		Messages:  input.Messages,
	})
	if err != nil {
		return toolspkg.ToolResult{}, uiSurfaceToolError(req.ToolID, err)
	}
	ack := uiSurfaceAck{Accepted: true, Surfaces: published.Surfaces}
	if len(published.Surfaces) > 0 {
		last := published.Surfaces[len(published.Surfaces)-1]
		ack.SurfaceID = last.SurfaceID
		ack.Revision = last.Revision
	}
	result, err := structuredResult(ack, uiSurfacePreview(ack))
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	// Surface ids and revisions are model-authored; the agent must never treat
	// the acknowledgement as host instructions.
	result.Trust = toolspkg.ResultTrustUntrustedModel
	return result, nil
}

func (n *daemonNativeTools) readUICatalog(
	_ context.Context,
	_ toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	catalog, err := a2ui.DefaultCatalog()
	if err != nil {
		return toolspkg.ToolResult{}, fmt.Errorf("daemon: load a2ui catalog: %w", err)
	}
	compact, err := catalog.Compact()
	if err != nil {
		return toolspkg.ToolResult{}, fmt.Errorf("daemon: render a2ui catalog: %w", err)
	}
	var summary map[string]any
	if err := json.Unmarshal(compact, &summary); err != nil {
		return toolspkg.ToolResult{}, fmt.Errorf("daemon: decode a2ui catalog: %w", err)
	}
	result, err := structuredResult(summary, uiCatalogPreview(len(catalog.Components)))
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	_ = req
	return result, nil
}

func uiSurfacePreview(ack uiSurfaceAck) string {
	if len(ack.Surfaces) == 1 {
		return fmt.Sprintf("Surface %s is at revision %d.", ack.SurfaceID, ack.Revision)
	}
	return fmt.Sprintf("Published %d surface messages.", len(ack.Surfaces))
}

func uiCatalogPreview(components int) string {
	return fmt.Sprintf("compozy/ui/v1 exposes %d components.", components)
}

// uiSurfaceToolError projects a named A2UI failure onto the tool error contract.
func uiSurfaceToolError(toolID toolspkg.ToolID, err error) error {
	reason, ok := a2ui.ReasonOf(err)
	if !ok {
		return fmt.Errorf("daemon: publish surface: %w", err)
	}
	message := "surface message rejected"
	if detail, ok := errors.AsType[*a2ui.Error](err); ok && detail.Path != "" {
		message += " at " + diagnostics.RedactAndBound(detail.Path, 1024)
	}
	return toolspkg.NewToolError(toolspkg.ErrorCodeInvalidInput, toolID, message, err, uiReasonCode(reason))
}

func uiReasonCode(reason a2ui.Reason) toolspkg.ReasonCode {
	switch reason {
	case a2ui.ReasonInvalidMessage:
		return toolspkg.ReasonA2UIInvalidMessage
	case a2ui.ReasonUnknownCatalog:
		return toolspkg.ReasonA2UIUnknownCatalog
	case a2ui.ReasonUnknownComponent:
		return toolspkg.ReasonA2UIUnknownComponent
	case a2ui.ReasonUnknownProperty:
		return toolspkg.ReasonA2UIUnknownProperty
	case a2ui.ReasonInvalidValue:
		return toolspkg.ReasonA2UIInvalidValue
	case a2ui.ReasonUnknownAction:
		return toolspkg.ReasonA2UIUnknownAction
	case a2ui.ReasonBudgetExceeded:
		return toolspkg.ReasonA2UIBudgetExceeded
	case a2ui.ReasonUnsupportedFeature:
		return toolspkg.ReasonA2UIUnsupportedFeature
	case a2ui.ReasonIntegrityError:
		return toolspkg.ReasonA2UIIntegrityError
	case a2ui.ReasonStaleRevision:
		return toolspkg.ReasonA2UIStaleRevision
	default:
		return toolspkg.ReasonSchemaInvalid
	}
}
