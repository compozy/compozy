package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	roleErrorUnknown       = contract.CodeRoleUnknown
	roleErrorAgentNotFound = contract.CodeRoleAgentNotFound
)

// RoleResolutionError is a deterministic role-resolution failure.
type RoleResolutionError struct {
	Code  string
	Role  compozyconfig.RoleName
	Agent string
	Err   error
}

func (e *RoleResolutionError) Error() string {
	if e == nil {
		return "role resolution failed"
	}
	parts := []string{e.Code, string(e.Role)}
	if strings.TrimSpace(e.Agent) != "" {
		parts = append(parts, strings.TrimSpace(e.Agent))
	}
	if e.Err != nil {
		parts = append(parts, e.Err.Error())
	}
	return strings.Join(parts, ": ")
}

func (e *RoleResolutionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// DiagnosticCode returns the stable public code for transport projections.
func (e *RoleResolutionError) DiagnosticCode() string {
	if e == nil {
		return ""
	}
	return strings.TrimSpace(e.Code)
}

// ResolvedRole is one invocation-time role routing decision.
type ResolvedRole struct {
	Role            compozyconfig.RoleName
	Enabled         bool
	AgentName       string
	Builtin         bool
	Inherit         bool
	AgentDef        compozyconfig.AgentDef
	Provider        string
	Model           string
	ReasoningEffort string
	runtime         *resolvedRoleRuntime
	Fallbacks       []compozyconfig.RoleFallback
	// PrimaryDisabled skips the primary route because its provider is disabled (BR-6).
	PrimaryDisabled bool
	Provenance      map[string]string
	eventWriter     roleEventSummaryWriter
}

type RoleResolver interface {
	Resolve(ctx context.Context, workspaceID string, role compozyconfig.RoleName) (ResolvedRole, error)
}

type roleAgentResolver interface {
	ResolveAgent(name string, resolved *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error)
}

type roleResolver struct {
	profileNames      session.ProfileNameResolver
	config            *compozyconfig.Config
	activeConfig      func() *compozyconfig.Config // Overrides config when the daemon can apply a new one.
	workspaceResolver workspacepkg.RuntimeResolver
	agents            roleAgentResolver
	events            roleEventSummaryWriter
}

var _ RoleResolver = (*roleResolver)(nil)

func newRoleResolver(
	cfg *compozyconfig.Config,
	workspaceResolver workspacepkg.RuntimeResolver,
	agents roleAgentResolver,
	eventWriters ...roleEventSummaryWriter,
) *roleResolver {
	resolver := &roleResolver{config: cfg, workspaceResolver: workspaceResolver, agents: agents}
	if len(eventWriters) > 0 {
		resolver.events = eventWriters[0]
	}
	return resolver
}

func (r *roleResolver) Resolve(
	ctx context.Context,
	workspaceID string,
	role compozyconfig.RoleName,
) (ResolvedRole, error) {
	resolved, _, err := r.resolveEffective(ctx, workspaceID, role)
	if err != nil {
		return ResolvedRole{}, errors.Join(err, r.recordRoleResolveError(ctx, workspaceID, role, err))
	}
	resolved.eventWriter = r.events
	return resolved, nil
}

func (r *roleResolver) resolveEffective(
	ctx context.Context,
	workspaceID string,
	role compozyconfig.RoleName,
) (ResolvedRole, *compozyconfig.Config, error) {
	effectiveConfig, resolvedWorkspace, err := r.effectiveRoleConfig(ctx, workspaceID)
	if err != nil {
		return ResolvedRole{}, nil, err
	}

	common, err := roleConfig(&effectiveConfig.Roles, role)
	if err != nil {
		return ResolvedRole{}, nil, err
	}
	resolved := ResolvedRole{
		Role:            role,
		Enabled:         common.Enabled,
		Fallbacks:       append([]compozyconfig.RoleFallback(nil), common.FallbackChain...),
		Provenance:      roleProvenance(role, effectiveConfig),
		Provider:        strings.TrimSpace(common.Provider),
		Model:           strings.TrimSpace(common.Model),
		ReasoningEffort: strings.TrimSpace(common.ReasoningEffort),
	}
	resolved.setRuntime(speedpkg.Speed(strings.TrimSpace(string(common.Speed))), common.ACPOptions)
	if !resolved.Enabled {
		populateDisabledRoleIdentity(role, common, &resolved)
		return resolved, effectiveConfig, nil
	}

	agentName := strings.TrimSpace(common.Agent)
	if agentName == "" {
		resolved.Inherit = defaultRoleInherits(role)
	}
	if resolved.Inherit {
		correlation := roleInvocationCorrelationFromContext(ctx, workspaceID)
		agentName = strings.TrimSpace(correlation.AgentName)
		if agentName == "" {
			return resolved, effectiveConfig, nil
		}
	}
	if agentName != "" {
		agentDef, builtin, resolveErr := r.resolveRoleAgent(role, agentName, resolvedWorkspace)
		if resolveErr != nil {
			return ResolvedRole{}, nil, resolveErr
		}
		resolved.AgentName = agentName
		resolved.AgentDef = agentDef
		resolved.Builtin = builtin
	}

	if err := resolveRoleRuntime(effectiveConfig, common, &resolved); err != nil {
		return ResolvedRole{}, nil, fmt.Errorf("daemon: resolve %s role runtime: %w", role, err)
	}
	if err := skipDisabledRoleRoutes(effectiveConfig, &resolved); err != nil {
		return ResolvedRole{}, nil, err
	}
	return resolved, effectiveConfig, nil
}

func populateDisabledRoleIdentity(
	role compozyconfig.RoleName,
	common compozyconfig.RoleConfig,
	resolved *ResolvedRole,
) {
	if resolved == nil {
		return
	}
	agentName := strings.TrimSpace(common.Agent)
	if agentName == "" {
		resolved.Inherit = defaultRoleInherits(role)
	}
	if builtin, ok := compozyconfig.BuiltinAgentDef(agentName); ok {
		resolved.AgentName = agentName
		resolved.AgentDef = builtin
		resolved.Builtin = true
	}
}

func (r *roleResolver) effectiveRoleConfig(
	ctx context.Context,
	workspaceID string,
) (*compozyconfig.Config, *workspacepkg.ResolvedWorkspace, error) {
	if ctx == nil {
		return nil, nil, errors.New("daemon: role resolver context is required")
	}
	if r == nil || r.config == nil {
		return nil, nil, errors.New("daemon: role resolver config is required")
	}
	target := strings.TrimSpace(workspaceID)
	if target == "" {
		if r.activeConfig != nil {
			return r.activeConfig(), nil, nil
		}
		return r.config, nil, nil
	}
	if r.workspaceResolver == nil {
		return nil, nil, errors.New("daemon: workspace resolver is required for workspace role resolution")
	}
	resolved, err := resolveRuntimeProfileWorkspace(
		ctx,
		r.workspaceResolver,
		r.profileNames,
		target,
		roleInvocationCorrelationFromContext(ctx, workspaceID).ProfileID,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("daemon: resolve role workspace %q: %w", target, err)
	}
	return &resolved.Config, &resolved, nil
}

func (r *roleResolver) resolveRoleAgent(
	role compozyconfig.RoleName,
	name string,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
) (compozyconfig.AgentDef, bool, error) {
	if builtin, ok := compozyconfig.BuiltinAgentDef(name); ok {
		return builtin, true, nil
	}
	if r.agents == nil {
		return compozyconfig.AgentDef{}, false, &RoleResolutionError{
			Code: roleErrorAgentNotFound, Role: role, Agent: name, Err: workspacepkg.ErrAgentNotAvailable,
		}
	}
	agent, err := r.agents.ResolveAgent(name, resolvedWorkspace)
	if err != nil {
		if errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
			return compozyconfig.AgentDef{}, false, &RoleResolutionError{
				Code: roleErrorAgentNotFound, Role: role, Agent: name, Err: err,
			}
		}
		return compozyconfig.AgentDef{}, false, fmt.Errorf("daemon: resolve role agent %q: %w", name, err)
	}
	return agent, false, nil
}

