package mcp

import (
	"context"
	"crypto/rand"

	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
)

const (
	hostedMCPKey = "mcp"
)

const (
	// HostedServerName identifies the daemon server on both transports.
	HostedServerName = toolmeta.HostedServerName
	hostedNonceBytes = 32
	hostedBindBytes  = 24
)

var (
	ErrHostedDisabled         = errors.New("mcp: hosted MCP is disabled")
	ErrHostedSessionRequired  = errors.New("mcp: hosted MCP session id is required")
	ErrHostedNonceRequired    = errors.New("mcp: hosted MCP bind nonce is required")
	ErrHostedNonceInvalid     = errors.New("mcp: hosted MCP bind nonce is invalid")
	ErrHostedNonceExpired     = errors.New("mcp: hosted MCP bind nonce expired")
	ErrHostedBindRequired     = errors.New("mcp: hosted MCP bind id is required")
	ErrHostedBindTimeout      = errors.New("mcp: hosted MCP bind did not establish before the launch deadline")
	ErrHostedBindNotFound     = errors.New("mcp: hosted MCP bind not found")
	ErrHostedRunRequired      = errors.New("mcp: hosted MCP active run identity is required")
	ErrHostedPeerInvalid      = errors.New("mcp: hosted MCP peer validation failed")
	ErrHostedBinaryInvalid    = errors.New("mcp: hosted MCP binary validation failed")
	ErrHostedRegistryRequired = errors.New("mcp: hosted MCP registry is required")
)

// HostedRegistry resolves the daemon-owned tool registry at call time.
type HostedRegistry func() tools.Registry

// HostedProjectionGeneration identifies one complete authoritative projection state.
// Returning known=false keeps projection reads uncached.
type HostedProjectionGeneration func(context.Context, tools.Scope) (generation string, known bool)

// HostedResumeWaiter reports the exact successor of a run during an async answer.
// A true third result and an empty run mean that the transfer failed.
type HostedResumeWaiter func(
	ctx context.Context, sessionID, originRun string,
) (runID string, generation int64, transferred bool)

// HostedToolsLossReporter prepares one durable report for repeated delivery attempts.
type HostedToolsLossReporter func(context.Context, string) (func(context.Context) error, error)

// HostedConfig configures hosted MCP launch and bind validation.
type HostedConfig struct {
	HeldActions       func(context.Context, string) bool
	SchemaMaxBytes    func() int
	ProxyClient       HostedProxyClient
	ComponentRenderer ComponentRenderer
	ActiveTurnID      func(context.Context, string, string, int64) string
	AwaitResume       HostedResumeWaiter
	Enabled           bool
	BindNonceTTL      time.Duration
	// MaxCodexProxies limits concurrent projections per launch. Zero selects the maximum of 16.
	MaxCodexProxies      int
	ExpectedBinary       string
	HomePaths            compozyconfig.HomePaths
	Registry             HostedRegistry
	ProjectionGeneration HostedProjectionGeneration
	// ProjectionEpoch reports the daemon invalidation epoch that forces a stream rebuild without a generation.
	ProjectionEpoch func() uint64
	Logger          *slog.Logger
	Now             func() time.Time
	NonceReader     func([]byte) error

	// ProjectionChanges returns a channel closed by the next daemon epoch advance; streams block on it.
	ProjectionChanges func() <-chan struct{}
	// ProjectionFailed runs when the first tool list of a started agent could not be built.
	ProjectionFailed func(ctx context.Context, sessionID string)
	// ToolsLost prepares a report when a launch stays without a confirmed proxy.
	ToolsLost HostedToolsLossReporter
	// ToolsLossGrace is the delay before a loss report and the disconnected proxy check interval.
	ToolsLossGrace time.Duration
	// ToolsReportTimeout is the timeout for one loss report attempt.
	ToolsReportTimeout time.Duration
	// StreamRefresh is the projection stream fallback re-read interval during a run; zero selects
	// HostedProjectionFallbackRefresh. A stream without a run waits longer.
	StreamRefresh time.Duration
}

