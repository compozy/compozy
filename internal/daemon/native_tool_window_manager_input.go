package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/windowmanager"
)

type windowManagerWorkspaceInput struct {
	WorkspaceID string `json:"workspace,omitempty"`
}

type windowManagerMutationInput struct {
	WorkspaceID      string                    `json:"workspace,omitempty"`
	ExpectedRevision windowmanager.Revision    `json:"expected_revision"`
	ClientID         string                    `json:"client_id,omitempty"`
	Origin           string                    `json:"origin,omitempty"`
	Rebase           *windowManagerRebaseInput `json:"rebase,omitzero"`
}

type windowManagerRebaseInput struct {
	TabID         string `json:"tab_id,omitempty"`
	WindowID      string `json:"window_id,omitempty"`
	SourceNodeID  string `json:"source_node_id,omitempty"`
	TargetNodeID  string `json:"target_node_id,omitempty"`
	SplitID       string `json:"split_id,omitempty"`
	BoundaryIndex *int   `json:"boundary_index,omitzero"`
}

type windowManagerDesktopCreatePayload struct {
	DesktopID string `json:"desktop_id,omitempty"`
	Name      string `json:"name,omitempty"`
	AfterID   string `json:"after_id,omitempty"`
}

type windowManagerDesktopCreateInput struct {
	windowManagerMutationInput
	windowManagerDesktopCreatePayload
}

type windowManagerDesktopUpdatePayload struct {
	DesktopID string `json:"desktop_id"`
	Name      string `json:"name"`
}

type windowManagerDesktopUpdateInput struct {
	windowManagerMutationInput
	windowManagerDesktopUpdatePayload
}

type windowManagerDesktopReorderPayload struct {
	DesktopID string `json:"desktop_id"`
	Order     int    `json:"order"`
}

type windowManagerDesktopReorderInput struct {
	windowManagerMutationInput
	windowManagerDesktopReorderPayload
}

type windowManagerDesktopSwitchPayload struct {
	DesktopID string `json:"desktop_id"`
}

type windowManagerDesktopSwitchInput struct {
	windowManagerMutationInput
	windowManagerDesktopSwitchPayload
}

type windowManagerDesktopDeletePayload struct {
	DesktopID     string `json:"desktop_id"`
	DestinationID string `json:"destination_id,omitempty"`
}

type windowManagerDesktopDeleteInput struct {
	windowManagerMutationInput
	windowManagerDesktopDeletePayload
}

type windowManagerWindowListInput struct {
	WorkspaceID      string `json:"workspace,omitempty"`
	DesktopID        string `json:"desktop_id,omitempty"`
	IncludeMinimized bool   `json:"include_minimized,omitzero"`
}

type windowManagerWindowOpenPayload struct {
	Activate            *bool                         `json:"activate,omitempty"`
	BesideWindowID      string                        `json:"beside_window_id,omitempty"`
	WindowID            string                        `json:"window_id,omitempty"`
	App                 string                        `json:"app,omitempty"`
	InstanceKey         string                        `json:"instance_key,omitempty"`
	DesktopID           string                        `json:"desktop_id,omitempty"`
	Route               *windowmanager.RouteIntent    `json:"route,omitzero"`
	FloatingRect        *windowmanager.NormalizedRect `json:"floating_rect,omitzero"`
	InsertTiled         bool                          `json:"insert_tiled,omitzero"`
	InsertEdge          string                        `json:"insert_edge,omitempty"`
	Floating            bool                          `json:"floating,omitzero"`
	StackTargetWindowID string                        `json:"stack_target_window_id,omitempty"`
	RestoreWindowID     string                        `json:"restore_window_id,omitempty"`
}

type windowManagerWindowNavigatePayload struct {
	WindowID string                     `json:"window_id"`
	Route    *windowmanager.RouteIntent `json:"route,omitzero"`
	Mode     string                     `json:"mode,omitempty"`
}

type windowManagerWindowNavigateInput struct {
	windowManagerMutationInput
	windowManagerWindowNavigatePayload
}

type windowManagerWindowOpenInput struct {
	windowManagerMutationInput
	windowManagerWindowOpenPayload
}

