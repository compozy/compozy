package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/tools"
	"go.opentelemetry.io/otel/trace"
)

const hostedSlowBindThreshold = time.Second

// Bind consumes an armed launch window after validating the nonce, Unix peer and expected binary. A proxy that
// replaces a lost one gets the bind of that proxy.
func (s *HostedService) Bind(
	ctx context.Context,
	req HostedBindRequest,
	peer PeerInfo,
) (response HostedBindResponse, err error) {
	startedAt := time.Now()
	sessionID := strings.TrimSpace(req.SessionID)
	projectionFailureClass := ""
	phase := "peer_validation"
	var validationDuration, projectionDuration time.Duration
	defer func() {
		s.logBindOutcome(sessionID, peer, len(response.Tools), time.Since(startedAt), err, projectionFailureClass,
			phase, validationDuration, projectionDuration)
	}()

	if err := ctxErr(ctx); err != nil {
		return HostedBindResponse{}, err
	}
	if s == nil || !s.enabled {
		return HostedBindResponse{}, ErrHostedDisabled
	}
	if sessionID == "" {
		return HostedBindResponse{}, ErrHostedSessionRequired
	}
	nonce := strings.TrimSpace(req.Nonce)
	if nonce == "" {
		return HostedBindResponse{}, ErrHostedNonceRequired
	}
	if err := s.validatePeer(peer); err != nil {
		return HostedBindResponse{}, err
	}
	phase = "launch_validation"
	bindID, err := s.randomToken(hostedBindBytes)
	if err != nil {
		return HostedBindResponse{}, fmt.Errorf("mcp: mint hosted MCP bind id: %w", err)
	}
	buildCtx, cancelBuild := context.WithCancel(context.WithoutCancel(ctx))
	flight := newHostedBindFlight(ctx.Err, cancelBuild)
	record, err := s.bindLaunch(sessionID, nonce, bindID, peer, flight)
	if err != nil {
		cancelBuild()
		return HostedBindResponse{}, err
	}
	phase = "projection"
	projectionStarted := time.Now()
	validationDuration = projectionStarted.Sub(startedAt)
	if record.flight == flight {
		go s.runBindFlight(buildCtx, record)
	} else {
		cancelBuild()
	}
	projection, err := record.flight.wait(ctx)
	projectionDuration = time.Since(projectionStarted)
	if err != nil {
		projectionFailureClass = HostedProjectionFailureClass(err)
		if ctx.Err() != nil {
			s.abandonBind(record.bindID, peer)
		}
		return HostedBindResponse{}, err
	}
	phase = "publish"
	scope, delivered := s.deliverBind(record.bindID, peer)
	if !delivered {
		return HostedBindResponse{}, ErrHostedBindNotFound
	}
	projection = cloneHostedProjectionResponse(s.listedProjectionForBind(record, projection))
	return HostedBindResponse{
		HeldActions: s.heldActions != nil && s.heldActions(ctx, sessionID),
		Catalog:     projection.Catalog,
		BindID:      record.bindID,
		Scope:       scope,
		Tools:       projection.Tools,
		Digest:      projection.Digest,
	}, nil
}