// HostedService owns session-scoped hosted MCP launch and bind lifecycle.
type HostedService struct {
	heldActions       func(context.Context, string) bool
	schemaMaxBytes    func() int
	proxyClient       HostedProxyClient
	componentRenderer ComponentRenderer
	activeTurnID      func(context.Context, string, string, int64) string
	awaitResume       HostedResumeWaiter
	mu                sync.Mutex

	enabled              bool
	bindNonceTTL         time.Duration
	maxCodexProxies      int
	expectedBinary       string
	homePaths            compozyconfig.HomePaths
	registry             HostedRegistry
	projectionGeneration HostedProjectionGeneration
	projectionEpoch      func() uint64
	projectionChanges    func() <-chan struct{}
	projectionFailed     func(ctx context.Context, sessionID string)
	toolsLost            HostedToolsLossReporter
	toolsLossGrace       time.Duration
	toolsReportTimeout   time.Duration
	streamRefresh        time.Duration
	logger               *slog.Logger
	now                  func() time.Time
	nonceReader          func([]byte) error
	peerAlive            func(pid int) bool
	inspectProcess       func(int) (procutil.ScannedProcess, error)
	watchesStopped       bool
	watchCallbacks       int
	watchesDrained       chan struct{}

	launches           map[string]*hostedLaunchRecord
	binds              map[string]*hostedBindRecord
	projectionCache    hostedProjectionCache
	sharedProjections  hostedSharedProjectionCache
	snapshotEncodings  hostedSnapshotEncodings
	listedProjections  hostedListedProjections
	projectionListings hostedProjectionListings
	// observationSlots bounds concurrent projection observations; nil leaves them unbounded.
	observationSlots chan struct{}
}

// HostedLaunchRequest describes one session-bound MCP launch.
type HostedLaunchRequest struct {
	Codex       bool
	EagerTools  bool
	Automation  bool
	SessionID   string
	ProfileID   string
	WorkspaceID string
	WorktreeID  string
	AgentName   string
}

// HostedBindRequest is sent by the stdio proxy immediately after ACP starts it.
type HostedBindRequest struct {
	SessionID string `json:"session_id"`
	Nonce     string `json:"bind_nonce"`
}

// HostedBindResponse proves a hosted proxy has bound to one launch record.
type HostedBindResponse struct {
	HeldActions bool                    `json:"held_actions,omitempty"`
	Catalog     tools.AdvertisedCatalog `json:"catalog"`
	BindID      string                  `json:"bind_id"`
	Scope       tools.Scope             `json:"scope"`
	Tools       []tools.ToolView        `json:"tools"`
	Digest      string                  `json:"digest"`
}

// HostedProjectionResponse is a full session-callable projection snapshot.
type HostedProjectionResponse struct {
	shortSchemas []*shortSchema
	Catalog      tools.AdvertisedCatalog `json:"catalog"`
	Tools        []tools.ToolView        `json:"tools"`
	Digest       string                  `json:"digest"`
}

// HostedCallRequest invokes one hosted MCP tool through the registry.
type HostedCallRequest struct {
	routedBy           tools.ToolID
	DiscoverTools      bool            `json:"discover_tools,omitempty"`
	ReportWaitProgress bool            `json:"report_wait_progress,omitempty"`
	BindID             string          `json:"bind_id"`
	ToolName           string          `json:"tool_name"`
	ToolCallID         string          `json:"tool_call_id,omitempty"`
	CorrelationID      string          `json:"correlation_id,omitempty"`
	Input              json.RawMessage `json:"input,omitempty"`
}

// HostedCallResponse carries the canonical registry result envelope.
type HostedCallResponse struct {
	EffectiveToolID    tools.ToolID `json:"effective_tool_id,omitempty"`
	RequiresStructured bool         `json:"requires_structured,omitempty"`
	afterResponse      func()

	Result            tools.ToolResult `json:"result"`
	DiscoveredToolIDs []tools.ToolID   `json:"discovered_tool_ids,omitempty"`
}

// HostedReleaseRequest releases one active bind record.
type HostedReleaseRequest struct {
	BindID string `json:"bind_id"`
}