type windowManagerWindowClosePayload struct {
	WindowID string `json:"window_id"`
	Minimize bool   `json:"minimize,omitzero"`
	Scope    string `json:"scope,omitempty"`
}

type windowManagerWindowCloseInput struct {
	windowManagerMutationInput
	windowManagerWindowClosePayload
}

type windowManagerWindowGroupPayload struct {
	TargetWindowID string   `json:"target_window_id"`
	WindowIDs      []string `json:"window_ids"`
	InsertIndex    *int     `json:"insert_index,omitzero"`
}

type windowManagerWindowGroupInput struct {
	windowManagerMutationInput
	windowManagerWindowGroupPayload
}

type windowManagerWindowReorderPayload struct {
	WindowID string `json:"window_id"`
	Index    int    `json:"index"`
}

type windowManagerWindowReorderInput struct {
	windowManagerMutationInput
	windowManagerWindowReorderPayload
}

type windowManagerWindowActivatePayload struct {
	WindowID string `json:"window_id"`
}

type windowManagerWindowActivateInput struct {
	windowManagerMutationInput
	windowManagerWindowActivatePayload
}

type windowManagerWindowPinPayload struct {
	WindowID string `json:"window_id"`
	Pinned   bool   `json:"pinned"`
}

type windowManagerWindowPinInput struct {
	windowManagerMutationInput
	windowManagerWindowPinPayload
}

type windowManagerWindowReopenPayload struct{}

type windowManagerWindowReopenInput struct {
	windowManagerMutationInput
	windowManagerWindowReopenPayload
}

type windowManagerWindowFocusPayload struct {
	WindowID  string `json:"window_id,omitempty"`
	Direction string `json:"direction,omitempty"`
}

type windowManagerWindowFocusInput struct {
	windowManagerMutationInput
	windowManagerWindowFocusPayload
}

type windowManagerWindowMovePayload struct {
	TargetTabID          string                        `json:"target_tab_id,omitempty"`
	WindowID             string                        `json:"window_id"`
	DestinationDesktopID string                        `json:"destination_desktop_id"`
	TargetWindowID       string                        `json:"target_window_id,omitempty"`
	Placement            string                        `json:"placement,omitempty"`
	FloatingRect         *windowmanager.NormalizedRect `json:"floating_rect,omitzero"`
	MoveGroup            bool                          `json:"move_group,omitzero"`
}

func (payload windowManagerWindowMovePayload) validate() error {
	if strings.TrimSpace(payload.TargetWindowID) != "" && strings.TrimSpace(payload.TargetTabID) != "" {
		return errors.New("target_window_id and target_tab_id are mutually exclusive")
	}
	return nil
}

type windowManagerWindowMoveInput struct {
	windowManagerMutationInput
	windowManagerWindowMovePayload
}

type windowManagerWindowResizePayload struct {
	WindowID string                       `json:"window_id"`
	Frame    windowmanager.NormalizedRect `json:"frame"`
}

type windowManagerWindowResizeInput struct {
	windowManagerMutationInput
	windowManagerWindowResizePayload
}

type windowManagerWindowSwapPayload struct {
	FirstWindowID  string `json:"first_window_id"`
	SecondWindowID string `json:"second_window_id"`
}

type windowManagerWindowSwapInput struct {
	windowManagerMutationInput
	windowManagerWindowSwapPayload
}

type windowManagerWindowFloatPayload struct {
	WindowID     string                        `json:"window_id"`
	FloatingRect *windowmanager.NormalizedRect `json:"floating_rect,omitzero"`
}

type windowManagerWindowFloatInput struct {
	windowManagerMutationInput
	windowManagerWindowFloatPayload
}

type windowManagerWindowZoomPayload struct {
	WindowID string `json:"window_id"`
}

type windowManagerWindowZoomInput struct {
	windowManagerMutationInput
	windowManagerWindowZoomPayload
}

type windowManagerLayoutPreviewInput struct {
	windowManagerMutationInput
	CommandID windowmanager.CommandID `json:"command_id"`
	Payload   json.RawMessage         `json:"payload"`
}

