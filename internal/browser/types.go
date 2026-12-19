package browser

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

type FocusedReceiverBinding struct {
	FrameID       string `json:"frame_id"`
	Origin        string `json:"origin"`
	BackendNodeID int64  `json:"backend_node_id"`
	DocumentGen   uint64 `json:"document_gen"`
}

type PointerEvent struct {
	X, Y          float64
	Action, Owner string
	Epoch         uint64
}

type Cookie struct {
	Name, Value, Domain, Path, SameSite, PartitionKey string
	Expires                                           float64
	HTTPOnly, Secure, Session                         bool
}

type CookieImportReport struct {
	ImportedCount int      `json:"imported_count"`
	SkippedCount  int      `json:"skipped_count"`
	SkippedHosts  []string `json:"skipped_hosts"`
}

type WindowReconciler interface {
	ReconcileBrowserWindows(ctx context.Context, profileID, workspaceID string, openTabIDs []string) error
}
type AttentionNotifier interface {
	NotifyLogin(ctx context.Context, actor Actor, request LoginRequestRecord) error
}
type SessionWaker interface {
	WakeSession(ctx context.Context, sessionID, messageID, message string) error
}
type ProcessSnapshotter interface {
	DevServers(ctx context.Context, actor Actor) ([]DevServerInfo, error)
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
	// Only restoration supplies previous display settings.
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
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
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
	CloseByUser         CloseReason = "closed_by_user"
	CloseByAgent        CloseReason = "closed_by_agent"
	CloseIdle           CloseReason = "idle"
	CloseLoopCanceled   CloseReason = "loop_cancelled" //nolint:misspell // Browser wire spelling.
	CloseProfileCleared CloseReason = "profile_cleared"
	CloseRuntimeSwitch  CloseReason = "runtime_switch"
	CloseCrashed        CloseReason = "crashed"
)

type TabOrigin struct {
	CreatorKind ActorKind `json:"creator_kind"`
	Background  bool      `json:"background"`
}
type TabViewer struct {
	CanDrive bool `json:"can_drive"`
	Driving  bool `json:"driving"`
	CanClose bool `json:"can_close"`
}
type TabLoadError struct {
	Code string `json:"code"`
	URL  string `json:"url"`
}
type TabSnapshot struct {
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
	Tabs       []TabSnapshot `json:"tabs"`
	NextCursor string        `json:"next_cursor"`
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
	ArtifactID     string `json:"artifact_id"`
	ArtifactURL    string `json:"artifact_url"`
	ScreenshotPath string `json:"screenshot_path"`
}
type DialogResponse struct {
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
	Selector    string `json:"selector"`
	Ref         string `json:"ref"`
	Text        string `json:"text"`
	URLIncludes string `json:"url_includes"`
	NetworkIdle bool   `json:"network_idle"`
	TimeoutMS   int    `json:"timeout_ms"`
}
type WaitResult struct {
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
	ID            string    `json:"request_id"`
	TabID         string    `json:"tab_id"`
	SessionID     string    `json:"session_id"`
	Status        string    `json:"status"`
	DeliveryMode  string    `json:"delivery_mode"`
	DeliveryState string    `json:"delivery_state"`
	DeadlineAt    time.Time `json:"deadline_at"`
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
type CookieImportSource struct {
	Browser      string `json:"browser"`
	Profile      string `json:"profile"`
	Availability string `json:"availability"`
}
type ImportCookiesRequest struct {
	Source          CookieImportSource `json:"source"`
	HostFilter      string             `json:"host_filter"`
	ImportConsentID string             `json:"import_consent_id"`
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
type JournalListRequest struct {
	Outcome   ActionOutcome `json:"outcome,omitempty"`
	ActorKind ActorKind     `json:"actor_kind,omitempty"`
	Q         string        `json:"q,omitempty"`
	TabID     string        `json:"tab_id"`
	SessionID string        `json:"session_id"`
	Kind      string        `json:"kind"`
	Cursor    string        `json:"cursor"`
	Since     time.Time     `json:"since"`
	Until     time.Time     `json:"until"`
	Limit     int           `json:"limit"`
}
type JournalEntry struct {
	ActorKind  ActorKind      `json:"actor_kind,omitempty"`
	ActorLabel string         `json:"actor_label,omitempty"`
	SessionID  string         `json:"session_id,omitempty"`
	TabTitle   string         `json:"tab_title,omitempty"`
	DurationMS int64          `json:"duration_ms,omitempty"`
	Detail     *JournalDetail `json:"detail,omitempty"`
	Outcome    ActionOutcome  `json:"outcome,omitempty"`
	ErrorCode  ErrorCode      `json:"error_code,omitempty"`
	ID         string         `json:"id"`
	TabID      string         `json:"tab_id"`
	Kind       string         `json:"kind"`
	Summary    string         `json:"summary"`
	URL        string         `json:"url"`
	ArtifactID string         `json:"artifact_id"`
	CreatedAt  time.Time      `json:"created_at"`
}
type JournalDetail struct {
	Action     string `json:"action,omitempty"`
	TargetRole string `json:"target_role,omitempty"`
	TargetName string `json:"target_name,omitempty"`
}
type JournalFacet struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}
type JournalFacets struct {
	Outcomes []JournalFacet `json:"outcomes"`
	Tabs     []JournalFacet `json:"tabs"`
	Sessions []JournalFacet `json:"sessions"`
	Kinds    []JournalFacet `json:"kinds"`
	Actors   []JournalFacet `json:"actors"`
}
type RecentVisit struct {
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	VisitedAt time.Time `json:"visited_at"`
}
type RecentVisits struct {
	Visits []RecentVisit `json:"visits"`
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
type JournalPage struct {
	Entries    []JournalEntry `json:"entries"`
	NextCursor string         `json:"next_cursor"`
}
type JournalExportRequest struct {
	JournalListRequest
	Format string `json:"format"`
}
type JournalExport struct {
	Format    string   `json:"format"`
	Content   []byte   `json:"bundle_base64"`
	Artifacts []string `json:"artifacts"`
}
type ArtifactHandle struct {
	Filename, MIMEType, Digest string
	Bytes                      int64
	Body                       io.ReadCloser
}
type DevServerInfo struct {
	SessionID string `json:"session_id"`
	URL       string `json:"url"`
	Label     string `json:"label"`
}
type AttachBinding struct{ ProfileID, WorkspaceID, TabID, Mode string }
type AttachTicket struct {
	Token     string
	Binding   AttachBinding
	Actor     Actor
	ExpiresAt time.Time
}
type RemovalHandle struct{ ID, WorkspaceID string }
