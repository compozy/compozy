package daemon

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type sessionMCPSummarySnapshot struct {
	fence      sessionMCPReadFence
	inventory  runtimeMCPObservation
	scopeKey   string
	identity   any
	summary    session.MCPSummary
	hasServers bool
	lastRead   time.Time
}

type sessionMCPScopeSnapshot struct {
	fence       sessionMCPReadFence
	batch       uint64
	fingerprint string
	external    string
	policy      string
	collection  settings.CollectionEnvelope
	expiresAt   time.Time
	authExpires time.Time
}

type sessionMCPSummaryBatchKey struct{}

type boundMCPSummaryIdentity struct {
	runtime any
	policy  sessionProjectionPolicyIdentity
}

type sessionMCPSummaryBatch struct {
	id       uint64
	fence    sessionMCPReadFence
	catalogs map[string]tools.SessionMCPCatalog
}

type sessionMCPReadFence struct {
	epoch, inventory, auth, workspace uint64
	catalog                           int64
	redaction                         [sha256.Size]byte
}

func (r *sessionMCPReadModel) SessionMCPSummary(ctx context.Context, id string) (*session.MCPSummary, error) {
	fence := r.state.sessionMCPReadFence()
	ctx = r.summaryReadContext(ctx, fence)
	scope, local, observationErr, err := r.summaryIdentity(ctx, id, fence)
	if err != nil {
		recordSummaryProjectionObservation(ctx, "", "", cmp.Or(observationErr, err))
		if errors.Is(err, session.ErrSessionNotFound) {
			r.mu.Lock()
			delete(r.snapshots, id)
			r.mu.Unlock()
		}
		return nil, err
	}
	inputs, scopeObservationErr, err := r.summaryScopeInputs(ctx, scope, fence, time.Now())
	observationErr = cmp.Or(observationErr, scopeObservationErr)
	if err != nil {
		recordSummaryProjectionObservation(ctx, "", "", cmp.Or(observationErr, err))
		return nil, fmt.Errorf("daemon: read session %q scope for MCP summary: %w", id, err)
	}
	fence.inventory = 0 // Runtime dependencies are tracked per accepted inventory request.
	r.mu.Lock()
	cached, found := r.snapshots[id]
	if found {
		cached.lastRead = time.Now()
		r.snapshots[id] = cached
	}
	r.mu.Unlock()
	bound, boundVersioned := local.(boundMCPSummaryIdentity)
	fenceChanged := cached.fence.redaction != fence.redaction ||
		cached.fence != fence &&
			(!boundVersioned || inputs.policy == "" || bound.policy.isCheckIn())
	if !found || local == nil || fenceChanged || cached.identity != local || cached.scopeKey != inputs.fingerprint ||
		!r.state.runtimeMCPInventory.current(ctx, cached.inventory) {
		reason := telemetry.MCPProjectionReasonFirst
		if found {
			reason = cached.rebuildReason(fence, fenceChanged, local, inputs.fingerprint)
		}
		var admissionErr error
		cached, admissionErr, err = r.buildSessionMCPSummary(ctx, scope, inputs, fence, local)
		recordSummaryProjectionObservation(
			ctx,
			telemetry.OutcomeProjectionRebuilt,
			reason,
			cmp.Or(observationErr, admissionErr, err),
		)
		if err != nil {
			return nil, err
		}
	} else {
		recordSummaryProjectionObservation(ctx, telemetry.OutcomeProjectionReused, "", nil)
	}
	if !cached.hasServers {
		return nil, nil
	}
	return &cached.summary, nil
}

func (r *sessionMCPReadModel) summaryReadContext(ctx context.Context, fence sessionMCPReadFence) context.Context {
	ctx = tools.WithCachedMCPProjection(ctx)
	// A sibling read may have warmed this batch or memo before the fence moved.
	if batch, ok := ctx.Value(sessionMCPSummaryBatchKey{}).(*sessionMCPSummaryBatch); ok && batch.fence != fence {
		ctx = context.WithValue(ctx, sessionMCPSummaryBatchKey{}, &sessionMCPSummaryBatch{id: batch.id, fence: fence})
		return r.registry.FreshReadContext(ctx)
	}
	if read, ok := ctx.Value(toolPolicyReadKey{}).(*toolPolicyRead); ok && read.fence != fence {
		return r.registry.FreshReadContext(ctx)
	}
	return r.registry.ReadContext(tools.EnsureProjectionListings(ctx))
}