func (s *HostedService) logBindOutcome(
	sessionID string,
	peer PeerInfo,
	toolCount int,
	duration time.Duration,
	err error,
	projectionFailureClass string,
	phase string,
	validationDuration time.Duration,
	projectionDuration time.Duration,
) {
	if s == nil || s.logger == nil {
		return
	}
	attributes := []any{
		"session_id", sessionID,
		"peer_pid", peer.PID,
		"duration_ms", duration.Milliseconds(),
	}
	if err != nil || duration >= hostedSlowBindThreshold {
		if phase == "peer_validation" || phase == "launch_validation" {
			validationDuration = duration
		}
		var publishDuration time.Duration
		if phase == "publish" {
			publishDuration = duration - validationDuration - projectionDuration
		}
		if err == nil {
			switch max(validationDuration, projectionDuration, publishDuration) {
			case validationDuration:
				phase = "validation"
			case projectionDuration:
				phase = "projection"
			}
		}
		attributes = append(attributes, "phase", phase, "validation_ms", validationDuration.Milliseconds(),
			"projection_ms", projectionDuration.Milliseconds(), "publish_ms", publishDuration.Milliseconds())
	}
	if err != nil {
		if projectionFailureClass != "" {
			attributes = append(attributes, "reason", "projection_failed", "cause_class", projectionFailureClass)
		} else {
			attributes = append(attributes, "reason", hostedBindFailureReason(err))
		}
		s.logger.Log(
			context.Background(),
			loggerpkg.ErrorLevel(err, slog.LevelWarn),
			"mcp: hosted MCP bind failed",
			attributes...,
		)
		return
	}
	attributes = append(attributes, "tool_count", toolCount)
	s.logger.Info("mcp: hosted MCP bind established", attributes...)
}

func hostedBindFailureReason(err error) string {
	if refusal, ok := errors.AsType[hostedRefusal](err); ok {
		return string(refusal)
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "request_canceled"
	case errors.Is(err, ErrHostedDisabled):
		return "disabled"
	case errors.Is(err, ErrHostedSessionRequired):
		return "session_required"
	case errors.Is(err, ErrHostedNonceRequired):
		return "nonce_required"
	case errors.Is(err, ErrHostedNonceInvalid):
		return "nonce_invalid"
	case errors.Is(err, ErrHostedNonceExpired):
		return "nonce_expired"
	case errors.Is(err, ErrHostedPeerInvalid):
		return "peer_invalid"
	case errors.Is(err, ErrHostedBinaryInvalid):
		return "binary_invalid"
	case errors.Is(err, ErrHostedRegistryRequired):
		return "registry_unavailable"
	default:
		if reason, ok := tools.ReasonOf(err); ok {
			return "registry_" + string(reason)
		}
		return "projection_failed"
	}
}

// Projection returns the current session-callable tool projection for one bind.
func (s *HostedService) Projection(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
) (HostedProjectionResponse, error) {
	record, err := s.recordForBind(ctx, bindID, peer)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	response, err := s.projectionReadOnly(ctx, record)
	return cloneHostedProjectionResponse(s.listedProjectionForBind(record, response)), err
}

// ProjectionReadOnly returns the shared immutable projection snapshot without cloning it.
// Callers must treat the returned slices and maps as read-only (e.g. direct JSON serialization).
func (s *HostedService) ProjectionReadOnly(
	ctx context.Context,
	bindID string,
	peer PeerInfo,
) (HostedProjectionResponse, error) {
	record, err := s.recordForBind(ctx, bindID, peer)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	response, err := s.projectionReadOnly(ctx, record)
	return s.listedProjectionForBind(record, response), err
}

// RefreshProjectionReadOnly evaluates this bind without the stream refresh interval.
func (s *HostedService) RefreshProjectionReadOnly(
	ctx context.Context, bindID string, peer PeerInfo, installed string,
) (HostedProjectionResponse, error) {
	record, err := s.recordForBind(ctx, bindID, peer)
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	registry := s.currentRegistry()
	if registry == nil {
		return HostedProjectionResponse{}, ErrHostedRegistryRequired
	}
	response, verified := s.verifiedProjection(ctx, registry, record)
	if !verified {
		if runtime, ok := registry.(*tools.RuntimeRegistry); ok {
			ctx, _ = runtime.HostedProjectionContext(runtime.FreshReadContext(ctx))
		}
		response, err = catalogProjectionWithRedactionCheck(ctx, registry, record, buildHostedProjection)
		if err != nil {
			return HostedProjectionResponse{}, err
		}
	}
	response = s.listedProjectionForBind(record, response)
	s.mu.Lock()
	owned := s.ownsBindRecord(record)
	s.mu.Unlock()
	if !owned {
		return HostedProjectionResponse{}, ErrHostedBindNotFound
	}
	if installed != "" && response.Digest == installed {
		return HostedProjectionResponse{Digest: installed}, nil
	}
	return response, nil
}

