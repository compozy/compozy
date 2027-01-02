package nativeapps

import (
	"context"
	"time"
)

const (
	OpList                        = "list"
	OpAct                         = "act"
	OpSnapshot                    = "snapshot"
	OpWindows                     = "windows"
	OpOpen                        = "open"
	OpStatus                      = "status"
	OpStop                        = "stop"
	OpAllow                       = "allow"
	OpRevoke                      = "revoke"
	GrantsPath                    = "grants"
	stateRemoteSession            = "remote_session"
	StateReady                    = "ready"
	stateDriverStopped            = "driver_stopped"
	stateDesktopAppUpdateRequired = "desktop_app_update_required"
	stateUnsupportedPlatform      = "unsupported_platform"
	StateOff                      = "off"
	macPlatform                   = "darwin"
	actionTypeText                = "type_text"
)

type Scope struct {
	ProfileID, WorkspaceID, AgentName, SessionID, RunID string
	Operator, Remote                                    bool
}

// PermissionRequest excludes display names and refusal reasons supplied by the desktop.
type PermissionRequest struct {
	AppID  string `json:"app_id"`
	Access string `json:"access"`
}

type App struct {
	AppID       string `json:"app_id"`
	DisplayName string `json:"display_name"`
	Access      string `json:"access,omitempty"`
	Refusal     string `json:"refusal,omitempty"`
}
type Grant struct {
	App
	AgentName   string `json:"agent_name"`
	WorkspaceID string `json:"workspace_id"`
	CreatedAt   int64  `json:"created_at"`
}
type Store interface {
	StopNativeApps(context.Context, []string) error
	ClearNativeAppStop(context.Context, string) (bool, error)
	NativeAppStopped(context.Context, string) (bool, error)
	NativeAppStops(context.Context, string) ([]StoppedRun, error)
	NativeAppGrants(context.Context, Scope, string) ([]Grant, error)
	ChangeNativeAppGrant(context.Context, Scope, string, App, bool) error
}

type Input struct {
	PersonApproved bool     `json:"-"`
	AppID          string   `json:"app_id,omitempty"`
	WindowID       string   `json:"window_id,omitempty"`
	SnapshotID     string   `json:"snapshot_id,omitempty"`
	Action         string   `json:"action,omitempty"`
	ElementID      string   `json:"element_id,omitempty"`
	Text           *string  `json:"text,omitzero"`
	Key            string   `json:"key,omitempty"`
	Menu           []string `json:"menu,omitempty"`
	Direction      string   `json:"direction,omitempty"`
	Amount         int      `json:"amount,omitzero"`
	IncludeImage   bool     `json:"include_image,omitzero"`
}

type Window struct {
	WindowID string `json:"window_id"`
	Title    string `json:"title"`
}
type Element struct {
	ElementID string `json:"element_id"`
	Role      string `json:"role"`
	Label     string `json:"label,omitempty"`
	Value     string `json:"value,omitempty"`
}
type Snapshot struct {
	AppID            string    `json:"app_id"`
	WindowID         string    `json:"window_id"`
	SnapshotID       string    `json:"snapshot_id"`
	PID              int       `json:"pid"`
	ProcessStartedAt string    `json:"process_started_at"`
	Epoch            uint64    `json:"epoch"`
	Elements         []Element `json:"elements"`
	Image            string    `json:"image,omitempty"`
	Truncated        bool      `json:"truncated,omitzero"`
}
type Permission struct {
	Name    string `json:"name"`
	Granted bool   `json:"granted"`
}

type Status struct {
	State       string       `json:"state"`
	Enabled     bool         `json:"enabled"`
	Platform    string       `json:"platform"`
	Permissions []Permission `json:"permissions,omitempty"`
	Apps        []App        `json:"apps,omitempty"`
	Active      *Activity    `json:"active,omitempty"`
	Stopped     []StoppedRun `json:"stopped,omitzero"`
	Refusals    uint64       `json:"refusals,omitzero"`
}
type StoppedRun struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
	AgentName   string `json:"agent_name"`
}
type Activity struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
	Waiting     bool   `json:"waiting"`
	AgentName   string `json:"agent_name"`
	AppID       string `json:"app_id"`
	DisplayName string `json:"display_name"`
}
type Result struct {
	Status   *Status   `json:"status,omitempty"`
	Grants   []Grant   `json:"grants,omitempty"`
	Windows  []Window  `json:"windows,omitempty"`
	Snapshot *Snapshot `json:"snapshot,omitempty"`
	Effect   string    `json:"effect,omitempty"`
	Error    *Error    `json:"error,omitempty"`
}
type Command struct {
	ApprovedEpoch *uint64 `json:"approved_epoch,omitzero"`
	DeadlineMS    int64   `json:"deadline_ms,omitzero"`
	Input
	Op        string `json:"op"`
	Grants    []App  `json:"grants,omitempty"`
	QuietMS   int64  `json:"quiet_ms"`
	AgentName string `json:"agent_name,omitempty"`
	Epoch     uint64 `json:"epoch"`
}
type Driver interface {
	Exchange(context.Context, Command) (Result, error)
	Stop()
}
type Config struct {
	Enabled                      bool
	OperatorQuiet, ActionTimeout time.Duration
}
