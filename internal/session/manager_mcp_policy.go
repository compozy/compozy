package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// ErrHostedMCPBindMissing identifies a lost proxy binding that requires native-session recovery.
var ErrHostedMCPBindMissing = errors.New("session: hosted MCP bind is missing")

// ErrHostedRunLaunchMissing reports that a run bind targeted a session with no
// live hosted launch record. The ordinary prompt path treats this as "hosted
// MCP is not active for this session" and continues; the async clarify-resume
// path treats it as a failed bind and rolls back, because that turn is expected
// to own a hosted identity.
var ErrHostedRunLaunchMissing = errors.New("session: hosted run launch is missing")

// HostedMCPReadinessError identifies a bind timeout or projection failure reported by the launcher.
type HostedMCPReadinessError struct{ Cause error }

var _ error = (*HostedMCPReadinessError)(nil)

func (e *HostedMCPReadinessError) Error() string { return e.Cause.Error() }
func (e *HostedMCPReadinessError) Unwrap() error { return e.Cause }

// Hosts that cache tools reload the existing native session at a turn boundary.
type hostedMCPToolState interface {
	WaitForBindToolDigest(context.Context, string) (string, error)
	ToolDigest(context.Context, string) (string, error)
	InitialToolDigest(string) (string, bool)
}

func (m *Manager) captureHostedMCPDigest(ctx context.Context, session *Session) error {
	state, ok := m.hostedMCP.(hostedMCPToolState)
	if !ok {
		return m.hostedMCP.WaitForBind(ctx, session.ID)
	}
	digest, err := state.WaitForBindToolDigest(ctx, session.ID)
	if err != nil {
		return fmt.Errorf("session: confirm MCP projection: %w", err)
	}
	session.mu.Lock()
	session.hostedMCPRequiresReload = true
	session.hostedMCPDigest = digest
	session.mu.Unlock()
	return nil
}

func (m *Manager) hostedMCPToolsChanged(ctx context.Context, session *Session) bool {
	if session.processHandle() == nil {
		return false
	}
	session.mu.RLock()
	before, reload := session.hostedMCPDigest, session.hostedMCPRequiresReload
	directBefore := session.directMCPDigest
	session.mu.RUnlock()
	if m.hostedMCP == nil && directBefore != "" {
		return m.directMCPConfigurationChanged(ctx, session, directBefore)
	}
	if !reload {
		return false
	}
	state, ok := m.hostedMCP.(hostedMCPToolState)
	if !ok {
		return false
	}
	if initial, ready := state.InitialToolDigest(session.ID); ready {
		before = initial
		session.mu.Lock()
		session.hostedMCPDigest = initial
		session.mu.Unlock()
	} else if before == "" {
		// Some hosts establish MCP only during their first prompt.
		return false
	}
	digest, err := state.ToolDigest(ctx, session.ID)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		// A lost proxy must be reloaded; failing admission here would strand every later turn.
		return errors.Is(err, ErrHostedMCPBindMissing)
	}
	return digest != before
}

func (m *Manager) directMCPConfigurationChanged(ctx context.Context, session *Session, before string) bool {
	plan, err := m.currentMCPRuntimePlan(ctx, session)
	if err != nil {
		return false
	}
	servers, err := m.sessionMCPServers(ctx, &plan.spec, plan.runtime.agent, plan.runtime.agentDef)
	return err == nil && ctx.Err() == nil && directMCPDigest(servers) != before
}

// Match the accepted fallback route when checking its MCP servers, rather than re-resolving the primary account.
func (m *Manager) currentMCPRuntimePlan(ctx context.Context, session *Session) (*promptRuntimePlan, error) {
	binding := session.runtimeBindingSnapshot()
	return m.preparePromptRuntimePlanForRoute(
		ctx,
		session,
		binding.selection,
		binding.acceptedCommand,
		binding.acceptedSessionEnv,
	)
}

// The launch fingerprint stays in memory; neither it nor config secrets are logged or persisted.
func directMCPDigest(servers []compozyconfig.MCPServer) string {
	servers = slices.Clone(servers)
	slices.SortFunc(servers, func(a, b compozyconfig.MCPServer) int {
		return strings.Compare(a.EffectiveRuntimeName(), b.EffectiveRuntimeName())
	})
	data, err := json.Marshal(servers)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
