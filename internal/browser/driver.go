// Package browser owns browser tab state and driver contracts.
package browser

import (
	"context"
	"encoding/json"
	"time"
)

type RuntimeKind string

const (
	RuntimeAuto     RuntimeKind = "auto"
	RuntimeDesktop  RuntimeKind = "desktop"
	RuntimeHeadless RuntimeKind = "headless"
)

type ActorKind string

const (
	ActorHuman     ActorKind = "human"
	ActorAgent     ActorKind = "agent"
	ActorExtension ActorKind = "extension"
	ActorApp       ActorKind = "app"
	ActorSystem    ActorKind = "system"
)

// Actor is derived strictly from authenticated transport credentials (see Actor Derivation Table).
type Actor struct {
	TurnStartedAt time.Time
	Kind          ActorKind
	ID            string // client_id | "operator" | device_id | session_id | ext_id | app_token_id
	ProfileID     string
	WorkspaceID   string
	RunID         string // active prompt run ID for ActorAgent (verified via Sessions.ActivePromptRun)
	RunGeneration uint64 // active run generation for ActorAgent
	LoopRunID     string // optional; set when called inside a Loop execution
	IsOperator    bool   // true only for local human:operator/verified local client or remote:admin
	AppAllowed    bool   // true for ActorApp only on explicitly permitted operations
}

// TurnStartedAt describes reveal timing. It is not part of actor identity.
func (a Actor) sameIdentity(b Actor) bool {
	a.TurnStartedAt, b.TurnStartedAt = time.Time{}, time.Time{}
	return a == b
}

func (a Actor) OwnerKey() string { return string(a.Kind) + ":" + a.ID }

type CDPEvent struct {
	SessionID string // empty for root page session; non-empty for flattened OOPIF child target
	Method    string
	Params    json.RawMessage
	Order     uint64 `json:"-"`
}

// CookieJar is the cookie store of one browser profile in one runtime. The caller holds the profile lease.
type CookieJar interface {
	// ExportCookies returns each cookie, also one with an opaque partition, which no call can set again.
	ExportCookies(ctx context.Context) ([]Cookie, error)
	// ImportCookies clears the store first. Only the restore of a checkpoint into an empty jar uses it.
	ImportCookies(ctx context.Context, cookies []Cookie) (CookieImportReport, error)
	// MergeCookies sets cookies from the login record and deletes the other cookies of the given sites. It
	// never clears the store. The headless driver sets the given cookies without an expiry.
	MergeCookies(ctx context.Context, set []Cookie, removeSites []string) error
	// ReplaceCookies moves a jar in a runtime switch. Cookies keep their expiry. It replaces every site
	// that is not in keepSites, and never clears the store.
	ReplaceCookies(ctx context.Context, cookies []Cookie, keepSites []string) error
	// RemoveCookies deletes the given cookies if the browser did not change them after their export.
	RemoveCookies(ctx context.Context, cookies []Cookie) error
}

// PageDriver abstracts one browser page across headless Chromium (--remote-debugging-pipe)
// and Electron <webview> (UDS desktop relay).
type PageDriver interface {
	Runtime() RuntimeKind
	DriverGeneration() uint64
	// Call sends one CDP command addressed to root (cdpSessionID=="") or a flattened child session.
	// If expectedEpoch > 0, the driver rejects mutating calls (Input.*, Page.navigate,
	// Runtime.evaluate, DOM.setFileInputFiles) whose epoch lags the driver's fencedEpoch.
	Call(ctx context.Context, cdpSessionID string, expectedEpoch uint64, method string, params any, result any) error
	// FenceTakeover immediately bumps the driver's fencedEpoch, cancels/drains submitted work
	// (up to 250 ms), releases held mouse/key inputs, and invalidates generation on timeout/drop.
	FenceTakeover(ctx context.Context, newEpoch uint64) error
	// FillFocusedIfMatched atomically re-verifies active backendNodeId, document_gen, and origin
	// inside the executing driver right before Input.insertText, aborting with zero input on drift.
	FillFocusedIfMatched(
		ctx context.Context,
		cdpSessionID string,
		expectedEpoch uint64,
		binding FocusedReceiverBinding,
		plaintext string,
	) error
	SubscribeEvents(ctx context.Context) (<-chan CDPEvent, error)
	CookieJar
	NotifyPointer(ctx context.Context, event PointerEvent) error
	SetAgentTurnActive(ctx context.Context, active bool) error
	Close(ctx context.Context) error
}