type hostedLaunchRecord struct {
	direct           *hostedHTTPServer
	codex            bool
	parent           hostedParent
	bindIDs          []string
	everReady        bool
	retired          map[int]time.Time
	watch            *time.Timer
	lossBase         context.Context
	cancelLossBase   context.CancelFunc
	cancelLoss       context.CancelFunc
	toolsReport      *hostedToolsReport
	watchStartup     bool
	toolsMissingAt   time.Time
	eagerTools       bool
	projectionFailed bool
	readiness        changeSignal
	readyBindID      string
	sessionID        string
	profileID        string
	workspaceID      string
	worktreeID       string
	agentName        string
	automation       bool
	nonceHash        string
	expiresAt        time.Time
	armed            bool
	expectedBin      string
	createdAt        time.Time
	established      bool
	everBound        bool
	correlationID    string
	runID            string
	lastRunID        string
	generation       int64
	bindID           string
	// runTrace lives exactly as long as runID: set by BindRun, moved to last by ReleaseRun.
	runTrace hostedRunTrace
}

type hostedBindRecord struct {
	pendingReceipts   int
	proxyStarted      time.Time
	openStreams       int
	codex             bool
	initialToolDigest string
	initialCatalog    tools.AdvertisedCatalog
	servedDigest      string
	initialDeadline   time.Time
	eagerTools        bool
	digestMemo        *hostedProjectionDigestMemo
	releaseCatalog    func()
	bindID            string
	sessionID         string
	profileID         string
	workspaceID       string
	worktreeID        string
	agentName         string
	automation        bool
	expectedBin       string
	peer              PeerInfo
	createdAt         time.Time
	correlationID     string
	runID             string
	lastRunID         string
	generation        int64
	runTrace          hostedRunTrace
	// runStarts wakes the projection stream of this bind; record clones share it.
	runStarts *changeSignal
	// released ends the projection stream of this bind; record clones share it.
	released *changeSignal
	// flight is the first projection of this bind until its proxy confirms the bind.
	flight *hostedBindFlight
}

// NewHostedService builds a hosted MCP lifecycle service.
func NewHostedService(cfg *HostedConfig) (*HostedService, error) {
	if cfg == nil {
		return nil, errors.New("mcp: hosted MCP config is required")
	}
	now := cfg.Now
	if now == nil {
		now = func() time.Time {
			return time.Now().UTC()
		}
	}
	nonceReader := cfg.NonceReader
	if nonceReader == nil {
		nonceReader = func(dst []byte) error {
			_, err := rand.Read(dst)
			return err
		}
	}
	ttl := cfg.BindNonceTTL
	if ttl <= 0 {
		ttl = compozyconfig.DefaultHostedMCPBindNonceTTLSeconds * time.Second
	}
	limit := cfg.MaxCodexProxies
	if limit < 0 || limit > maxHostedCodexProxies {
		return nil, fmt.Errorf("mcp: MaxCodexProxies must be between 0 and %d", maxHostedCodexProxies)
	}
	if limit == 0 {
		limit = maxHostedCodexProxies
	}
	lossGrace := cfg.ToolsLossGrace
	if lossGrace <= 0 {
		lossGrace = defaultHostedToolsLossGrace
	}
	reportTimeout := cfg.ToolsReportTimeout
	if reportTimeout <= 0 {
		reportTimeout = defaultHostedToolsReportTimeout
	}
	expected, err := normalizeExecutablePath(cfg.ExpectedBinary)
	if err != nil {
		return nil, fmt.Errorf("mcp: normalize hosted MCP binary: %w", err)
	}
	return &HostedService{
		schemaMaxBytes:       cfg.SchemaMaxBytes,
		proxyClient:          cfg.ProxyClient,
		componentRenderer:    cfg.ComponentRenderer,
		heldActions:          cfg.HeldActions,
		activeTurnID:         cfg.ActiveTurnID,
		awaitResume:          cfg.AwaitResume,
		enabled:              cfg.Enabled,
		bindNonceTTL:         ttl,
		maxCodexProxies:      limit,
		expectedBinary:       expected,
		homePaths:            cfg.HomePaths,
		registry:             cfg.Registry,
		projectionGeneration: cfg.ProjectionGeneration,
		projectionEpoch:      cfg.ProjectionEpoch,
		projectionChanges:    cfg.ProjectionChanges,
		projectionFailed:     cfg.ProjectionFailed,
		toolsLost:            cfg.ToolsLost,
		toolsLossGrace:       lossGrace,
		toolsReportTimeout:   reportTimeout,
		streamRefresh:        cfg.StreamRefresh,
		logger:               cfg.Logger,
		now:                  now,
		nonceReader:          nonceReader,
		peerAlive:            procutil.Alive,
		inspectProcess:       procutil.InspectProcess,
		launches:             make(map[string]*hostedLaunchRecord),
		binds:                make(map[string]*hostedBindRecord),
		projectionCache:      newHostedProjectionCache(),
		observationSlots:     make(chan struct{}, hostedConcurrentObservations),
	}, nil
}

