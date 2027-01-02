package tools

const (
	ToolsetIDNativeApps     ToolsetID = "compozy__native_apps"
	ToolIDNativeAppStatus   ToolID    = "compozy__native_app_status"
	ToolIDNativeAppList     ToolID    = "compozy__native_app_list"
	ToolIDNativeAppWindows  ToolID    = "compozy__native_app_windows" //nolint:gosec // Public tool name.
	ToolIDNativeAppSnapshot ToolID    = "compozy__native_app_snapshot"
	ToolIDNativeAppOpen     ToolID    = "compozy__native_app_open"
	ToolIDNativeAppAct      ToolID    = "compozy__native_app_act"
)

func isDesktopAppTool(id ToolID) bool {
	switch id {
	case ToolIDNativeAppStatus, ToolIDNativeAppList, ToolIDNativeAppWindows,
		ToolIDNativeAppSnapshot, ToolIDNativeAppOpen, ToolIDNativeAppAct:
		return true
	default:
		return false
	}
}