func resolveRoleRuntime(cfg *compozyconfig.Config, common compozyconfig.RoleConfig, resolved *ResolvedRole) error {
	if resolved == nil {
		return errors.New("resolved role is required")
	}
	// Role routing is narrower than the operator's per-agent override, so it layers on top.
	route := cfg.ApplyAgentOverride(compozyconfig.CloneAgentDef(resolved.AgentDef))
	dropForeignProviderRuntime(cfg, common.Provider, &route)
	if model := strings.TrimSpace(common.Model); model != "" && model != cfg.EffectiveAgentModel(route) &&
		strings.TrimSpace(common.ReasoningEffort) == "" {
		// A different role model owns its effort default, as a session model change does.
		route.ReasoningEffort = ""
	}
	route.Provider = firstRoleValue(common.Provider, route.Provider)
	route.Model = firstRoleValue(common.Model, route.Model)
	route.ReasoningEffort = firstRoleValue(common.ReasoningEffort, route.ReasoningEffort)
	if strings.TrimSpace(string(common.Speed)) != "" {
		route.SetSpeed(common.Speed)
	}
	if len(common.ACPOptions) > 0 {
		route.SetACPOptions(common.ACPOptions)
	}
	resolved.setRuntime(route.SpeedValue(), route.ACPOptionsValue())
	if strings.TrimSpace(route.Provider) == "" && cfg != nil {
		route.Provider = strings.TrimSpace(cfg.Defaults.Provider)
	}
	if strings.TrimSpace(route.Provider) == "" {
		if strings.TrimSpace(route.Model) != "" {
			return errors.New("provider is required when model is set")
		}
		resolved.ReasoningEffort = strings.TrimSpace(route.ReasoningEffort)
		return nil
	}
	if cfg == nil {
		return errors.New("config is required")
	}
	if cfg.IsProviderDisabled(route.Provider) {
		// A disabled primary never runs (BR-6), so its runtime must not fail resolution before
		// skipDisabledRoleRoutes can fall back to an enabled route.
		resolved.Provider = compozyconfig.CanonicalProviderName(route.Provider)
		resolved.Model = strings.TrimSpace(route.Model)
		resolved.ReasoningEffort = strings.TrimSpace(route.ReasoningEffort)
		return nil
	}
	runtime, err := cfg.ResolveAgentDefinition(route)
	if err != nil {
		return err
	}
	resolved.Provider = runtime.Provider
	resolved.Model = runtime.Model
	resolved.ReasoningEffort = runtime.ReasoningEffort
	// Session startup resolves permission-derived ACP defaults using the helper's policy.
	resolved.setRuntime(runtime.SpeedValue(), route.ACPOptionsValue())
	return nil
}