func (r *sessionMCPReadModel) buildSessionMCPSummary(
	ctx context.Context, scope tools.Scope, inputs sessionMCPScopeSnapshot, fence sessionMCPReadFence, local any,
) (snapshot sessionMCPSummarySnapshot, admissionErr, err error) {
	ctx, stable := r.beginMCPSummaryBuild(ctx, scope, local, inputs.external)
	info, err := storedSessionStatus(ctx, r.state.sessions, scope.SessionID)
	if err != nil {
		return sessionMCPSummarySnapshot{}, nil, err
	}
	if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok {
		build.checkSession(scope.SessionID, info)
	}
	collection := inputs.collection
	if info.ProfileID != scope.ProfileID || info.WorkspaceID != scope.WorkspaceID {
		stable = func() bool { return false }
		// A session moved after the initial observation; use the current collection.
		collection, err = r.sessionMCPCollection(ctx, info)
		if err != nil {
			return sessionMCPSummarySnapshot{}, nil, err
		}
	}
	var inventory runtimeMCPObservation
	result, err := r.listSessionMCP(
		context.WithValue(ctx, runtimeMCPObservationKey{}, &inventory),
		info,
		collection,
	)
	if err != nil {
		return sessionMCPSummarySnapshot{}, nil, err
	}
	cached := sessionMCPSummarySnapshot{
		fence: fence, inventory: inventory, identity: local, scopeKey: inputs.fingerprint, summary: result.MCPSummary,
		lastRead:   time.Now(),
		hasServers: len(result.CompozyServers)+len(result.RuntimeServers.Servers) > 0,
	}
	// Re-read live fences, not the request-local policy/listing snapshots.
	afterFence := r.state.sessionMCPReadFence()
	currentScope, after, afterObservationErr, err := r.summaryIdentity(ctx, info.ID, afterFence)
	afterFence.inventory = 0
	if ctxErr := ctx.Err(); ctxErr != nil {
		return sessionMCPSummarySnapshot{}, nil, ctxErr
	}
	if errors.Is(err, session.ErrSessionNotFound) {
		return sessionMCPSummarySnapshot{}, nil, err
	}
	if err == nil && inputs.fingerprint != "" && local != nil && local == after &&
		scope == currentScope && fence == afterFence &&
		r.state.runtimeMCPInventory.matches(inventory) && inputs.authCurrent(time.Now()) && stable() {
		r.mu.Lock()
		if r.snapshots == nil {
			r.snapshots = make(map[string]sessionMCPSummarySnapshot)
		}
		r.snapshots[info.ID] = cached
		r.mu.Unlock()
		return cached, nil, nil
	}
	return cached, cmp.Or(afterObservationErr, err, tools.ErrProjectionObservationUnstable), nil
}

func (r *sessionMCPReadModel) beginMCPSummaryBuild(
	ctx context.Context, scope tools.Scope, local any, expectedExternal string,
) (context.Context, func() bool) {
	bound, boundPolicy := local.(boundMCPSummaryIdentity)
	resolver, native := r.authority.(*nativeToolPolicyResolver)
	if !boundPolicy || !native {
		return ctx, func() bool { return true }
	}
	observed := ctx
	var expected *session.MCPSummaryIdentity
	if identity, ok := bound.runtime.(session.MCPSummaryIdentity); ok {
		expected = &identity
	}
	ctx, stable := resolver.beginProjectionPolicyBuild(ctx, scope, &bound.policy, expected)
	ctx = r.registry.FreshReadContext(ctx)
	ctx, complete, err := r.registry.PinProjectionInputs(ctx, observed, scope)
	if err != nil || !complete {
		return ctx, func() bool { return false }
	}
	external, err := r.registry.ExternalProjectionFingerprint(ctx, scope)
	if err != nil || external != expectedExternal {
		return ctx, func() bool { return false }
	}
	return ctx, stable
}

