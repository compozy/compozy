package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/tools"
)

// The UDS boundary maps all launch refusals to the same public error.
type hostedRefusal string

const takeoverRefused hostedRefusal = "takeover_refused"

func (r hostedRefusal) Error() string { return ErrHostedNonceInvalid.Error() }
func (r hostedRefusal) Unwrap() error { return ErrHostedNonceInvalid }

// bindLaunch consumes one armed bind window and gives the resulting binding its own digest memo. The caller
// runs flight when the returned record holds it. Another flight belongs to the lost proxy of this launch.
func (s *HostedService) bindLaunch(
	sessionID string,
	nonce string,
	bindID string,
	peer PeerInfo,
	flight *hostedBindFlight,
) (*hostedBindRecord, error) {
	s.mu.Lock()
	var released []string
	defer func() {
		s.mu.Unlock()
		s.releaseProjectionCaches(released)
	}()
	launch := s.launches[sessionID]
	if err := launch.validateBindNonce(nonce); err != nil {
		return nil, err
	}
	// HTTP clients share the daemon's single UDS connection. Only stdio has
	// child proxies to replace. A failed HTTP listener leaves the stdio policy intact.
	if launch.direct != nil {
		launch.codex = false
	}
	var started time.Time
	if launch.codex {
		var accepted bool
		started, accepted = s.acceptProxyLocked(launch, peer.PID)
		if !accepted {
			return nil, takeoverRefused
		}
	}
	now := s.now().UTC()
	if !launch.codex || !launch.everReady {
		if err := launch.checkBindWindow(now); err != nil {
			return nil, err
		}
		if launch.established && s.lostBindLocked(launch) {
			active := s.binds[launch.bindID]
			if !launch.codex || active.flight.canTakeOver(now) {
				return s.takeOverBindLocked(launch, peer, flight.request, started), nil
			}
			// Keep the renewed admission window, but give the proxy a fresh build.
			deadline := launch.expiresAt
			released = append(released, active.bindID)
			s.releaseProxyLocked(launch, active.bindID)
			launch.expiresAt = deadline
		}
		if launch.established && !launch.codex {
			return nil, takeoverRefused
		}
	}
	if launch.codex {
		// Before the first confirmation, siblings share the initial deadline.
		// A live sibling keeps its own build and can confirm in either order.
		released = append(released, s.reapProxiesLocked(launch)...)
		if len(launch.bindIDs) >= s.maxCodexProxies {
			return nil, takeoverRefused
		}
	}
	record := launch.newBind(bindID, peer, flight, now)
	record.proxyStarted = started
	if launch.codex && launch.everReady {
		record.initialDeadline = now.Add(s.bindNonceTTL)
	}
	s.registerBindLocked(launch, record)
	return record.clone(), nil
}

func (s *HostedService) registerBindLocked(launch *hostedLaunchRecord, record *hostedBindRecord) {
	record.flight.deadline = record.initialDeadline
	if !launch.established {
		launch.established = true
		launch.everBound = true
		launch.bindID = record.bindID
		launch.expiresAt = record.initialDeadline
		launch.projectionFailed = false
		launch.readiness.notify(nil)
	}
	launch.bindIDs = append(launch.bindIDs, record.bindID)
	s.binds[record.bindID] = record
	if launch.readyBindID == "" || s.hasDisconnectedProxyLocked(launch) {
		if launch.cancelLoss != nil {
			launch.cancelLoss()
			launch.cancelLoss = nil
		}
		if report := launch.toolsReport; report != nil {
			// Cancel pending writes. Confirmation waits for a commit that has acquired its guard.
			report.cancel()
		}
		launch.toolsMissingAt = time.Time{}
		s.watchHostedProxyLocked(launch)
	}
}

func (launch *hostedLaunchRecord) validateBindNonce(nonce string) error {
	if launch == nil {
		return hostedRefusal("launch_missing")
	}
	if !constantHashEqual(launch.nonceHash, tokenHash(nonce)) {
		return hostedRefusal("nonce_mismatch")
	}
	if !launch.armed {
		return hostedRefusal("launch_unarmed")
	}
	return nil
}

func (launch *hostedLaunchRecord) checkBindWindow(now time.Time) error {
	if launch.expiresAt.After(now) {
		return nil
	}
	if launch.established {
		return takeoverRefused
	}
	// Consume the nonce but retain the deadline until the launch owner observes it.
	launch.nonceHash = ""
	launch.readiness.notify(nil)
	return ErrHostedNonceExpired
}

