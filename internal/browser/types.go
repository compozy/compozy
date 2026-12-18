package browser

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

type FocusedReceiverBinding struct {
	FrameID, Origin string
	BackendNodeID   int64
	DocumentGen     uint64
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
	ImportedCount, SkippedCount int
	SkippedHosts                []string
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
	Actor                    Actor
	TabID, URL, ResourceType string
	TopLevel                 bool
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
	ChooserID string   `json:"chooser_id"`
	Accept    []string `json:"accept"`
	Multiple  bool     `json:"multiple"`
}
type Dialog struct {
	Type          string `json:"type"`
	Message       string `json:"message"`
	DefaultPrompt string `json:"default_prompt"`
}
type TabSnapshot struct {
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
	URL       string `json:"url"`
	Direction string `json:"direction"`
	Readiness string `json:"readiness"`
	Reload    bool   `json:"reload"`
	TimeoutMS int    `json:"timeout_ms"`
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
	Accept     bool   `json:"accept"`
	PromptText string `json:"prompt_text,omitempty"`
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
	ColorScheme string          `json:"color_scheme,omitempty"`
	Dialog      *DialogResponse `json:"dialog,omitempty"`
	TimeoutMS   int             `json:"timeout_ms,omitempty"`
}
type ActResult struct {
	TabID  string `json:"tab_id"`
	Action string `json:"action"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	OK     bool   `json:"ok"`
	Epoch  uint64 `json:"epoch"`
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
	Runtime RuntimeKind
	Scope   string
}
type SwitchRuntimeResult struct {
	Runtime                RuntimeKind
	MigratedTabs, Warnings []string
}
type AnnotationSession struct {
	ID, TabID   string
	DocumentGen uint64
	ExpiresAt   time.Time
}
type PickRequest struct{ X, Y float64 }
type PickedTarget struct {
	Binding                      FocusedReceiverBinding
	SessionID, Selector, Summary string
}
type StylePreviewRequest struct {
	Target          PickedTarget
	Property, Value string
}
type CommitAnnotationRequest struct {
	SessionID, Comment string
	Elements           []PickedTarget
	StyleChanges       []StylePreviewRequest
}
type BrowserAnnotationRecord struct {
	ID, TabID, AttachmentID, PageURL, PageTitle string
	CommitAnnotationRequest
}
type LoginRequest struct {
	Reason, ExpectedURLPattern string
	TimeoutSeconds             int
}
type LoginRequestRecord struct {
	ID, TabID, SessionID, Status, DeliveryMode, DeliveryState string
	DeadlineAt                                                time.Time
	LoginRequest
}
type LoginResolution struct{ Outcome string }
type BrowserProfileSummary struct {
	ID, Name, Kind string
	CookieCount    int
}
type CreateProfileRequest struct{ ID, Name string }
type CookieImportSource struct{ Browser, Profile, Availability string }
type ImportCookiesRequest struct {
	Source                      CookieImportSource
	HostFilter, ImportConsentID string
}
type SetVaultPolicyRequest struct {
	Ref            string
	AllowedOrigins []string
}
type VaultBrowserPolicy struct {
	ProfileID, WorkspaceID string
	SetVaultPolicyRequest
}
type JournalListRequest struct {
	TabID, SessionID, Kind, Cursor string
	Since, Until                   time.Time
	Limit                          int
}
type JournalEntry struct {
	ID, TabID, Kind, Summary, URL, ArtifactID string
	CreatedAt                                 time.Time
}
type JournalPage struct {
	Entries    []JournalEntry
	NextCursor string
}
type JournalExportRequest struct {
	JournalListRequest
	Format string
}
type JournalExport struct {
	Format    string
	Content   []byte
	Artifacts []string
}
type ArtifactHandle struct {
	Filename, MIMEType, Digest string
	Bytes                      int64
	Body                       io.ReadCloser
}
type DevServerInfo struct{ SessionID, URL, Label string }
type AttachBinding struct{ ProfileID, WorkspaceID, TabID, Mode string }
type AttachTicket struct {
	Token     string
	Binding   AttachBinding
	Actor     Actor
	ExpiresAt time.Time
}
type RemovalHandle struct{ ID, WorkspaceID string }
