package mcp

import (
	"context"

	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"fmt"

	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/tools"
)

// bindLaunch consumes one armed bind window and gives the resulting binding its own digest memo.
func (s *HostedService) bindLaunch(
	sessionID string,
	nonce string,
	bindID string,
	peer PeerInfo,
) (*hostedBindRecord, error) {
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	launch, ok := s.launches[sessionID]
	if !ok || launch == nil || !constantHashEqual(launch.nonceHash, tokenHash(nonce)) {
		return nil, ErrHostedNonceInvalid
	}
	if !launch.armed {
		return nil, ErrHostedNonceInvalid
	}
	if launch.established {
		return nil, ErrHostedNonceInvalid
	}
	if !launch.expiresAt.After(now) {
		// Consume the nonce but retain the deadline until the launch owner observes it.
		launch.nonceHash = ""
		launch.readiness.notify(nil)
		return nil, ErrHostedNonceExpired
	}
	launch.established = true
	launch.everBound = true
	launch.bindID = bindID
	record := &hostedBindRecord{
		initialDeadline: launch.expiresAt,
		eagerTools:      launch.eagerTools,
		digestMemo:      new(hostedProjectionDigestMemo),
		bindID:          bindID,
		sessionID:       launch.sessionID,
		profileID:       launch.profileID,
		workspaceID:     launch.workspaceID,
		agentName:       launch.agentName,
		expectedBin:     launch.expectedBin,
		peer:            peer,
		createdAt:       now,
		correlationID:   launch.correlationID,
		runID:           launch.runID,
		generation:      launch.generation,
		runTrace:        launch.runTrace,
	}
	s.binds[bindID] = record
	return record.clone(), nil
}

// removeBindLocked releases its background discovery interest; callers hold s.mu.
func (s *HostedService) removeBindLocked(bindID string) *hostedBindRecord {
	record := s.binds[bindID]
	delete(s.binds, bindID)
	if record != nil && record.releaseCatalog != nil {
		record.releaseCatalog()
	}
	return record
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

// hostedProjectionResponse returns isolated, ID-sorted views and a digest over their canonical empty form.
func hostedProjectionResponse(views []tools.ToolView, memo *hostedProjectionDigestMemo) HostedProjectionResponse {
	sorted := cloneToolViews(views)
	if len(sorted) == 0 {
		sorted = nil
	}
	compareToolViewID := func(left, right tools.ToolView) int {
		return strings.Compare(left.Descriptor.ID.String(), right.Descriptor.ID.String())
	}
	if !slices.IsSortedFunc(sorted, compareToolViewID) {
		slices.SortFunc(sorted, compareToolViewID)
	}
	return HostedProjectionResponse{
		Catalog: tools.NewAdvertisedCatalog(sorted),
		Tools:   sorted,
		Digest:  memo.digestForOwned(sorted),
	}
}

type hostedProjectionDigestMemo struct {
	mu     sync.Mutex
	views  []tools.ToolView
	digest string
}

// digestFor synchronizes exact-view digest reuse and never caches a failed encoding.
func (m *hostedProjectionDigestMemo) digestFor(views []tools.ToolView) string {
	return m.digestForViewSlice(views, false)
}

// digestForOwned stores an already-isolated immutable view slice without cloning it a second time.
func (m *hostedProjectionDigestMemo) digestForOwned(views []tools.ToolView) string {
	return m.digestForViewSlice(views, true)
}

func (m *hostedProjectionDigestMemo) digestForViewSlice(views []tools.ToolView, owned bool) string {
	if m == nil {
		return hostedProjectionDigest(views)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Complete equality avoids repeated JSON schema encoding without omitting present or future view fields.
	if m.digest != "" && toolViewsEqual(m.views, views) {
		return m.digest
	}
	digest := hostedProjectionDigest(views)
	if digest != "" {
		if owned {
			m.views = views
		} else {
			m.views = cloneToolViews(views)
		}
		m.digest = digest
	}
	return digest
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
	if !tools.DescriptorEqual(&a.Descriptor, &b.Descriptor) {
		return false
	}
	if a.Availability.Registered != b.Availability.Registered ||
		a.Availability.Enabled != b.Availability.Enabled ||
		a.Availability.Available != b.Availability.Available ||
		a.Availability.Authorized != b.Availability.Authorized ||
		a.Availability.Executable != b.Availability.Executable ||
		a.Availability.Conflicted != b.Availability.Conflicted ||
		(a.Availability.ReasonCodes == nil) != (b.Availability.ReasonCodes == nil) ||
		!slices.Equal(a.Availability.ReasonCodes, b.Availability.ReasonCodes) {
		return false
	}
	return a.Decision.VisibleToOperator == b.Decision.VisibleToOperator &&
		a.Decision.VisibleToSession == b.Decision.VisibleToSession &&
		a.Decision.Callable == b.Decision.Callable &&
		a.Decision.ApprovalRequired == b.Decision.ApprovalRequired &&
		a.Decision.SystemPermissionMode == b.Decision.SystemPermissionMode &&
		a.Decision.SessionPolicyResult == b.Decision.SessionPolicyResult &&
		a.Decision.AgentPolicyResult == b.Decision.AgentPolicyResult &&
		a.Decision.RegistryPolicyResult == b.Decision.RegistryPolicyResult &&
		a.Decision.SourcePolicyResult == b.Decision.SourcePolicyResult &&
		a.Decision.AvailabilityResult == b.Decision.AvailabilityResult &&
		a.Decision.HookResult == b.Decision.HookResult &&
		(a.Decision.ReasonCodes == nil) == (b.Decision.ReasonCodes == nil) &&
		slices.Equal(a.Decision.ReasonCodes, b.Decision.ReasonCodes)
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
	payload, err := json.Marshal(views)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