func (launch *hostedLaunchRecord) newBind(
	bindID string, peer PeerInfo, flight *hostedBindFlight, now time.Time,
) *hostedBindRecord {
	return &hostedBindRecord{
		codex:           launch.codex,
		initialDeadline: launch.expiresAt,
		eagerTools:      launch.eagerTools,
		digestMemo:      new(hostedProjectionDigestMemo),
		bindID:          bindID,
		sessionID:       launch.sessionID,
		profileID:       launch.profileID,
		workspaceID:     launch.workspaceID,
		worktreeID:      launch.worktreeID,
		agentName:       launch.agentName,
		automation:      launch.automation,
		expectedBin:     launch.expectedBin,
		peer:            peer,
		createdAt:       now,
		correlationID:   launch.correlationID,
		lastRunID:       launch.lastRunID,
		runID:           launch.runID,
		generation:      launch.generation,
		runTrace:        launch.runTrace,
		runStarts:       new(changeSignal),
		flight:          flight,
	}
}

// removeBindLocked releases its background discovery interest and ends its build; callers hold s.mu.
func (s *HostedService) removeBindLocked(bindID string) *hostedBindRecord {
	record := s.binds[bindID]
	delete(s.binds, bindID)
	if record != nil {
		record.release()
	}
	return record
}

func (r *hostedBindRecord) release() {
	if r.flight != nil {
		r.flight.cancel()
	}
	if r.releaseCatalog != nil {
		r.releaseCatalog()
	}
}

func (s *HostedService) recordForBind(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
) (*hostedBindRecord, error) {
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	if s == nil || !s.enabled {
		return nil, ErrHostedDisabled
	}
	if strings.TrimSpace(bindID) == "" {
		return nil, ErrHostedBindRequired
	}
	if err := s.validatePeer(peer); err != nil {
		return nil, err
	}
	s.mu.Lock()
	record := s.binds[strings.TrimSpace(bindID)].clone()
	s.mu.Unlock()
	if record == nil {
		return nil, ErrHostedBindNotFound
	}
	if err := record.validatePeerCredentials(peer); err != nil {
		return nil, err
	}
	if record.codex && record.flight != nil && !s.now().Before(record.initialDeadline) {
		return nil, ErrHostedBindNotFound
	}
	if record.expectedBin != s.expectedBinary {
		if err := record.validatePeerExecutable(peer); err != nil {
			return nil, err
		}
	}
	return record, nil
}

func (s *HostedService) projection(ctx context.Context, record *hostedBindRecord) (HostedProjectionResponse, error) {
	response, err := s.projectionReadOnly(ctx, record)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	// One-shot readers receive a private copy because the cache shares its snapshots.
	return cloneHostedProjectionResponse(response), nil
}

func (s *HostedService) projectionReadOnly(
	ctx context.Context, record *hostedBindRecord,
) (HostedProjectionResponse, error) {
	if record == nil {
		return HostedProjectionResponse{}, ErrHostedBindNotFound
	}
	registry := s.currentRegistry()
	if registry == nil {
		return HostedProjectionResponse{}, ErrHostedRegistryRequired
	}
	return s.projectionForGeneration(ctx, record, registry, buildHostedProjection)
}

// Bootstrap callers can mutate the result independently of later projections.
func hostedProjectionResponse(views []tools.ToolView, memo *hostedProjectionDigestMemo) HostedProjectionResponse {
	response := memo.snapshot(views)
	if memo == nil {
		return response
	}
	return cloneHostedProjectionResponse(response)
}

type hostedProjectionDigestMemo struct {
	listed   listedSchemaProjection
	mu       sync.Mutex
	previous HostedProjectionResponse
}

// Only an exact match after policy and availability evaluation can reuse the immutable snapshot.
func (m *hostedProjectionDigestMemo) snapshot(views []tools.ToolView) HostedProjectionResponse {
	return m.snapshotMode(views, false)
}

// snapshotImmutable borrows already-immutable sorted views from RuntimeRegistry.HostedSessionProjection,
// reusing cached AdvertisedCatalog and digest metadata when available.
func (m *hostedProjectionDigestMemo) snapshotImmutable(views []tools.ToolView) HostedProjectionResponse {
	return m.snapshotMode(views, true)
}

func (m *hostedProjectionDigestMemo) snapshotMode(views []tools.ToolView, immutable bool) HostedProjectionResponse {
	if len(views) == 0 {
		views = nil
	}
	if immutable && len(views) > 0 {
		if catalog, digest, ok := tools.CachedHostedProjectionMetadata(views); ok && digest != "" {
			if m != nil {
				m.mu.Lock()
				defer m.mu.Unlock()
				if m.previous.Digest == digest && len(m.previous.Tools) == len(views) {
					return m.previous
				}
				response := HostedProjectionResponse{
					Catalog: catalog,
					Tools:   views,
					Digest:  digest,
				}
				m.previous = response
				return response
			}
			return HostedProjectionResponse{
				Catalog: catalog,
				Tools:   views,
				Digest:  digest,
			}
		}
	}
	if m != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.previous.Digest != "" && toolViewsEqual(m.previous.Tools, views) {
			return m.previous
		}
	}

	sorted := cloneToolViews(views)
	compareToolViewID := func(left, right tools.ToolView) int {
		return strings.Compare(left.Descriptor.ID.String(), right.Descriptor.ID.String())
	}
	if !slices.IsSortedFunc(sorted, compareToolViewID) {
		slices.SortFunc(sorted, compareToolViewID)
	}
	// Cloning normalizes empty metadata even when the listing was already sorted.
	if m != nil && m.previous.Digest != "" && toolViewsEqual(m.previous.Tools, sorted) {
		return m.previous
	}
	response := HostedProjectionResponse{
		Catalog: tools.NewAdvertisedCatalog(sorted),
		Tools:   sorted,
		Digest:  hostedProjectionDigest(sorted),
	}
	if m != nil && response.Digest != "" {
		m.previous = response
	}
	return response
}