func (r *sessionMCPReadModel) summaryScopeInputs(
	ctx context.Context, scope tools.Scope, fence sessionMCPReadFence, now time.Time,
) (snapshot sessionMCPScopeSnapshot, observationErr, err error) {
	key := r.registry.ExternalProjectionScopeKey(scope)
	if _, native := r.authority.(*nativeToolPolicyResolver); native {
		key += "\x00" + scope.AgentName
	}
	var batch uint64
	if active, ok := ctx.Value(sessionMCPSummaryBatchKey{}).(*sessionMCPSummaryBatch); ok {
		batch = active.id
	}
	fence.inventory = 0 // Runtime-owned files are never inputs to the Compozy server collection.
	r.mu.Lock()
	cached, found := r.scopes[key]
	r.mu.Unlock()
	if found && cached.reusableFor(fence, batch, now) {
		return cached, nil, nil
	}
	external, observationErr := r.registry.ExternalProjectionFingerprint(ctx, scope)
	if observationErr != nil || !found || cached.external != external || cached.fence != fence ||
		!r.summaryCollectionVersioned(cached, now) {
		collection, err := r.sessionMCPCollection(
			ctx,
			&session.Info{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID},
		)
		if err != nil {
			return sessionMCPScopeSnapshot{}, observationErr, err
		}
		fallback := sessionMCPScopeSnapshot{collection: collection}
		if observationErr != nil {
			return fallback, observationErr, nil
		}
		data, err := json.Marshal(collection.MCPServers, json.Deterministic(true))
		if err != nil {
			return fallback, err, nil
		}
		digest := sha256.Sum256(data)
		policy, err := r.summaryScopedPolicy(ctx, scope)
		if err != nil {
			return fallback, err, nil
		}
		cached = sessionMCPScopeSnapshot{
			fence:       fence,
			external:    external,
			policy:      policy,
			authExpires: earliestSummaryAuthExpiry(collection),
			fingerprint: hex.EncodeToString(digest[:]) + policy + external,
			collection:  collection,
		}
	}
	cached.batch, cached.expiresAt = batch, now.Add(r.summaryIdleTTL())
	after := r.state.sessionMCPReadFence()
	after.inventory = 0
	if fence == after {
		r.mu.Lock()
		if r.scopes == nil {
			r.scopes = make(map[string]sessionMCPScopeSnapshot)
		}
		r.scopes[key] = cached
		r.mu.Unlock()
	}
	return cached, nil, nil
}

