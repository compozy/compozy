package worktree

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"golang.org/x/sync/semaphore"
)

type Workspace struct {
	ID   string
	Name string
	Root string
	// AdditionalDirs are the registered extra workspace directories (add_dirs),
	// as absolute paths on this machine. Used to resolve portable move grants.
	AdditionalDirs []string
	Worktrees      config.WorktreesConfig
	WorktreesRoot  string
}

type WorkspaceResolver interface {
	ResolveWorktreeWorkspace(context.Context, string, string) (Workspace, error)
	ListWorktreeWorkspaces(context.Context) ([]Workspace, error)
}

type SessionGuard interface {
	HasActiveSession(context.Context, string, string) (bool, error)
	// ActiveSessionWorktrees returns the IDs of all worktrees that a live session owns.
	ActiveSessionWorktrees(context.Context) (map[string]bool, error)
}

// BoundSessionGuard reports whether any unarchived session, live or stopped, still
// binds a worktree. A keep-branch removal requires it: the checkout it removes must
// not be one another listed session still uses.
type BoundSessionGuard interface {
	HasUnarchivedSession(context.Context, string, string) (bool, error)
}

// CheckoutReservations excludes file restoration during worktree mutations.
type CheckoutReservations interface {
	EnterShared(context.Context, string) (func(), error)
}

type Service struct {
	checkouts           CheckoutReservations
	pullRequests        *PullRequestService
	store               Store
	runner              GitRunner
	capability          *CapabilityGate
	resolver            WorkspaceResolver
	sessions            SessionGuard
	deliverySessions    ManagedDeliverySessions
	locks               *RepositoryLocks
	checkoutSlots       *semaphore.Weighted
	usage               *worktreeUsageLocks
	hooks               HookDispatcher
	events              EventSink
	forge               ForgeProvider
	hosts               *sshHosts
	prTemplates         prTemplateCache
	forgeCapabilitiesMu sync.Mutex
	forgeCapabilities   map[string]*ForgeCapabilities
	config              config.WorktreesConfig
	root                string
	now                 func() time.Time
	newID               func(string) (string, error)
	getenv              func(string) string
	environ             func() []string
	logger              *slog.Logger
	configMu            sync.RWMutex
	cacheMu             sync.Mutex
	discovery           map[string]discoveryCacheEntry
	cacheEpoch          uint64
	scans               *discoveryScans
	catalogMu           sync.Mutex
	catalog             *catalogBroadcaster
	createMu            sync.Mutex
	creates             map[string]*createOperation
	exitMu              sync.Mutex
	exits               map[string]*exitOperationControl
	trash               *trashCollector
	renameCheckout      func(string, string) error
	cloneFile           fileCloner
	hashClone           func(context.Context, *os.File, int64) ([]byte, error)
	renameIndex         func(string, string) error

	allowMoveLoopbackHTTP bool
}

type Option func(*Service)