// Consumer-side bridge interfaces implemented in internal/daemon (keeping internal/browser decoupled):
type CookieCipher interface {
	Seal(plaintext []byte, aad []byte) ([]byte, error)
	Open(ciphertext []byte, aad []byte) ([]byte, error)
}

type SessionAttachmentWriter interface {
	StorePNG(
		ctx context.Context,
		profileID, workspaceID, sessionID, filename string,
		png []byte,
	) (attachmentID string, err error)
}

type CoreService interface {
	EngineStatus(ctx context.Context) (EngineStatus, error)
	EnsureEngine(ctx context.Context, actor Actor) (EngineStatus, error)
	Open(ctx context.Context, actor Actor, req OpenRequest) (TabSnapshot, error)
	List(ctx context.Context, actor Actor, req ListRequest) (TabPage, error)
	Get(ctx context.Context, actor Actor, tabID string) (TabSnapshot, error)
	Close(ctx context.Context, actor Actor, tabID string) error
	Navigate(ctx context.Context, actor Actor, tabID string, req NavigateRequest) (NavigateResult, error)
	Snapshot(ctx context.Context, actor Actor, tabID string, req SnapshotRequest) (SnapshotResult, error)
	SaveScreenshot(ctx context.Context, actor Actor, tabID string) (SaveScreenshotResult, error)
	Act(ctx context.Context, actor Actor, tabID string, req ActRequest) (ActResult, error)
	Wait(ctx context.Context, actor Actor, tabID string, req WaitRequest) (WaitResult, error)
	Logs(ctx context.Context, actor Actor, tabID string, req LogsRequest) (LogsResult, error)
	Evaluate(ctx context.Context, actor Actor, tabID string, req EvaluateRequest) (EvaluateResult, error)
	SetControl(ctx context.Context, actor Actor, tabID string, action ControlAction) (ControlState, error)
	GetArtifact(ctx context.Context, actor Actor, artifactID string) (ArtifactHandle, error)
	MintAttachTicket(ctx context.Context, actor Actor, binding AttachBinding) (AttachTicket, error)
	PrepareWorkspaceRemoval(ctx context.Context, workspaceID string) (RemovalHandle, error)
	CommitWorkspaceRemoval(ctx context.Context, handle RemovalHandle) error
	RollbackWorkspaceRemoval(ctx context.Context, handle RemovalHandle) error
	CloseLoopRunTabs(ctx context.Context, loopRunID string, reason CloseReason) error
}

type Service interface {
	CoreService
	SwitchRuntime(ctx context.Context, actor Actor, tabID string, req SwitchRuntimeRequest) (SwitchRuntimeResult, error)
	StartAnnotation(ctx context.Context, actor Actor, tabID string) (AnnotationSession, error)
	Pick(ctx context.Context, actor Actor, tabID string, req PickRequest) (PickedTarget, error)
	PreviewAnnotationStyle(ctx context.Context, actor Actor, tabID, sessionID string, req StylePreviewRequest) error
	CommitAnnotation(
		ctx context.Context,
		actor Actor,
		tabID, sessionID string,
		req CommitAnnotationRequest,
	) (AnnotationRecord, error)
	CancelAnnotation(ctx context.Context, actor Actor, tabID, sessionID string) error
	RequestLogin(ctx context.Context, actor Actor, tabID string, req LoginRequest) (LoginRequestRecord, error)
	ResolveLogin(ctx context.Context, actor Actor, tabID, reqID string, res LoginResolution) (LoginRequestRecord, error)
	ListProfiles(ctx context.Context, actor Actor) ([]ProfileSummary, error)
	CreateProfile(ctx context.Context, actor Actor, req CreateProfileRequest) (ProfileSummary, error)
	ClearProfile(ctx context.Context, actor Actor, browserProfileID string) error
	DeleteProfile(ctx context.Context, actor Actor, browserProfileID string) error
	ListVaultPolicies(ctx context.Context, actor Actor) ([]VaultBrowserPolicy, error)
	SetVaultPolicy(ctx context.Context, actor Actor, req SetVaultPolicyRequest) (VaultBrowserPolicy, error)
	DeleteVaultPolicy(ctx context.Context, actor Actor, ref string) error
	ListJournal(ctx context.Context, actor Actor, req JournalListRequest) (JournalPage, error)
	ExportJournal(ctx context.Context, actor Actor, req JournalExportRequest) (JournalExport, error)
	ListDevServers(ctx context.Context, actor Actor) ([]DevServerInfo, error)
}