// Launch mints a nonce for one provider runtime and retires every proxy of the previous launch.
func (s *HostedService) Launch(ctx context.Context, req HostedLaunchRequest) (compozyconfig.MCPServer, error) {
	if err := ctxErr(ctx); err != nil {
		return compozyconfig.MCPServer{}, err
	}
	if s == nil || !s.enabled {
		return compozyconfig.MCPServer{}, ErrHostedDisabled
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		return compozyconfig.MCPServer{}, ErrHostedSessionRequired
	}
	nonce, err := s.randomToken(hostedNonceBytes)
	if err != nil {
		return compozyconfig.MCPServer{}, fmt.Errorf("mcp: mint hosted MCP nonce: %w", err)
	}
	correlation, err := s.randomToken(hostedBindBytes)
	if err != nil {
		return compozyconfig.MCPServer{}, fmt.Errorf("mcp: mint hosted MCP correlation id: %w", err)
	}
	now := s.now().UTC()
	record := &hostedLaunchRecord{
		codex:         req.Codex,
		eagerTools:    req.EagerTools,
		sessionID:     sessionID,
		profileID:     strings.TrimSpace(req.ProfileID),
		workspaceID:   strings.TrimSpace(req.WorkspaceID),
		worktreeID:    strings.TrimSpace(req.WorktreeID),
		agentName:     strings.TrimSpace(req.AgentName),
		automation:    req.Automation,
		nonceHash:     tokenHash(nonce),
		expectedBin:   s.expectedBinary,
		createdAt:     now,
		correlationID: correlation,
	}

	unlock := s.lockToolsTransition(ctx, sessionID, nil)
	if err := ctx.Err(); err != nil {
		if unlock != nil {
			unlock()
		}
		return compozyconfig.MCPServer{}, fmt.Errorf("mcp: install hosted launch: %w", err)
	}
	record.lossBase, record.cancelLossBase = context.WithCancel(context.WithoutCancel(ctx))
	previous := s.revokeLaunchLocked(sessionID)
	s.launches[sessionID] = record
	unlock()
	s.releaseRevokedLaunch(previous)

	env := map[string]string{}
	if home := strings.TrimSpace(s.homePaths.HomeDir); home != "" {
		env["COMPOZY_HOME"] = home
	}
	return compozyconfig.MCPServer{
		Name:      HostedServerName,
		Transport: compozyconfig.MCPServerTransportStdio,
		Command:   s.expectedBinary,
		Args:      []string{"tool", hostedMCPKey, "--session", sessionID, toolmeta.HostedBindNonceFlag, nonce},
		Env:       env,
	}, nil
}

// ArmLaunch starts the first-bind window after the ACP provider has initialized.
func (s *HostedService) ArmLaunch(ctx context.Context, sessionID string) (err error) {
	sessionID = strings.TrimSpace(sessionID)
	target := s.launchRecord(sessionID)
	defer func() {
		if err != nil {
			s.discardUnarmedLaunch(sessionID, target)
		}
	}()

	if err := ctxErr(ctx); err != nil {
		return err
	}
	if s == nil || !s.enabled {
		return ErrHostedDisabled
	}
	if sessionID == "" {
		return ErrHostedSessionRequired
	}

	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.launches[sessionID]
	if record == nil || record != target || record.nonceHash == "" {
		return ErrHostedNonceInvalid
	}
	if record.armed {
		return nil
	}
	record.expiresAt = now.Add(s.bindNonceTTL)
	record.armed = true
	return nil
}

func (s *HostedService) launchRecord(sessionID string) *hostedLaunchRecord {
	if s == nil || sessionID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.launches[sessionID]
}

func (s *HostedService) discardUnarmedLaunch(sessionID string, target *hostedLaunchRecord) {
	if s == nil || sessionID == "" || target == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if record := s.launches[sessionID]; record == target && !record.armed {
		record.revoke()
		delete(s.launches, sessionID)
	}
}
