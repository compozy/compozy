package windowmanager

type CommandID string

const (
	CommandDesktopCreate     CommandID = "desktop.create"
	CommandDesktopUpdate     CommandID = "desktop.update"
	CommandDesktopReorder    CommandID = "desktop.reorder"
	CommandDesktopSwitch     CommandID = "desktop.switch"
	CommandDesktopDelete     CommandID = "desktop.delete"
	CommandWindowOpen        CommandID = "window.open"
	CommandWindowNavigate    CommandID = "window.navigate"
	CommandWindowClose       CommandID = "window.close"
	CommandWindowFocus       CommandID = "window.focus"
	CommandWindowMove        CommandID = "window.move"
	CommandWindowSwap        CommandID = "window.swap"
	CommandWindowTabReorder  CommandID = "window.tab.reorder"
	CommandWindowTabActivate CommandID = "window.tab.activate"
	CommandWindowPin         CommandID = "window.pin"
	CommandWindowReopen      CommandID = "window.reopen"
	CommandLayoutArrange     CommandID = "layout.arrange"
	CommandLayoutResize      CommandID = "layout.resize"
	CommandLayoutBalance     CommandID = "layout.balance"
	CommandLayoutUndo        CommandID = "layout.undo"
	CommandLayoutRedo        CommandID = "layout.redo"
	CommandLayoutReplace     CommandID = "layout.replace"
)

// Command is one typed semantic mutation payload.
type Command interface {
	CommandID() CommandID
}

// CommandRequest binds one semantic command to a workspace revision.
type CommandRequest struct {
	WorkspaceID      WorkspaceID
	CommandID        CommandID
	ExpectedRevision Revision
	// ClientID is required for desktop.switch and window.focus.
	ClientID *ClientID
	Actor    Actor
	Origin   string
	Rebase   *RebaseGuard
	Payload  Command
}

// RebaseGuard proves stale source and target identities are still unambiguous.
type RebaseGuard struct {
	TabID         *TabID
	WindowID      *WindowID
	SourceNodeID  *NodeID
	TargetNodeID  *NodeID
	SplitID       *NodeID
	BoundaryIndex *int
}

type CreateDesktopCommand struct {
	DesktopID DesktopID
	Name      string
	AfterID   *DesktopID
}

func (CreateDesktopCommand) CommandID() CommandID { return CommandDesktopCreate }

type UpdateDesktopCommand struct {
	DesktopID DesktopID
	Name      string
}

func (UpdateDesktopCommand) CommandID() CommandID { return CommandDesktopUpdate }

type ReorderDesktopCommand struct {
	DesktopID DesktopID
	Order     int
}

func (ReorderDesktopCommand) CommandID() CommandID { return CommandDesktopReorder }

type SwitchDesktopCommand struct{ DesktopID DesktopID }

func (SwitchDesktopCommand) CommandID() CommandID { return CommandDesktopSwitch }

type DeleteDesktopCommand struct {
	DesktopID     DesktopID
	DestinationID *DesktopID
}

func (DeleteDesktopCommand) CommandID() CommandID { return CommandDesktopDelete }

type WindowSpec struct {
	ID          WindowID    `json:"id,omitempty"`
	App         string      `json:"app"`
	InstanceKey *string     `json:"instance_key,omitzero"`
	Route       RouteIntent `json:"route"`
	DesktopID   DesktopID   `json:"desktop_id"`
	InsertTiled bool        `json:"insert_tiled,omitzero"`
	// InsertEdge places a tiled open on this side of its anchor (default right).
	// It requires InsertTiled and excludes a stack target.
	InsertEdge          DropPlacement `json:"insert_edge,omitzero"`
	StackTargetWindowID *WindowID     `json:"stack_target_window_id,omitzero"`
	// BesideWindowID anchors a tiled open (beside_focus, tab, or InsertTiled)
	// to this window instead of the client's focus. Daemon-originated opens
	// have no client focus; they name the window the new one belongs next to.
	BesideWindowID *WindowID `json:"beside_window_id,omitzero"`
}

type OpenWindowCommand struct {
	policy   NewWindowPolicy
	Window   WindowSpec
	Activate *bool
}

func (OpenWindowCommand) CommandID() CommandID { return CommandWindowOpen }

func (c OpenWindowCommand) activates() bool { return c.Activate == nil || *c.Activate }

type NavigateWindowCommand struct {
	activateTab bool
	WindowID    WindowID    `json:"window_id"`
	Route       RouteIntent `json:"route,omitzero"`
	// InstanceKey retargets the window to another app instance in the same
	// navigation; valid only with replace mode and resets the nav stack.
	InstanceKey *string      `json:"instance_key,omitzero"`
	Mode        NavigateMode `json:"mode,omitempty"`
}

func (NavigateWindowCommand) CommandID() CommandID { return CommandWindowNavigate }

type CloseWindowCommand struct {
	WindowID WindowID   `json:"window_id"`
	Scope    CloseScope `json:"scope,omitempty"`
}

func (CloseWindowCommand) CommandID() CommandID { return CommandWindowClose }

type NavigateMode string