func toolViewsEqual(a, b []tools.ToolView) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	for i := range a {
		if !toolViewEqual(&a[i], &b[i]) {
			return false
		}
	}
	return true
}

func toolViewEqual(a, b *tools.ToolView) bool {
	return tools.DescriptorEqual(&a.Descriptor, &b.Descriptor) &&
		toolAvailabilityEqual(&a.Availability, &b.Availability) &&
		toolDecisionEqual(&a.Decision, &b.Decision)
}

func toolAvailabilityEqual(a, b *tools.Availability) bool {
	return a.Registered == b.Registered &&
		a.Enabled == b.Enabled &&
		a.Available == b.Available &&
		a.Authorized == b.Authorized &&
		a.Executable == b.Executable &&
		a.Conflicted == b.Conflicted &&
		(a.ReasonCodes == nil) == (b.ReasonCodes == nil) &&
		slices.Equal(a.ReasonCodes, b.ReasonCodes)
}

func toolDecisionEqual(a, b *tools.EffectiveToolDecision) bool {
	return a.VisibleToOperator == b.VisibleToOperator &&
		a.VisibleToSession == b.VisibleToSession &&
		a.Callable == b.Callable &&
		a.ApprovalRequired == b.ApprovalRequired &&
		a.SystemPermissionMode == b.SystemPermissionMode &&
		a.SessionPolicyResult == b.SessionPolicyResult &&
		a.AgentPolicyResult == b.AgentPolicyResult &&
		a.RegistryPolicyResult == b.RegistryPolicyResult &&
		a.SourcePolicyResult == b.SourcePolicyResult &&
		a.AvailabilityResult == b.AvailabilityResult &&
		a.HookResult == b.HookResult &&
		(a.ReasonCodes == nil) == (b.ReasonCodes == nil) &&
		slices.Equal(a.ReasonCodes, b.ReasonCodes)
}

func (s *HostedService) validatePeer(peer PeerInfo) error {
	if !peer.Supported {
		return fmt.Errorf("%w: unsupported peer credential inspection", ErrHostedPeerInvalid)
	}
	if peer.PID <= 0 {
		return fmt.Errorf("%w: missing peer credentials", ErrHostedPeerInvalid)
	}
	if err := validatePeerUser(peer); err != nil {
		return err
	}
	matches, err := sameExecutablePath(s.expectedBinary, peer.ExecutablePath)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHostedBinaryInvalid, err)
	}
	if !matches {
		return fmt.Errorf("%w: peer executable mismatch", ErrHostedBinaryInvalid)
	}
	return nil
}

func (s *HostedService) currentRegistry() tools.Registry {
	if s == nil || s.registry == nil {
		return nil
	}
	return s.registry()
}

func (s *HostedService) randomToken(size int) (string, error) {
	buf := make([]byte, size)
	if err := s.nonceReader(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (r *hostedBindRecord) scope() tools.Scope {
	if r == nil {
		return tools.Scope{}
	}
	return tools.Scope{
		ProfileID:   r.profileID,
		SessionID:   r.sessionID,
		WorkspaceID: r.workspaceID,
		AgentName:   r.agentName,
		Automation:  r.automation,
		RunID:       r.runID,
		Generation:  r.generation,
	}
}

func (r *hostedBindRecord) clone() *hostedBindRecord {
	if r == nil {
		return nil
	}
	return new(*r)
}

func (r *hostedBindRecord) validatePeerCredentials(peer PeerInfo) error {
	if r == nil {
		return ErrHostedBindNotFound
	}
	if peer.PID != r.peer.PID || peer.UID != r.peer.UID || peer.UserSID != r.peer.UserSID {
		return fmt.Errorf("%w: peer credential changed", ErrHostedPeerInvalid)
	}
	return nil
}

func (r *hostedBindRecord) validatePeerExecutable(peer PeerInfo) error {
	matches, err := sameExecutablePath(r.expectedBin, peer.ExecutablePath)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHostedBinaryInvalid, err)
	}
	if !matches {
		return fmt.Errorf("%w: peer executable mismatch", ErrHostedBinaryInvalid)
	}
	return nil
}

func hostedProjectionDigest(views []tools.ToolView) string {
	digest, err := tools.DigestToolViews(views)
	if err != nil {
		return ""
	}
	return digest
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