// Call routes a hosted MCP tool call through the registry dispatch pipeline inside an mcp.hosted.call span.
func (s *HostedService) Call(
	ctx context.Context,
	req HostedCallRequest,
	peer PeerInfo,
) (response HostedCallResponse, err error) {
	record, recordErr := s.recordForBind(ctx, req.BindID, peer)
	if recordErr == nil {
		call, unwrapErr := tools.UnwrapRouterCall(
			tools.CallRequest{ToolID: tools.ToolID(strings.TrimSpace(req.ToolName)), Input: req.Input},
		)
		if unwrapErr != nil {
			return HostedCallResponse{}, unwrapErr
		}
		req.ToolName, req.Input, req.routedBy = call.ToolID.String(), call.Input, call.RoutedBy
	}
	if recordErr == nil && s.awaitResume != nil &&
		tools.RequiresPromptRun(tools.ToolID(strings.TrimSpace(req.ToolName))) {
		record, recordErr = s.terminalRun(ctx, record, peer)
	}
	ctx, span, outcome := startHostedCallSpan(ctx, record, strings.TrimSpace(req.ToolName))
	defer func() { endHostedCallSpan(span, outcome, err) }()
	if recordErr != nil {
		return HostedCallResponse{}, recordErr
	}
	return s.callRecord(ctx, record, req)
}

// The terminal transport is independent of the ACP notification stream.
// Recheck the peer and the exact run after a wait. Never dispatch a stale
// call against a replacement prompt or an expired bind.
func (s *HostedService) terminalRun(
	ctx context.Context,
	record *hostedBindRecord,
	peer PeerInfo,
) (*hostedBindRecord, error) {
	origin := record.runID
	if origin == "" {
		origin = record.lastRunID
	}
	if origin == "" {
		return record, nil
	}
	id, generation, transferred := s.awaitResume(ctx, record.sessionID, origin)
	if !transferred {
		return record, nil
	}
	current, err := s.recordForBind(ctx, record.bindID, peer)
	if err != nil {
		return nil, err
	}
	if id == "" || current.runID != id || current.generation != generation {
		return nil, ErrHostedRunRequired
	}
	return current, nil
}

func (s *HostedService) callRecord(
	ctx context.Context,
	record *hostedBindRecord,
	req HostedCallRequest,
) (HostedCallResponse, error) {
	hostedCallID := newHostedCallID()
	toolID := tools.ToolID(strings.TrimSpace(req.ToolName))
	if err := toolID.Validate(); err != nil {
		return HostedCallResponse{}, err
	}
	requiresRun := tools.RequiresPromptRun(toolID)
	if record.codex {
		if err := s.validateProxyCall(record, requiresRun); err != nil {
			return HostedCallResponse{}, err
		}
	}
	if requiresRun && (strings.TrimSpace(record.runID) == "" || record.generation <= 0) {
		return HostedCallResponse{}, ErrHostedRunRequired
	}
	input := cloneRaw(req.Input)
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	registry := s.currentRegistry()
	if registry == nil {
		return HostedCallResponse{}, ErrHostedRegistryRequired
	}
	call := tools.CallRequest{
		RoutedBy:          req.routedBy,
		ToolID:            toolID,
		ToolCallID:        strings.TrimSpace(req.ToolCallID),
		SessionID:         record.sessionID,
		WorkspaceID:       record.workspaceID,
		TrustedWorktreeID: record.worktreeID,
		AgentName:         record.agentName,
		RunID:             record.runID,
		Generation:        record.generation,
		CorrelationID:     strings.TrimSpace(req.CorrelationID),
		Input:             input,
	}
	var turnID string
	if s.componentRenderer != nil && s.activeTurnID != nil && strings.HasPrefix(toolID.String(), "ext__") {
		turnID = s.activeTurnID(ctx, record.sessionID, record.runID, record.generation)
	}
	var (
		result        tools.ToolResult
		err           error
		readDiscovery func() []tools.ToolID
	)
	if req.DiscoverTools && tools.IsCatalogDiscoveryTool(toolID) {
		ctx, readDiscovery = tools.WithCatalogDiscovery(ctx)
	}
	if bootstrap, ok := registry.(hostedBootstrapCallRegistry); ok {
		result, err = bootstrap.BootstrapSessionCall(ctx, record.scope(), call)
	} else {
		result, err = registry.Call(ctx, record.scope(), call)
	}
	if err != nil {
		return HostedCallResponse{}, err
	}
	response := HostedCallResponse{
		EffectiveToolID: result.EffectiveToolID, RequiresStructured: result.RequiresStructured,
		Result:        result,
		afterResponse: s.componentAfterResponse(ctx, record.scope(), call, result, hostedCallID, turnID),
	}
	if readDiscovery != nil {
		response.DiscoveredToolIDs = readDiscovery()
	}
	return response, nil
}