type windowManagerLayoutArrangePayload struct {
	DesktopID   string                        `json:"desktop_id"`
	WindowIDs   []string                      `json:"window_ids"`
	Arrangement string                        `json:"arrangement"`
	Frame       *windowmanager.NormalizedRect `json:"frame,omitzero"`
	GroupID     string                        `json:"group_id,omitempty"`
	ResourceID  string                        `json:"resource_id,omitempty"`
	KeepFrames  bool                          `json:"keep_frames,omitzero"`
}

type windowManagerLayoutArrangeInput struct {
	windowManagerMutationInput
	windowManagerLayoutArrangePayload
}

type windowManagerLayoutResizePayload struct {
	SplitID       string  `json:"split_id"`
	BoundaryIndex int     `json:"boundary_index"`
	Delta         float64 `json:"delta"`
}

type windowManagerLayoutResizeInput struct {
	windowManagerMutationInput
	windowManagerLayoutResizePayload
}

type windowManagerGroupFrameEditPayload struct {
	GroupID string                       `json:"group_id"`
	Frame   windowmanager.NormalizedRect `json:"frame"`
}

type windowManagerLayoutFrameResizePayload struct {
	DesktopID string                               `json:"desktop_id"`
	Edits     []windowManagerGroupFrameEditPayload `json:"edits"`
}

type windowManagerLayoutFrameResizeInput struct {
	windowManagerMutationInput
	windowManagerLayoutFrameResizePayload
}

type windowManagerLayoutBalancePayload struct {
	TabID   string `json:"tab_id,omitempty"`
	GroupID string `json:"group_id,omitempty"`
	SplitID string `json:"split_id,omitempty"`
}

type windowManagerLayoutBalanceInput struct {
	windowManagerMutationInput
	windowManagerLayoutBalancePayload
}

type windowManagerLayoutHistoryInput struct {
	windowManagerMutationInput
}

type windowManagerLayoutDocumentInput struct {
	WorkspaceID string                       `json:"workspace,omitempty"`
	Document    windowmanager.LayoutDocument `json:"document"`
}

type windowManagerLayoutApplyInput struct {
	WorkspaceID      string                       `json:"workspace,omitempty"`
	ExpectedRevision windowmanager.Revision       `json:"expected_revision"`
	ClientID         string                       `json:"client_id,omitempty"`
	Origin           string                       `json:"origin,omitempty"`
	Document         windowmanager.LayoutDocument `json:"document"`
}

func decodeWindowManagerInput(req toolspkg.CallRequest, destination any) error {
	return decodeWindowManagerJSON(req.ToolID, req.Input, destination)
}

func decodeWindowManagerJSON(id toolspkg.ToolID, raw json.RawMessage, destination any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return windowManagerInvalidInput(id, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		return windowManagerInvalidInput(id, err)
	}
	return nil
}

func windowManagerInvalidInput(id toolspkg.ToolID, err error) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		fmt.Sprintf("tool %q input is invalid: %v", id, err),
		fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
		toolspkg.ReasonSchemaInvalid,
	)
}

func windowManagerOptionalString[T ~string](value string) *T {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return new(T(trimmed))
}

func (input windowManagerMutationInput) rebaseGuard() *windowmanager.RebaseGuard {
	if input.Rebase == nil {
		return nil
	}
	return &windowmanager.RebaseGuard{
		WindowID:      windowManagerOptionalString[windowmanager.WindowID](input.Rebase.WindowID),
		TabID:         windowManagerOptionalString[windowmanager.TabID](input.Rebase.TabID),
		SourceNodeID:  windowManagerOptionalString[windowmanager.NodeID](input.Rebase.SourceNodeID),
		TargetNodeID:  windowManagerOptionalString[windowmanager.NodeID](input.Rebase.TargetNodeID),
		SplitID:       windowManagerOptionalString[windowmanager.NodeID](input.Rebase.SplitID),
		BoundaryIndex: input.Rebase.BoundaryIndex,
	}
}

func windowManagerStringIDs[T ~string](values []string) []T {
	converted := make([]T, 0, len(values))
	for _, value := range values {
		converted = append(converted, T(strings.TrimSpace(value)))
	}
	return converted
}