// summaryScopedPolicy rebuilds structural policy only after a version or provider input changes.
func (r *sessionMCPReadModel) summaryScopedPolicy(ctx context.Context, scope tools.Scope) (string, error) {
	resolver, ok := r.authority.(*nativeToolPolicyResolver)
	if !ok {
		return "", nil
	}
	scope.SessionID = ""
	inputs, err := resolver.Resolve(ctx, scope)
	if err != nil {
		// Some delegated sessions retain an existing ceiling when their agent is removed.
		// Leave the original session-aware policy path responsible for those reads.
		return "", ctx.Err()
	}
	policy, err := tools.PolicyProjectionFingerprint(inputs)
	if err != nil {
		return "", err
	}
	workspace, cfg, err := resolver.resolveWorkspaceConfig(ctx, scope)
	if err != nil {
		return "", err
	}
	modes := make(map[string]string, len(cfg.Providers))
	for name, provider := range cfg.Providers {
		modes[name] = provider.EffectiveRuntimeMCP()
	}
	data, err := json.Marshal(struct {
		Policy    [sha256.Size]byte
		Modes     map[string]string
		Workspace *workspacepkg.Workspace
	}{policy, modes, summaryWorkspace(workspace)}, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func summaryWorkspace(resolved *workspacepkg.ResolvedAgentConfig) *workspacepkg.Workspace {
	if resolved == nil {
		return nil
	}
	return &resolved.Workspace
}

func (r *sessionMCPReadModel) summaryCollectionVersioned(cached sessionMCPScopeSnapshot, now time.Time) bool {
	if r.state.mcpAuthGeneration == nil || r.state.workspaceResolver == nil {
		return false
	}
	return cached.authCurrent(now)
}

func (cached sessionMCPScopeSnapshot) reusableFor(fence sessionMCPReadFence, batch uint64, now time.Time) bool {
	return cached.fence == fence && cached.authCurrent(now) &&
		(batch == 0 && now.Before(cached.expiresAt) || batch != 0 && batch == cached.batch)
}

func (cached sessionMCPScopeSnapshot) authCurrent(now time.Time) bool {
	return cached.authExpires.IsZero() || now.Before(cached.authExpires)
}

func earliestSummaryAuthExpiry(collection settings.CollectionEnvelope) time.Time {
	var earliest time.Time
	for i := range collection.MCPServers {
		status := collection.MCPServers[i].AuthStatus
		if status != nil && status.Status == "authenticated" && status.ExpiresAt != nil &&
			(earliest.IsZero() || status.ExpiresAt.Before(earliest)) {
			earliest = *status.ExpiresAt
		}
	}
	return earliest
}

func (s *bootState) sessionMCPReadFence() sessionMCPReadFence {
	fence := sessionMCPReadFence{
		auth:      s.mcpAuthGeneration.GlobalRevision(),
		redaction: s.toolSecretRevision(),
		catalog:   s.agentCatalog.Revision(),
	}
	if s.toolProjectionEpoch != nil {
		fence.epoch = s.toolProjectionEpoch.Current()
	}
	if s.runtimeMCPInventory != nil {
		fence.inventory = s.runtimeMCPInventory.Revision()
	}
	if s.workspaceResolver != nil {
		fence.workspace = s.workspaceResolver.AgentConfigRevision()
	}
	return fence
}

func (r *sessionMCPReadModel) summaryIdleTTL() time.Duration {
	return r.state.currentConfig().Skills.EffectivePollInterval()
}

func (r *sessionMCPReadModel) summaryIdentity(
	ctx context.Context, id string, fence sessionMCPReadFence,
) (scope tools.Scope, identity any, observationErr, err error) {
	if manager, ok := r.state.sessions.(interface {
		BoundMCPSummaryIdentity(string) (tools.Scope, session.MCPSummaryIdentity, bool)
	}); ok {
		if scope, identity, bound := manager.BoundMCPSummaryIdentity(id); bound {
			local, observationErr := r.summaryBoundPolicy(ctx, scope, identity, fence)
			return scope, local, observationErr, nil
		}
	}
	info, err := storedSessionStatus(ctx, r.state.sessions, id)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			return tools.Scope{}, nil, tools.ErrProjectionSessionNotLive, err
		}
		return tools.Scope{}, nil, nil, err
	}
	scope = tools.Scope{
		ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID, SessionID: info.ID, AgentName: info.AgentName,
	}
	if resolver, ok := r.authority.(*nativeToolPolicyResolver); ok && !resolver.canObserveProjectionApprovals() {
		return scope, nil, tools.ErrProjectionObservationUnavailable, nil
	}
	local, err := r.summaryLocalInputs(info)
	if err != nil {
		return scope, nil, err, nil
	}
	if local == "" {
		return scope, nil, tools.ErrProjectionObservationUnavailable, nil
	}
	if info.Type == session.SessionTypeTriage || info.InstanceID != "" {
		bound, observationErr := r.summaryBoundPolicy(ctx, scope, local, fence)
		return scope, bound, observationErr, nil
	}
	if resolver, ok := r.authority.(*nativeToolPolicyResolver); ok && resolver.instanceCallers != nil {
		return scope, nil, tools.ErrProjectionObservationUnavailable, nil
	}
	return scope, local, nil, nil
}

func (r *sessionMCPReadModel) summaryBoundPolicy(
	ctx context.Context, scope tools.Scope, runtime any, fence sessionMCPReadFence,
) (any, error) {
	resolver, ok := r.authority.(*nativeToolPolicyResolver)
	if !ok {
		return nil, tools.ErrProjectionObservationUnavailable
	}
	policy, err := resolver.sessionProjectionPolicy(ctx, scope, fence)
	if err != nil {
		return nil, err
	}
	return boundMCPSummaryIdentity{runtime, policy}, nil
}

func (r *sessionMCPReadModel) summaryLocalInputs(info *session.Info) (string, error) {
	identity, known := r.state.sessions.(interface{ MCPReadIdentity(string) (string, error) })
	if !known {
		// Unversioned implementations retain synchronous projection reads.
		return "", nil
	}
	runtime, err := identity.MCPReadIdentity(info.ID)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(struct {
		Profile, Workspace, Agent, Instance, Permissions, Runtime string
		Type                                                      session.Type
		Lineage                                                   any
	}{info.ProfileID, info.WorkspaceID, info.AgentName, info.InstanceID, info.EffectivePermissions, runtime,
		info.Type, info.Lineage})
	return string(data), err
}