// ErrHostedLaunchMissing reports that a BindRun targeted a session with no
// live hosted launch record. A nil return from BindRun means the run identity
// was installed; this error lets callers distinguish a successful bind from a
// no-op against a vanished launch (e.g. after a runtime replacement replay
// spawn failure dropped the renewed launch record).
var ErrHostedLaunchMissing = errors.New("mcp: hosted launch record is missing for session")

// BindRun installs the authoritative active run identity for a hosted session.
func (s *HostedService) BindRun(ctx context.Context, sessionID, runID string, generation int64) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	sessionID = strings.TrimSpace(sessionID)
	runID = strings.TrimSpace(runID)
	if sessionID == "" || runID == "" || generation <= 0 {
		return errors.New("mcp: hosted run identity is incomplete")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	launch := s.launches[sessionID]
	if launch == nil {
		return ErrHostedLaunchMissing
	}
	launch.runID = runID
	launch.generation = generation
	launch.runTrace.bind(trace.SpanContextFromContext(ctx))
	for _, id := range launch.bindIDs {
		bind := s.binds[id]
		if bind == nil {
			continue
		}
		started := bind.runID != runID
		bind.runID = runID
		bind.generation = generation
		bind.runTrace = launch.runTrace
		if started {
			bind.runStarts.notify(nil)
		}
	}
	return nil
}

// ReleaseRun removes a matching active run identity from a hosted session.
func (s *HostedService) ReleaseRun(sessionID, runID string, generation int64) {
	if s == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	runID = strings.TrimSpace(runID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if launch := s.launches[sessionID]; launch != nil && launch.runID == runID && launch.generation == generation {
		launch.lastRunID = runID
		launch.runID = ""
		launch.generation = 0
		launch.runTrace.release()
		for _, id := range launch.bindIDs {
			bind := s.binds[id]
			if bind == nil || bind.runID != runID || bind.generation != generation {
				continue
			}
			bind.lastRunID = runID
			bind.runID = ""
			bind.generation = 0
			bind.runTrace = launch.runTrace
		}
	}
}

// ReleaseBind removes only this proxy. Another confirmed proxy can keep the launch ready.
func (s *HostedService) ReleaseBind(bindID string) {
	if s == nil {
		return
	}
	bindID = strings.TrimSpace(bindID)
	if bindID == "" {
		return
	}
	s.releaseProxy(bindID, nil)
}

// ReleaseBindForPeer checks ownership under the same lock that removes the bind.
func (s *HostedService) ReleaseBindForPeer(ctx context.Context, bindID string, peer PeerInfo) error {
	record, err := s.recordForBind(ctx, bindID, peer)
	if err != nil {
		return err
	}
	if !s.releaseProxy(record.bindID, &peer) {
		return ErrHostedBindNotFound
	}
	return nil
}
