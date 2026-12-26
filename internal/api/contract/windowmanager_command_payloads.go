package contract

import (
	"encoding/json"

	"github.com/compozy/compozy/internal/windowmanager"
)

type WindowManagerCreateDesktopPayload struct {
	DesktopID windowmanager.DesktopID  `json:"desktop_id"`
	Name      string                   `json:"name"`
	AfterID   *windowmanager.DesktopID `json:"after_id,omitzero"`
}

type WindowManagerUpdateDesktopPayload struct {
	DesktopID windowmanager.DesktopID `json:"desktop_id"`
	Name      string                  `json:"name"`
}

type WindowManagerReorderDesktopPayload struct {
	DesktopID windowmanager.DesktopID `json:"desktop_id"`
	Order     int                     `json:"order"`
}

type WindowManagerSwitchDesktopPayload struct {
	DesktopID windowmanager.DesktopID `json:"desktop_id"`
}

type WindowManagerDeleteDesktopPayload struct {
	DesktopID     windowmanager.DesktopID  `json:"desktop_id"`
	DestinationID *windowmanager.DesktopID `json:"destination_id,omitzero"`
}

// WindowManagerInsertEdge is the side of its anchor a tiled window.open lands on.
type WindowManagerInsertEdge string

// WindowManagerInsertEdges lists every accepted insert edge.
func WindowManagerInsertEdges() []string {
	return []string{
		string(windowmanager.DropLeft), string(windowmanager.DropRight),
		string(windowmanager.DropTop), string(windowmanager.DropBottom),
	}
}

type WindowManagerWindowSpecPayload struct {
	BesideWindowID      *windowmanager.WindowID   `json:"beside_window_id,omitzero"`
	ID                  windowmanager.WindowID    `json:"id,omitempty"`
	App                 string                    `json:"app"`
	InstanceKey         *string                   `json:"instance_key,omitzero"`
	Route               windowmanager.RouteIntent `json:"route"`
	DesktopID           windowmanager.DesktopID   `json:"desktop_id"`
	InsertTiled         bool                      `json:"insert_tiled,omitempty"`
	InsertEdge          WindowManagerInsertEdge   `json:"insert_edge,omitempty"`
	StackTargetWindowID *windowmanager.WindowID   `json:"stack_target_window_id,omitzero"`
}

type WindowManagerOpenWindowPayload struct {
	Activate *bool                          `json:"activate,omitempty"`
	Window   WindowManagerWindowSpecPayload `json:"window"`
}

type WindowManagerNavigateWindowPayload struct {
	WindowID    windowmanager.WindowID     `json:"window_id"`
	Route       windowmanager.RouteIntent  `json:"route,omitzero"`
	InstanceKey *string                    `json:"instance_key,omitzero"`
	Mode        windowmanager.NavigateMode `json:"mode,omitempty"`
}

type WindowManagerCloseWindowPayload struct {
	WindowID windowmanager.WindowID   `json:"window_id"`
	Scope    windowmanager.CloseScope `json:"scope,omitempty"`
}

type WindowManagerReorderStackPayload struct {
	WindowID windowmanager.WindowID `json:"window_id"`
	Index    int                    `json:"index"`
}

type WindowManagerSetStackActivePayload struct {
	WindowID windowmanager.WindowID `json:"window_id"`
}

type WindowManagerPinWindowPayload struct {
	WindowID windowmanager.WindowID `json:"window_id"`
	Pinned   bool                   `json:"pinned"`
}

type WindowManagerReopenWindowPayload struct{}

type WindowManagerFocusWindowPayload struct {
	WindowID  *windowmanager.WindowID      `json:"window_id,omitzero"`
	Direction windowmanager.FocusDirection `json:"direction,omitempty"`
}

type WindowManagerMoveWindowPayload struct {
	TargetTabID          *windowmanager.TabID        `json:"target_tab_id,omitzero"`
	WindowID             windowmanager.WindowID      `json:"window_id"`
	DestinationDesktopID windowmanager.DesktopID     `json:"destination_desktop_id"`
	TargetWindowID       *windowmanager.WindowID     `json:"target_window_id,omitzero"`
	Placement            windowmanager.DropPlacement `json:"placement"`
	MoveGroup            bool                        `json:"move_group"`
}

type WindowManagerSwapWindowsPayload struct {
	FirstWindowID  windowmanager.WindowID `json:"first_window_id"`
	SecondWindowID windowmanager.WindowID `json:"second_window_id"`
}

type WindowManagerArrangeLayoutPayload struct {
	DesktopID   windowmanager.DesktopID   `json:"desktop_id"`
	WindowIDs   []windowmanager.WindowID  `json:"window_ids"`
	Arrangement windowmanager.Arrangement `json:"arrangement"`
	ResourceID  string                    `json:"resource_id,omitempty"`
}

type WindowManagerResizeLayoutPayload struct {
	SplitID       windowmanager.NodeID `json:"split_id"`
	BoundaryIndex int                  `json:"boundary_index"`
	Delta         float64              `json:"delta"`
}

