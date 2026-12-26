package browser

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/compozy/compozy/internal/browser/driver"
)

type FocusedReceiverBinding struct {
	FrameID       string `json:"frame_id"`
	Origin        string `json:"origin"`
	BackendNodeID int64  `json:"backend_node_id"`
	DocumentGen   uint64 `json:"document_gen"`
}

type PointerEvent struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Action string  `json:"action"`
	Owner  string  `json:"owner"`
	Epoch  uint64  `json:"epoch"`

	document uint64
}

type Cookie = driver.Cookie

type CookieImportReport struct {
	ImportedCount int      `json:"imported_count"`
	SkippedCount  int      `json:"skipped_count"`
	SkippedHosts  []string `json:"skipped_hosts"`
}

type AttentionNotifier interface {
	NotifyLogin(ctx context.Context, actor Actor, request LoginRequestRecord) error
}
type SessionWaker interface {
	WakeSession(ctx context.Context, sessionID, messageID, message string) error
}
type ProcessSnapshotter interface {
	DevServers(ctx context.Context, profile string) ([]DevServerInfo, error)
}
type VaultReader interface {
	ReadBrowserSecret(ctx context.Context, actor Actor, ref, origin string) ([]byte, error)
}

type HookDispatcher interface {
	PreNavigate(ctx context.Context, hook NavigationHook, request NavigationRequest) (allow bool, err error)
}
type NavigationHook struct {
	Name     string
	Required bool
	Timeout  time.Duration
}
type NavigationRequest struct {
	HomeSessionID                     string
	Actor                             Actor
	TabID, FromURL, URL, ResourceType string
	TopLevel, IsRedirect              bool
}

type EngineStatus struct {
	State              string `json:"state"`
	Version            string `json:"version"`
	ExecutablePath     string `json:"executable_path"`
	RemediationCommand string `json:"remediation_command"`
	BytesDownloaded    int64  `json:"bytes_downloaded"`
	BytesTotal         int64  `json:"bytes_total"`
}

type ControlAction string

const (
	ControlTake    ControlAction = "take"
	ControlRelease ControlAction = "release"
	Unclaimed                    = "unclaimed"
)

type ControlState struct {
	Owner      string `json:"owner"`
	Epoch      uint64 `json:"epoch"`
	Draining   bool   `json:"draining"`
	Annotating bool   `json:"annotating"`
	DevTools   bool   `json:"devtools"`
	LoginReqID string `json:"login_req_id,omitempty"`
}

type Viewport struct {
	Mode     string `json:"mode"`
	PresetID string `json:"preset_id,omitempty"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}
type OpenRequest struct {
	Readiness   string  `json:"readiness,omitempty"`
	Background  bool    `json:"background,omitempty"`
	SessionID   *string `json:"session_id,omitempty"`
	OpenerTabID *string `json:"opener_tab_id,omitempty"`
	// Only restoration supplies previous display settings.
	position       *PagePosition
	desktopFailure *TabLoadError
	fromPage       uint64
	placement      tabPlacement
	origin         TabOrigin
	zoom           float64
	colorScheme    string
	URL            string      `json:"url"`
	BrowserProfile string      `json:"browser_profile"`
	Ephemeral      bool        `json:"ephemeral"`
	Reveal         bool        `json:"reveal"`
	ReuseExisting  bool        `json:"reuse_existing"`
	Runtime        RuntimeKind `json:"runtime"`
	Viewport       Viewport    `json:"viewport"`
}
type ListRequest struct {
	Mine             bool    `json:"mine,omitempty"`
	SessionID        *string `json:"session_id,omitempty"`
	CreatorSessionID string  `json:"creator_session_id,omitempty"`
	Group            string  `json:"group,omitempty"`
	State            string  `json:"state,omitempty"`
	Closed           bool    `json:"closed,omitempty"`
	Cursor           string  `json:"cursor"`
	Limit            int     `json:"limit"`
}
type FileChooser struct {
	DocumentGen uint64   `json:"document_gen,omitempty"`
	ChooserID   string   `json:"chooser_id"`
	Accept      []string `json:"accept"`
	Multiple    bool     `json:"multiple"`
}
type Dialog struct {
	DialogID      string `json:"dialog_id,omitempty"`
	DocumentGen   uint64 `json:"document_gen,omitempty"`
	Type          string `json:"type"`
	Message       string `json:"message"`
	DefaultPrompt string `json:"default_prompt"`
}
type TabState string
type ActionOutcome string
type CloseReason string

const (
	CloseByUser          CloseReason = "closed_by_user"
	CloseBlocked         CloseReason = "navigation_blocked"
	CloseByPage          CloseReason = "closed_by_page"
	CloseByAgent         CloseReason = "closed_by_agent"
	CloseIdle            CloseReason = "idle"
	CloseLoopCanceled    CloseReason = "loop_cancelled" //nolint:misspell // Browser wire spelling.
	CloseLoopEnded       CloseReason = "loop_ended"
	CloseProfileCleared  CloseReason = "profile_cleared"
	CloseRuntimeSwitch   CloseReason = "runtime_switch"
	CloseCrashed         CloseReason = "crashed"
	CloseSessionDeleted  CloseReason = "session_deleted"
	CloseSessionArchived CloseReason = "session_archived"
)

type TabViewer struct {
	CanDrive bool `json:"can_drive"`
	Driving  bool `json:"driving"`
	CanClose bool `json:"can_close"`
}
type TabLoadError struct {
	Certificate *CertificateDetails `json:"certificate,omitempty"`
	Code        string              `json:"code"`
	URL         string              `json:"url"`
	RetryURL    string              `json:"retry_url,omitempty"`
}
type StreamStats struct {
	Viewers       int     `json:"viewers"`
	Density       float64 `json:"density"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	FPS           float64 `json:"fps"`
	MaxFPS        int     `json:"max_fps"`
	FramesSent    uint64  `json:"frames_sent"`
	FramesDropped uint64  `json:"frames_dropped"`
	Screenshots   uint64  `json:"screenshots"`
	CaptureP95MS  int64   `json:"capture_p95_ms"`
	SendP95MS     int64   `json:"send_p95_ms"`
	InputP95MS    int64   `json:"input_p95_ms"`
	Backlogged    bool    `json:"backlogged"`
}