// dropForeignProviderRuntime mirrors the session provider-switch rule: a role that selects a
// different provider owns its complete runtime, so the definition's command, model, and effort
// (authored or overridden) never leak to that provider.
func dropForeignProviderRuntime(cfg *compozyconfig.Config, roleProvider string, route *compozyconfig.AgentDef) {
	selected := compozyconfig.CanonicalProviderName(roleProvider)
	if selected == "" {
		return
	}
	current := strings.TrimSpace(route.Provider)
	if current == "" && cfg != nil {
		current = cfg.Defaults.Provider
	}
	if selected != compozyconfig.CanonicalProviderName(current) {
		route.Command, route.Model, route.ReasoningEffort = "", "", ""
	}
}

func roleConfig(roles *compozyconfig.RolesConfig, role compozyconfig.RoleName) (compozyconfig.RoleConfig, error) {
	if roles == nil {
		return compozyconfig.RoleConfig{}, errors.New("roles config is required")
	}
	switch role {
	case compozyconfig.RoleAutoTitle:
		return roles.AutoTitle, nil
	case compozyconfig.RoleActionReview:
		return roles.ActionReview, nil
	case compozyconfig.RoleBackground:
		return roles.Background, nil
	default:
		return compozyconfig.RoleConfig{}, &RoleResolutionError{Code: roleErrorUnknown, Role: role}
	}
}

func defaultRoleInherits(role compozyconfig.RoleName) bool {
	return knownRole(role)
}

func roleProvenance(
	role compozyconfig.RoleName,
	effective *compozyconfig.Config,
) map[string]string {
	effectiveFields := roleFields(role, &effective.Roles)
	provenance := make(map[string]string, len(effectiveFields))
	for field := range effectiveFields {
		source := effective.RoleFieldSource(role, field)
		if source == "" {
			source = compozyconfig.RoleFieldSourceDefault
		}
		provenance[field] = source
	}
	return provenance
}

func roleFields(role compozyconfig.RoleName, roles *compozyconfig.RolesConfig) map[string]any {
	common, err := roleConfig(roles, role)
	if err != nil {
		return nil
	}
	fields := map[string]any{
		compozyconfig.RoleFieldEnabled:    common.Enabled,
		daemonAgentField:                  common.Agent,
		compozyconfig.RoleFieldProvider:   common.Provider,
		compozyconfig.RoleFieldModel:      common.Model,
		compozyconfig.RoleFieldReasoning:  common.ReasoningEffort,
		compozyconfig.RoleFieldSpeed:      common.Speed,
		compozyconfig.RoleFieldACPOptions: common.ACPOptions,
		compozyconfig.RoleFieldFallbacks:  common.FallbackChain,
	}
	return fields
}

func firstRoleValue(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