type WindowManagerBalanceLayoutPayload struct {
	TabID   *windowmanager.TabID  `json:"tab_id,omitzero"`
	SplitID *windowmanager.NodeID `json:"split_id,omitzero"`
}

type WindowManagerUndoLayoutPayload struct{}
type WindowManagerRedoLayoutPayload struct{}

type WindowManagerReplaceLayoutPayload struct {
	Document WindowManagerLayoutDocument `json:"document"`
}

func decodeCreateDesktopPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerCreateDesktopPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.CreateDesktopCommand{
		DesktopID: payload.DesktopID,
		Name:      payload.Name,
		AfterID:   payload.AfterID,
	}, nil
}

func decodeUpdateDesktopPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerUpdateDesktopPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.UpdateDesktopCommand{DesktopID: payload.DesktopID, Name: payload.Name}, nil
}

func decodeReorderDesktopPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerReorderDesktopPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.ReorderDesktopCommand{DesktopID: payload.DesktopID, Order: payload.Order}, nil
}

func decodeSwitchDesktopPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerSwitchDesktopPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.SwitchDesktopCommand{DesktopID: payload.DesktopID}, nil
}

func decodeDeleteDesktopPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerDeleteDesktopPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.DeleteDesktopCommand{DesktopID: payload.DesktopID, DestinationID: payload.DestinationID}, nil
}

func decodeOpenWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerOpenWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	spec := windowmanager.WindowSpec{
		ID:                  payload.Window.ID,
		App:                 payload.Window.App,
		InstanceKey:         payload.Window.InstanceKey,
		Route:               payload.Window.Route,
		DesktopID:           payload.Window.DesktopID,
		InsertTiled:         payload.Window.InsertTiled,
		InsertEdge:          windowmanager.DropPlacement(payload.Window.InsertEdge),
		StackTargetWindowID: payload.Window.StackTargetWindowID,
		BesideWindowID:      payload.Window.BesideWindowID,
	}
	return windowmanager.OpenWindowCommand{
		Window:   spec,
		Activate: payload.Activate,
	}, nil
}

func decodeNavigateWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerNavigateWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Mode == "replace" {
		payload.Mode = windowmanager.NavigateReplace
	}
	return windowmanager.NavigateWindowCommand{
		WindowID: payload.WindowID, Route: payload.Route,
		InstanceKey: payload.InstanceKey, Mode: payload.Mode,
	}, nil
}

func decodeCloseWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerCloseWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	if payload.Scope == "tab" {
		payload.Scope = windowmanager.CloseScopeTab
	}
	return windowmanager.CloseWindowCommand{
		WindowID: payload.WindowID, Scope: payload.Scope,
	}, nil
}

func decodePinWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerPinWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.PinWindowCommand{WindowID: payload.WindowID, Pinned: payload.Pinned}, nil
}

func decodeReopenWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerReopenWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.ReopenCommand{}, nil
}

func decodeFocusWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerFocusWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.FocusWindowCommand{WindowID: payload.WindowID, Direction: payload.Direction}, nil
}

func decodeMoveWindowPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerMoveWindowPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.MoveWindowCommand{
		WindowID:             payload.WindowID,
		DestinationDesktopID: payload.DestinationDesktopID,
		TargetWindowID:       payload.TargetWindowID, TargetTabID: payload.TargetTabID,
		Placement: payload.Placement,
		MoveGroup: payload.MoveGroup,
	}, nil
}

func decodeSwapWindowsPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerSwapWindowsPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.SwapWindowsCommand{
		FirstWindowID:  payload.FirstWindowID,
		SecondWindowID: payload.SecondWindowID,
	}, nil
}

func decodeArrangeLayoutPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerArrangeLayoutPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.ArrangeLayoutCommand{
		DesktopID:   payload.DesktopID,
		WindowIDs:   payload.WindowIDs,
		Arrangement: payload.Arrangement,
		ResourceID:  payload.ResourceID,
	}, nil
}

func decodeResizeLayoutPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerResizeLayoutPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.ResizeLayoutCommand{
		SplitID:       payload.SplitID,
		BoundaryIndex: payload.BoundaryIndex,
		Delta:         payload.Delta,
	}, nil
}

func decodeBalanceLayoutPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerBalanceLayoutPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.BalanceLayoutCommand{
		TabID:   payload.TabID,
		SplitID: payload.SplitID,
	}, nil
}

func decodeUndoLayoutPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerUndoLayoutPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.UndoLayoutCommand{}, nil
}

func decodeRedoLayoutPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerRedoLayoutPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.RedoLayoutCommand{}, nil
}

func decodeReplaceLayoutPayload(raw json.RawMessage) (windowmanager.Command, error) {
	var payload WindowManagerReplaceLayoutPayload
	if err := decodeStrictContractJSON(raw, &payload); err != nil {
		return nil, err
	}
	return windowmanager.ReplaceLayoutCommand{Document: payload.Document.Domain()}, nil
}