type TabSnapshot struct {
	WaitingForServer    *ServerWait   `json:"waiting_for_server,omitempty"`
	Stream              *StreamStats  `json:"stream,omitempty"`
	AttachCause         string        `json:"attach_cause,omitempty"`
	HomeSessionID       string        `json:"home_session_id"`
	Group               TabGroup      `json:"group"`
	Position            int64         `json:"position"`
	Pinned              bool          `json:"pinned"`
	Audible             bool          `json:"audible"`
	Muted               bool          `json:"muted"`
	Use                 AgentUse      `json:"use"`
	Life                int64         `json:"life"`
	ClosedAt            time.Time     `json:"closed_at,omitzero"`
	WorkspaceID         string        `json:"workspace_id,omitempty"`
	MonitorPinned       bool          `json:"monitor_pinned,omitempty"`
	NavigationID        uint64        `json:"navigation_id,omitempty"`
	OpenerTabID         string        `json:"opener_tab_id,omitempty"`
	State               TabState      `json:"state,omitempty"`
	CanGoBack           bool          `json:"can_go_back,omitempty"`
	CanGoForward        bool          `json:"can_go_forward,omitempty"`
	Loading             bool          `json:"loading,omitempty"`
	LoadError           *TabLoadError `json:"load_error,omitempty"`
	FaviconURL          string        `json:"favicon_url,omitempty"`
	Scale               float64       `json:"scale,omitempty"`
	LastActivityAt      time.Time     `json:"last_activity_at,omitzero"`
	Origin              *TabOrigin    `json:"origin,omitempty"`
	RuntimeReason       string        `json:"runtime_reason,omitempty"`
	Viewer              *TabViewer    `json:"viewer,omitempty"`
	Zoom                float64       `json:"zoom,omitempty"`
	ColorScheme         string        `json:"color_scheme,omitempty"`
	TabID               string        `json:"tab_id"`
	BrowserProfile      string        `json:"browser_profile"`
	URL                 string        `json:"url"`
	Title               string        `json:"title"`
	Runtime             RuntimeKind   `json:"runtime"`
	Viewport            Viewport      `json:"viewport"`
	Control             ControlState  `json:"control"`
	VaultTainted        bool          `json:"vault_tainted"`
	PendingFileChoosers []FileChooser `json:"pending_file_choosers"`
	PendingDialog       *Dialog       `json:"pending_dialog"`
}
type TabPage struct {
	WindowClose   bool          `json:"window_close,omitempty"`
	Awake         int           `json:"awake"`
	AgentsActive  int           `json:"agents_active"`
	Audible       int           `json:"audible"`
	Catalog       CatalogCursor `json:"catalog"`
	Total         int           `json:"total"`
	PendingLogins int           `json:"pending_logins"`
	Tabs          []TabSnapshot `json:"tabs"`
	NextCursor    string        `json:"next_cursor"`
}
type NavigateRequest struct {
	NavigationID uint64 `json:"navigation_id,omitempty"`
	URL          string `json:"url"`
	Direction    string `json:"direction"`
	Readiness    string `json:"readiness"`
	Reload       bool   `json:"reload"`
	TimeoutMS    int    `json:"timeout_ms"`
}
type NavigateResult struct {
	TabID      string `json:"tab_id"`
	URL        string `json:"url"`
	Title      string `json:"title"`
	LoadError  string `json:"load_error"`
	HTTPStatus int    `json:"http_status"`
}
type SnapshotRequest struct {
	IncludeImage bool `json:"include_image"`
	MaxBytes     int  `json:"max_bytes"`
}
type SnapshotResult struct {
	TabID       string   `json:"tab_id"`
	Generation  uint64   `json:"generation"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Viewport    Viewport `json:"viewport"`
	VisibleText string   `json:"visible_text"`
	Tree        string   `json:"tree"`
	Omitted     []string `json:"omitted"`
	Image       []byte   `json:"image,omitempty"`
}
type SaveScreenshotResult struct {
	TabID          string `json:"tab_id"`
	Title          string `json:"title,omitempty"`
	URL            string `json:"url,omitempty"`
	ArtifactID     string `json:"artifact_id"`
	ArtifactURL    string `json:"artifact_url"`
	ScreenshotPath string `json:"screenshot_path"`
}
type DialogResponse struct {
	Username    string `json:"username,omitempty"     sdk:"-"`
	Password    string `json:"password,omitempty"     sdk:"-"`
	DialogID    string `json:"dialog_id,omitempty"`
	DocumentGen uint64 `json:"document_gen,omitempty"`
	Accept      bool   `json:"accept"`
	PromptText  string `json:"prompt_text,omitempty"`
}
type ActRequest struct {
	Action      string          `json:"action"`
	Ref         string          `json:"ref,omitempty"`
	Selector    string          `json:"selector,omitempty"`
	X           *float64        `json:"x,omitempty"`
	Y           *float64        `json:"y,omitempty"`
	Text        *string         `json:"text,omitempty"`
	SecretRef   string          `json:"secret_ref,omitempty"`
	Values      []string        `json:"values,omitempty"`
	SourceRef   string          `json:"source_ref,omitempty"`
	TargetRef   string          `json:"target_ref,omitempty"`
	Paths       []string        `json:"paths,omitempty"`
	ChooserID   string          `json:"chooser_id,omitempty"`
	Key         string          `json:"key,omitempty"`
	Modifiers   []string        `json:"modifiers,omitempty"`
	DeltaX      *float64        `json:"delta_x,omitempty"`
	DeltaY      *float64        `json:"delta_y,omitempty"`
	Viewport    *Viewport       `json:"viewport,omitempty"`
	Zoom        *float64        `json:"zoom,omitempty"`
	ColorScheme string          `json:"color_scheme,omitempty"`
	Dialog      *DialogResponse `json:"dialog,omitempty"`
	TimeoutMS   int             `json:"timeout_ms,omitempty"`
}
type ActResult struct {
	Warning             string        `json:"warning,omitempty"`
	Leave               string        `json:"leave,omitempty"`
	PopupTabID          string        `json:"popup_tab_id,omitempty"`
	Outcome             ActionOutcome `json:"outcome,omitempty"`
	ErrorCode           ErrorCode     `json:"error_code,omitempty"`
	HumanActionRequired bool          `json:"human_action_required,omitempty"`
	TabID               string        `json:"tab_id"`
	Action              string        `json:"action"`
	URL                 string        `json:"url"`
	Title               string        `json:"title"`
	OK                  bool          `json:"ok"`
	DialogPending       bool          `json:"dialog_pending,omitempty"`
	Epoch               uint64        `json:"epoch"`
}
type WaitRequest struct {
	ControlAvailable bool   `json:"control_available,omitempty"`
	Selector         string `json:"selector"`
	Ref              string `json:"ref"`
	Text             string `json:"text"`
	URLIncludes      string `json:"url_includes"`
	NetworkIdle      bool   `json:"network_idle"`
	TimeoutMS        int    `json:"timeout_ms"`
}
type WaitResult struct {
	Condition string `json:"condition"`
	TabID     string `json:"tab_id"`
	URL       string `json:"url"`
	Matched   bool   `json:"matched"`
	ElapsedMS int64  `json:"elapsed_ms"`
}
type LogsRequest struct {
	Kind       string `json:"kind"`
	Level      string `json:"level"`
	FailedOnly bool   `json:"failed_only"`
	AfterSeq   uint64 `json:"after_seq"`
	Limit      int    `json:"limit"`
}
type LogEntry struct {
	Source     string    `json:"source,omitempty"`
	Line       int       `json:"line,omitempty"`
	Column     int       `json:"column,omitempty"`
	Stack      string    `json:"stack,omitempty"`
	Seq        uint64    `json:"seq"`
	Timestamp  time.Time `json:"timestamp"`
	Kind       string    `json:"kind"`
	Level      string    `json:"level,omitempty"`
	Text       string    `json:"text,omitempty"`
	Method     string    `json:"method,omitempty"`
	URL        string    `json:"url,omitempty"`
	Status     int       `json:"status,omitempty"`
	Failed     bool      `json:"failed,omitempty"`
	ErrorText  string    `json:"error_text,omitempty"`
	DurationMS int64     `json:"duration_ms,omitempty"`
}
type LogsResult struct {
	HasMore          bool       `json:"has_more"`
	TabID            string     `json:"tab_id"`
	Entries          []LogEntry `json:"entries"`
	NextAfterSeq     uint64     `json:"next_after_seq"`
	DroppedBeforeSeq uint64     `json:"dropped_before_seq"`
}
type EvaluateRequest struct {
	Expression   string `json:"expression"`
	AwaitPromise bool   `json:"await_promise"`
	TimeoutMS    int    `json:"timeout_ms"`
}
type EvaluateResult struct {
	TabID string          `json:"tab_id"`
	Value json.RawMessage `json:"value"`
	// LoadError names a navigation that the expression started and Browser denied.
	LoadError *TabLoadError `json:"load_error,omitempty"`
}
type SwitchRuntimeRequest struct {
	Runtime RuntimeKind `json:"runtime"`
	Scope   string      `json:"scope"`
}
type SwitchRuntimeResult struct {
	Runtime      RuntimeKind `json:"runtime"`
	MigratedTabs []string    `json:"migrated_tabs"`
	Warnings     []string    `json:"warnings"`
}
type AnnotationSession struct {
	ID          string    `json:"annotation_session_id"`
	TabID       string    `json:"tab_id"`
	DocumentGen uint64    `json:"document_seq"`
	ExpiresAt   time.Time `json:"expires_at"`
}
type PickRequest struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type PickedTarget struct {
	Binding   FocusedReceiverBinding `json:"binding"`
	SessionID string                 `json:"session_id"`
	Selector  string                 `json:"selector"`
	Summary   string                 `json:"summary"`
}
type StylePreviewRequest struct {
	Target   PickedTarget `json:"target"`
	Property string       `json:"property"`
	Value    string       `json:"value"`
}
type CommitAnnotationRequest struct {
	SessionID    string                `json:"session_id"`
	Comment      string                `json:"comment"`
	Elements     []PickedTarget        `json:"elements"`
	StyleChanges []StylePreviewRequest `json:"style_changes"`
}
type AnnotationRecord struct {
	ID           string `json:"annotation_id"`
	TabID        string `json:"tab_id"`
	AttachmentID string `json:"attachment_id"`
	PageURL      string `json:"page_url"`
	PageTitle    string `json:"page_title"`
	CommitAnnotationRequest
}
type LoginRequest struct {
	Reason             string `json:"reason"`
	ExpectedURLPattern string `json:"expected_url_pattern"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
}
type LoginRequestRecord struct {
	CloseReason   CloseReason `json:"close_reason,omitempty"`
	ID            string      `json:"request_id"`
	TabID         string      `json:"tab_id"`
	SessionID     string      `json:"session_id"`
	Status        string      `json:"status"`
	DeliveryMode  string      `json:"delivery_mode"`
	DeliveryState string      `json:"delivery_state"`
	DeadlineAt    time.Time   `json:"deadline_at"`
	// LoginImport is present only for the local operator.
	LoginImport LoginImportAvailability `json:"login_import,omitempty"`
	CompletedBy LoginCompletedBy        `json:"completed_by,omitempty"`
	LoginRequest
}
type LoginResolution struct {
	Outcome string `json:"outcome"`
}
type ProfileSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	CookieCount int    `json:"cookie_count"`
}
type CreateProfileRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type SetVaultPolicyRequest struct {
	Ref            string   `json:"ref"`
	AllowedOrigins []string `json:"allowed_origins"`
}
type VaultBrowserPolicy struct {
	ProfileID   string `json:"profile_id"`
	WorkspaceID string `json:"workspace_id"`
	SetVaultPolicyRequest
}
type DownloadInfo struct {
	DownloadID string `json:"download_id"`
	Filename   string `json:"filename"`
	Size       int64  `json:"size"`
	State      string `json:"state"`
}
type DownloadList struct {
	Downloads []DownloadInfo `json:"downloads"`
}
type ArtifactHandle struct {
	Filename, MIMEType, Digest string
	Bytes                      int64
	Body                       io.ReadCloser
}
type DevServerInfo struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	SessionID   string `json:"session_id"`
	URL         string `json:"url"`
	Label       string `json:"label"`
}
type AttachBinding struct{ ProfileID, WorkspaceID, TabID, Mode string }
type AttachTicket struct {
	incarnation uint64
	Token       string
	Binding     AttachBinding
	Actor       Actor
	ExpiresAt   time.Time
	takeover    bool
}
type RemovalHandle struct{ ID, WorkspaceID string }