const (
	NavigateReplace NavigateMode = ""
	NavigatePush    NavigateMode = "push"
	NavigatePop     NavigateMode = "pop"
)

type CloseScope string

const (
	CloseScopeTab    CloseScope = ""
	CloseScopeGroup  CloseScope = "group"
	CloseScopeOthers CloseScope = "others"
	CloseScopeRight  CloseScope = "right"
	CloseScopeLeft   CloseScope = "left"
	CloseScopeAll    CloseScope = "all"
)

type PinWindowCommand struct {
	WindowID WindowID `json:"window_id"`
	Pinned   bool     `json:"pinned"`
}

func (PinWindowCommand) CommandID() CommandID { return CommandWindowPin }

type ReopenCommand struct{}

func (ReopenCommand) CommandID() CommandID { return CommandWindowReopen }

type FocusDirection string

const (
	FocusLeft  FocusDirection = "left"
	FocusRight FocusDirection = "right"
	FocusUp    FocusDirection = "up"
	FocusDown  FocusDirection = "down"
)

type FocusWindowCommand struct {
	WindowID  *WindowID
	Direction FocusDirection
}

func (FocusWindowCommand) CommandID() CommandID { return CommandWindowFocus }

type DropPlacement string

const (
	DropTab    DropPlacement = "tab"
	DropBefore DropPlacement = "before"
	DropAfter  DropPlacement = "after"
	DropLeft   DropPlacement = "left"
	DropRight  DropPlacement = "right"
	DropTop    DropPlacement = "top"
	DropBottom DropPlacement = "bottom"
	DropCenter DropPlacement = "center"
)

type MoveWindowCommand struct {
	WindowID             WindowID
	DestinationDesktopID DesktopID
	TargetWindowID       *WindowID
	TargetTabID          *TabID
	Placement            DropPlacement
	MoveGroup            bool
}

func (MoveWindowCommand) CommandID() CommandID { return CommandWindowMove }

type SwapWindowsCommand struct {
	FirstWindowID  WindowID
	SecondWindowID WindowID
}

func (SwapWindowsCommand) CommandID() CommandID { return CommandWindowSwap }

type Arrangement string

const (
	ArrangementHorizontal Arrangement = "horizontal"
	ArrangementVertical   Arrangement = "vertical"
	ArrangementGrid       Arrangement = "grid"
	// ArrangementMainStack gives the first participant the main column and
	// splits the remaining participants vertically in the side column.
	ArrangementMainStack Arrangement = "main_stack"
)

type ArrangeLayoutCommand struct {
	DesktopID   DesktopID
	WindowIDs   []WindowID
	Arrangement Arrangement
	ResourceID  string
}

func (ArrangeLayoutCommand) CommandID() CommandID { return CommandLayoutArrange }

type ResizeLayoutCommand struct {
	SplitID       NodeID
	BoundaryIndex int
	Delta         float64
}

func (ResizeLayoutCommand) CommandID() CommandID { return CommandLayoutResize }

type BalanceLayoutCommand struct {
	TabID   *TabID
	SplitID *NodeID
}

func (BalanceLayoutCommand) CommandID() CommandID { return CommandLayoutBalance }

type UndoLayoutCommand struct{}

func (UndoLayoutCommand) CommandID() CommandID { return CommandLayoutUndo }

type RedoLayoutCommand struct{}

func (RedoLayoutCommand) CommandID() CommandID { return CommandLayoutRedo }

type ReplaceLayoutCommand struct{ Document LayoutDocument }

func (ReplaceLayoutCommand) CommandID() CommandID { return CommandLayoutReplace }

// ChangeSet names the entities affected by one command.
type ChangeSet struct {
	TabIDs     []TabID     `json:"tab_ids,omitempty"`
	TabSplit   []TabID     `json:"tab_split,omitempty"`
	TabUnsplit []TabID     `json:"tab_unsplit,omitempty"`
	DesktopIDs []DesktopID `json:"desktop_ids,omitempty"`
	WindowIDs  []WindowID  `json:"window_ids,omitempty"`
	NodeIDs    []NodeID    `json:"node_ids,omitempty"`
	ClientIDs  []ClientID  `json:"client_ids,omitempty"`
}

// Result reports one applied or no-op command.
type Result struct {
	Snapshot    Snapshot     `json:"snapshot"`
	Applied     bool         `json:"applied"`
	Changes     ChangeSet    `json:"changes"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
	Client      *ClientView  `json:"client,omitzero"`
	RebasedFrom *Revision    `json:"rebased_from,omitzero"`
}

// Preview reports a validated proposal without a durable write.
type Preview struct {
	Snapshot    Snapshot     `json:"snapshot"`
	Changed     bool         `json:"changed"`
	Changes     ChangeSet    `json:"changes"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
	Client      *ClientView  `json:"client,omitzero"`
}

type ReorderTabCommand struct {
	WindowID WindowID `json:"window_id"`
	Index    int      `json:"index"`
}

func (ReorderTabCommand) CommandID() CommandID { return CommandWindowTabReorder }

type ActivateTabCommand struct {
	WindowID WindowID `json:"window_id"`
}

func (ActivateTabCommand) CommandID() CommandID { return CommandWindowTabActivate }
