package daemon

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

const (
	mcpAuthRenewalLabel     = "MCP OAuth renewal"
	mcpAuthRenewalQueueSize = 32
)

type mcpAuthRefreshTargets interface {
	ListMCPAuthRefreshTargets(context.Context) ([]mcpauth.Target, error)
}

type mcpAuthRenewalKey struct {
	target mcpauth.Target
	scope  mcpauth.ConsentScope
	digest string
}

type mcpAuthRenewalQueue struct {
	requests chan mcpAuthRenewalKey
	mu       sync.Mutex
	pending  map[mcpAuthRenewalKey]struct{}
}

func newMCPAuthRenewalQueue() *mcpAuthRenewalQueue {
	return &mcpAuthRenewalQueue{
		requests: make(chan mcpAuthRenewalKey, mcpAuthRenewalQueueSize),
		pending:  make(map[mcpAuthRenewalKey]struct{}),
	}
}

func (q *mcpAuthRenewalQueue) schedule(cfg mcpauth.ServerConfig) {
	if q == nil {
		return
	}
	key := mcpAuthRenewalKey{target: cfg.Target.Normalize(), scope: cfg.ConsentScope, digest: cfg.DefinitionDigest}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.pending[key]; exists {
		return
	}
	select {
	case q.requests <- key:
		q.pending[key] = struct{}{}
	default:
		// A later status read can offer this credential again.
	}
}

func (s *settingsRuntimeSurface) startMCPAuthRenewal(ctx context.Context, ready <-chan struct{}, cleanup *bootCleanup) {
	if s.mcpAuthManager == nil || s.state.mcpAuthRenewal == nil {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	s.state.runtimeWorkers.mcpAuthRenewal = worker
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, mcpAuthRenewalLabel, worker) })
	finish, _ := worker.Begin()
	go func() {
		defer finish()
		select {
		case <-workerCtx.Done():
			return
		case <-ready:
		}
		if account := s.state.runtimeWorkers.account; account != nil && account.WaitForWorkAdmission(workerCtx) != nil {
			return
		}
		s.renewMCPAuthAtBoot(workerCtx)
		q := s.state.mcpAuthRenewal
		for workerCtx.Err() == nil {
			select {
			case <-workerCtx.Done():
				return
			case key := <-q.requests:
				s.renewMCPAuth(workerCtx, key)
				q.mu.Lock()
				delete(q.pending, key)
				q.mu.Unlock()
			}
		}
	}()
}

func (s *settingsRuntimeSurface) renewMCPAuthAtBoot(ctx context.Context) {
	store, ok := s.mcpAuthStore.(mcpAuthRefreshTargets)
	if !ok {
		return
	}
	targets, err := store.ListMCPAuthRefreshTargets(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "mcp.auth.startup_refresh_targets_unavailable")
		}
		return
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			return
		}
		s.renewMCPAuth(ctx, mcpAuthRenewalKey{target: target.Normalize()})
	}
}

func (s *settingsRuntimeSurface) renewMCPAuth(ctx context.Context, key mcpAuthRenewalKey) {
	if ctx.Err() != nil || s.state.runtimeWorkers.account.AdmitNewWork() != nil {
		return
	}
	target := key.target
	source, err := mcpAuthNetworkSource(ctx, s.state, target, key.scope)
	if err != nil {
		return
	}
	resolved, err := resolveDaemonMCPServer(ctx, s.state, source, target.Owner)
	if err != nil || resolved.Target.Normalize() != target || resolved.Server.IsDisabled() ||
		!mcpauth.OAuthCapable(resolved.Server) {
		return
	}
	cfg, err := s.mcpAuthServerConfig(mcpauth.WithConsentScope(ctx, key.scope), target, resolved.Server)
	if err != nil || (key.digest != "" && key.digest != cfg.DefinitionDigest) {
		return
	}
	status, err := s.mcpAuthManager.Status(ctx, cfg)
	if err != nil || !status.RefreshDue() || authorizeMCPAuthNetwork(ctx, s.state, cfg) != nil {
		return
	}
	if _, err := s.mcpAuthManager.RefreshIfDue(
		ctx,
		cfg,
	); err != nil && !errors.Is(err, mcpauth.ErrRefreshBackoff) &&
		ctx.Err() == nil {
		slog.DebugContext(ctx, "mcp.auth.background_refresh_failed", "server", target.ServerName, "scope", target.Scope)
	}
}