func NewService(store Store, runner GitRunner, opts ...Option) *Service {
	s := &Service{
		store: store, runner: runner, capability: NewCapabilityGate(runner),
		locks: NewRepositoryLocks(8), now: time.Now, newID: generateID, getenv: os.Getenv, environ: os.Environ,
		usage:  newWorktreeUsageLocks(),
		hosts:  newSSHHosts(),
		logger: slog.Default(), discovery: make(map[string]discoveryCacheEntry),
		scans:   newDiscoveryScans(),
		catalog: newCatalogBroadcaster(), creates: make(map[string]*createOperation),
		exits: make(map[string]*exitOperationControl),
		trash: newTrashCollector(), renameCheckout: os.Rename,
		cloneFile: cloneFile, hashClone: hashClone, renameIndex: os.Rename,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.checkoutSlots == nil {
		s.checkoutSlots = semaphore.NewWeighted(defaultCheckoutConcurrency)
	}
	return s
}

// WithCheckoutConcurrency limits simultaneous checkouts across repositories.
// Nonpositive values leave the current limit unchanged.
func WithCheckoutConcurrency(limit int) Option {
	return func(s *Service) {
		if limit > 0 {
			s.checkoutSlots = semaphore.NewWeighted(int64(limit))
		}
	}
}

func WithWorkspaceResolver(resolver WorkspaceResolver) Option {
	return func(s *Service) { s.resolver = resolver }
}

func WithCheckoutReservations(registry CheckoutReservations) Option {
	return func(s *Service) { s.checkouts = registry }
}

func (s *Service) enterCheckout(ctx context.Context, path string) (func(), error) {
	if s.checkouts == nil {
		return func() {}, nil
	}
	return s.checkouts.EnterShared(ctx, path)
}

func WithSessionGuard(guard SessionGuard) Option {
	return func(s *Service) { s.sessions = guard }
}

func WithConfig(value config.WorktreesConfig, resolvedRoot string) Option {
	return func(s *Service) { s.config, s.root = value, resolvedRoot }
}

// Reconfigure applies global worktree settings to future operations. Existing
// registry rows retain their persisted paths and lifecycle state.
func (s *Service) Reconfigure(value config.WorktreesConfig, resolvedRoot string) {
	s.configMu.Lock()
	s.config, s.root = value, resolvedRoot
	s.configMu.Unlock()
	s.cacheMu.Lock()
	clear(s.discovery)
	s.cacheEpoch++
	s.cacheMu.Unlock()
}

func WithHooks(dispatcher HookDispatcher) Option {
	return func(s *Service) { s.hooks = dispatcher }
}

func WithEvents(sink EventSink) Option {
	return func(s *Service) { s.events = sink }
}

func WithForge(provider ForgeProvider) Option {
	return func(s *Service) {
		s.forge = nil
		if provider != nil {
			s.forge = aliasForge{ForgeProvider: provider, hosts: s.hosts}
		}
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(s *Service) {
		if logger != nil {
			s.logger = logger
		}
	}
}

func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

func WithIDGenerator(generator func(string) (string, error)) Option {
	return func(s *Service) {
		if generator != nil {
			s.newID = generator
		}
	}
}

func WithCapabilityGate(gate *CapabilityGate) Option {
	return func(s *Service) {
		if gate != nil {
			s.capability = gate
		}
	}
}

func WithRepositoryLocks(locks *RepositoryLocks) Option {
	return func(s *Service) {
		if locks != nil {
			s.locks = locks
		}
	}
}

func (s *Service) resolveWorkspace(ctx context.Context, workspaceID string) (Workspace, error) {
	return s.resolveProfileWorkspace(ctx, workspaceID, "")
}

func (s *Service) resolveProfileWorkspace(ctx context.Context, workspaceID, profileID string) (Workspace, error) {
	if s.resolver == nil {
		return Workspace{}, refusal(ErrNotFound, "workspace is unavailable")
	}
	return s.resolver.ResolveWorktreeWorkspace(ctx, workspaceID, profileID)
}

// Capability reports whether the Git dependency required by worktree mutations is ready.
func (s *Service) Capability(ctx context.Context) (CapabilityDiagnostic, error) {
	if s == nil || s.capability == nil {
		return CapabilityDiagnostic{Code: ErrGitUnavailable.Error()}, ErrGitUnavailable
	}
	return s.capability.Check(ctx)
}

func (s *Service) worktreeSettings(workspace Workspace) (config.WorktreesConfig, string) {
	s.configMu.RLock()
	value, root := s.config, s.root
	s.configMu.RUnlock()
	if workspace.Worktrees.RunBranchNamespace != "" {
		value = workspace.Worktrees
	}
	if workspace.WorktreesRoot != "" {
		root = workspace.WorktreesRoot
	}
	return value, root
}

func WithManagedDeliverySessions(guard ManagedDeliverySessions) Option {
	return func(s *Service) { s.deliverySessions = guard }
}

func WithPullRequests(service *PullRequestService) Option {
	return func(s *Service) { s.pullRequests = service }
}

func (s *Service) Close() {
	s.stopTrashCollector()
	s.closeDiscoveryScans()
	if s.pullRequests != nil {
		s.pullRequests.Close()
	}
}

// WithMoveLoopbackHTTPForTests permits IP loopback HTTP in move fixtures.
func WithMoveLoopbackHTTPForTests() Option {
	return func(s *Service) { s.allowMoveLoopbackHTTP = true }
}
