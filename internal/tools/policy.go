package tools

import (
	"fmt"
	"slices"
	"strings"
)

const (
	policyResultAllowed          = "allowed"
	policyResultDenied           = "denied"
	policyResultApprovalRequired = "approval_required"
	policyResultDisabled         = "disabled"
	policyResultTrusted          = "trusted"
	policyResultUnrestricted     = "unrestricted"
	policyResultUnavailable      = "unavailable"
	policyResultConflicted       = "conflicted"
)

// PermissionMode mirrors ACP's static approval modes without importing config.
type PermissionMode string

const (
	// PermissionModeDenyAll requires explicit approval for every tool call.
	PermissionModeDenyAll PermissionMode = "deny-all"
	// PermissionModeApproveReads auto-approves read-only tools.
	PermissionModeApproveReads PermissionMode = "approve-reads"
	// PermissionModeApproveAll auto-approves otherwise allowed tools.
	PermissionModeApproveAll   PermissionMode = "approve-all"
	PermissionModeApproveEdits PermissionMode = "approve-edits"
	PermissionModeAuto         PermissionMode = "auto"
)

// ExternalDefault controls default policy for external executable sources.
type ExternalDefault string

const (
	// ExternalDefaultDisabled denies external sources unless explicitly granted.
	ExternalDefaultDisabled ExternalDefault = "disabled"
	// ExternalDefaultAsk allows external sources but requires approval.
	ExternalDefaultAsk ExternalDefault = "ask"
	// ExternalDefaultEnabled allows external sources subject to the ACP ceiling.
	ExternalDefaultEnabled ExternalDefault = "enabled"
)

// SourceGrant grants policy to one descriptor source owner. A ResourceID narrows the grant to that
// exact resource, because distinct servers can normalize to the same owner.
type SourceGrant struct {
	Kind       SourceKind `json:"kind"`
	Owner      string     `json:"owner"`
	ResourceID string     `json:"resource_id,omitempty"`
}

// ParseSourceGrant parses kind:owner source policy entries.
func ParseSourceGrant(raw string) (SourceGrant, error) {
	trimmed := strings.TrimSpace(raw)
	kindText, owner, ok := strings.Cut(trimmed, ":")
	if trimmed == "" || !ok || owner == "" || strings.Contains(owner, ":") {
		return SourceGrant{}, NewValidationError(
			"source_grant",
			ReasonSourceDisabled,
			"source grant must use kind:owner",
		)
	}
	grant := SourceGrant{Kind: SourceKind(kindText), Owner: owner}
	if err := grant.Validate("source_grant"); err != nil {
		return SourceGrant{}, err
	}
	return grant, nil
}

// Validate ensures the grant can match a source deterministically.
func (g SourceGrant) Validate(field string) error {
	switch g.Kind {
	case SourceMCP, SourceExtension:
	default:
		return NewValidationError(field+".kind", ReasonSourceDisabled, "source grant must target mcp or extension")
	}
	if strings.TrimSpace(g.Owner) == "" {
		return NewValidationError(field+".owner", ReasonSourceDisabled, "source grant owner is required")
	}
	return nil
}

// Match reports whether the grant covers the descriptor source.
func (g SourceGrant) Match(source SourceRef) bool {
	if g.ResourceID != "" {
		return g.Kind == source.Kind && g.ResourceID == source.ResourceID
	}
	return g.Kind == source.Kind && g.Owner == source.Owner
}

// AgentToolPolicy captures agent-local allow and deny grammar.
type AgentToolPolicy struct {
	Enforced  bool          `json:"-"`
	Tools     []ToolPattern `json:"-"`
	Toolsets  []ToolsetID   `json:"toolsets,omitempty"`
	DenyTools []ToolPattern `json:"-"`
}

// SessionToolPolicy captures concrete resolved lineage atoms.
type SessionToolPolicy struct {
	projectionDigest  [32]byte
	Enforced          bool     `json:"enforced"`
	Tools             []ToolID `json:"tools,omitempty"`
	MCPServers        []string `json:"mcp_servers,omitempty"`
	MCPByServer       bool     `json:"mcp_by_server,omitempty"`
	ExtensionsInherit bool     `json:"extensions_inherit,omitempty"`
}

// SessionToolGrant permits a same-publisher tool through the agent allow-list.
type SessionToolGrant struct {
	Publisher string
	Pattern   string
}

// PolicyInputs contains the config-neutral inputs for effective policy.
type PolicyInputs struct {
	SessionToolGrants []SessionToolGrant

	MCPReadOnlyTools map[string]bool
	// MCPResourceNames maps daemon resource IDs to logical config allowlist names.
	MCPResourceNames     map[string]string
	AlwaysOnLineage      bool
	CheckIn              *CheckInPolicy
	ToolsDisabled        bool
	SystemPermissionMode PermissionMode
	ExternalDefault      ExternalDefault
	ApprovalAvailable    bool
	TrustedSources       []SourceGrant
	AllowSources         []SourceGrant
	AllowTools           []ToolPattern
	AllowToolsets        []ToolsetID
	DenyTools            []ToolPattern
	Agent                AgentToolPolicy
	Session              SessionToolPolicy
}

// DefaultPolicyInputs returns conservative registry defaults.
func DefaultPolicyInputs() PolicyInputs {
	return PolicyInputs{
		SystemPermissionMode: PermissionModeApproveReads,
		ExternalDefault:      ExternalDefaultDisabled,
	}
}

// EffectivePolicyEvaluator computes policy below the ACP permission ceiling.
type EffectivePolicyEvaluator struct {
	inputs                   PolicyInputs
	registryAllowed          map[ToolID]struct{}
	agentAllowed             map[ToolID]struct{}
	sessionAllowed           map[ToolID]struct{}
	sessionAllowedMCPServers map[string]struct{}
	sessionNarrowedMCPOwners map[string]struct{}
}

var _ PolicyEvaluator = (*EffectivePolicyEvaluator)(nil)

// NewEffectivePolicyEvaluator validates and prepares a policy evaluator.
func NewEffectivePolicyEvaluator(
	inputs PolicyInputs,
	toolsets ToolsetCatalog,
	universe []ToolID,
) (*EffectivePolicyEvaluator, error) {
	return newEffectivePolicyEvaluator(inputs, toolsets, normalizeToolUniverse(universe))
}

func newEffectivePolicyEvaluatorWithNormalizedUniverse(
	inputs PolicyInputs,
	toolsets ToolsetCatalog,
	normalizedUniverse []ToolID,
) (*EffectivePolicyEvaluator, error) {
	return newEffectivePolicyEvaluator(inputs, toolsets, normalizedUniverse)
}

func newEffectivePolicyEvaluator(
	inputs PolicyInputs,
	toolsets ToolsetCatalog,
	normalizedUniverse []ToolID,
) (*EffectivePolicyEvaluator, error) {
	inputs, _ = dropRetiredPolicyInputs(inputs, toolsets, normalizedUniverse)
	return newEffectivePolicyEvaluatorFiltered(inputs, toolsets, normalizedUniverse)
}

func newEffectivePolicyEvaluatorFiltered(
	inputs PolicyInputs,
	toolsets ToolsetCatalog,
	normalizedUniverse []ToolID,
) (*EffectivePolicyEvaluator, error) {
	if err := validatePolicyInputs(inputs); err != nil {
		return nil, err
	}
	registryAllowed, err := expandOptionalPolicyAtoms(
		toolsets,
		inputs.AllowTools,
		inputs.AllowToolsets,
		normalizedUniverse,
	)
	if err != nil {
		return nil, err
	}
	agentAllowed, err := expandOptionalPolicyAtoms(
		toolsets,
		inputs.Agent.Tools,
		inputs.Agent.Toolsets,
		normalizedUniverse,
	)
	if err != nil {
		return nil, err
	}
	sessionAllowed, sessionNarrowedMCPOwners, err := normalizeSessionPolicyAtoms(
		inputs.Session.Tools,
		inputs.Session.Enforced && inputs.Session.MCPByServer,
	)
	if err != nil {
		return nil, err
	}
	var sessionAllowedMCPServers map[string]struct{}
	if inputs.Session.Enforced && len(inputs.Session.MCPServers) > 0 {
		sessionAllowedMCPServers = make(map[string]struct{}, len(inputs.Session.MCPServers))
		for _, name := range inputs.Session.MCPServers {
			sessionAllowedMCPServers[name] = struct{}{}
		}
	}

	return &EffectivePolicyEvaluator{
		inputs:                   inputs,
		registryAllowed:          registryAllowed,
		agentAllowed:             agentAllowed,
		sessionAllowed:           sessionAllowed,
		sessionAllowedMCPServers: sessionAllowedMCPServers,
		sessionNarrowedMCPOwners: sessionNarrowedMCPOwners,
	}, nil
}

func validatePolicyInputs(inputs PolicyInputs) error {
	switch inputs.SystemPermissionMode {
	case "",
		PermissionModeDenyAll,
		PermissionModeApproveReads,
		PermissionModeApproveEdits,
		PermissionModeAuto,
		PermissionModeApproveAll:
	default:
		return NewValidationError("system_permission_mode", ReasonPolicyDenied, "unsupported permission mode")
	}
	switch inputs.ExternalDefault {
	case "", ExternalDefaultDisabled, ExternalDefaultAsk, ExternalDefaultEnabled:
	default:
		return NewValidationError("external_default", ReasonSourceDisabled, "unsupported external default")
	}
	for i, grant := range inputs.TrustedSources {
		if err := grant.Validate(fmt.Sprintf("source_grants[0][%d]", i)); err != nil {
			return err
		}
	}
	for i, grant := range inputs.AllowSources {
		if err := grant.Validate(fmt.Sprintf("source_grants[1][%d]", i)); err != nil {
			return err
		}
	}
	for i, id := range inputs.AllowToolsets {
		if err := id.Validate(); err != nil {
			return wrapField(err, fmt.Sprintf("toolsets[%d]", i))
		}
	}
	offset := len(inputs.AllowToolsets)
	for i, id := range inputs.Agent.Toolsets {
		if err := id.Validate(); err != nil {
			return wrapField(err, fmt.Sprintf("toolsets[%d]", offset+i))
		}
	}
	return nil
}

func expandOptionalPolicyAtoms(
	toolsets ToolsetCatalog,
	patterns []ToolPattern,
	toolsetIDs []ToolsetID,
	universe []ToolID,
) (map[ToolID]struct{}, error) {
	if len(patterns) == 0 && len(toolsetIDs) == 0 {
		return nil, nil
	}
	expanded := make(map[ToolID]struct{}, len(patterns))
	for _, pattern := range patterns {
		if id, ok := pattern.exactID(); ok {
			expanded[id] = struct{}{}
			continue
		}
		collectPatternMatches(pattern, universe, expanded)
	}
	if len(toolsetIDs) == 0 {
		return expanded, nil
	}
	ids, err := toolsets.expandPatternsNormalized(nil, toolsetIDs, universe)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		expanded[id] = struct{}{}
	}
	return expanded, nil
}

func normalizeSessionPolicyAtoms(
	ids []ToolID,
	trackMCPOwners bool,
) (map[ToolID]struct{}, map[string]struct{}, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	allowed := make(map[ToolID]struct{}, len(ids))
	var narrowedOwners map[string]struct{}
	for i, id := range ids {
		if err := id.Validate(); err != nil {
			return nil, nil, wrapField(err, fmt.Sprintf("session.tools[%d]", i))
		}
		allowed[id] = struct{}{}
		if trackMCPOwners && strings.HasPrefix(string(id), "mcp__") {
			if owner, err := MCPToolOwner(id); err == nil {
				if narrowedOwners == nil {
					narrowedOwners = make(map[string]struct{})
				}
				narrowedOwners[owner] = struct{}{}
			}
		}
	}
	return allowed, narrowedOwners, nil
}

func (e *EffectivePolicyEvaluator) permissionMode() PermissionMode {
	if e.inputs.SystemPermissionMode == "" {
		return PermissionModeApproveReads
	}
	return e.inputs.SystemPermissionMode
}

func (e *EffectivePolicyEvaluator) externalDefault() ExternalDefault {
	if e.inputs.ExternalDefault == "" {
		return ExternalDefaultDisabled
	}
	return e.inputs.ExternalDefault
}

func (e *EffectivePolicyEvaluator) agentPolicyRestricts() bool {
	return e.inputs.Agent.Enforced || len(e.inputs.Agent.Tools) > 0 || len(e.inputs.Agent.Toolsets) > 0
}

func (e *EffectivePolicyEvaluator) matchesAny(patterns []ToolPattern, id ToolID) bool {
	for _, pattern := range patterns {
		if pattern.Match(id) {
			return true
		}
	}
	return false
}

func (e *EffectivePolicyEvaluator) evaluateSourcePolicy(
	d Descriptor,
	decision *EffectiveToolDecision,
) (bool, bool) {
	if d.Source.Kind == SourceBuiltin {
		return true, false
	}
	if d.Source.Kind == SourceDynamic {
		denyDecision(decision, ReasonSourceDisabled)
		decision.SourcePolicyResult = policyResultDenied
		return false, false
	}
	if e.hasExplicitSourceGrant(d) || e.hasExplicitToolGrant(d.ID) {
		decision.SourcePolicyResult = policyResultAllowed
		if e.externalDefault() == ExternalDefaultAsk {
			decision.SourcePolicyResult = policyResultApprovalRequired
			return true, true
		}
		return true, false
	}
	if e.isTrustedReadOnlySource(d) {
		decision.SourcePolicyResult = policyResultTrusted
		return true, false
	}

	switch e.externalDefault() {
	case ExternalDefaultEnabled:
		decision.SourcePolicyResult = policyResultAllowed
		return true, false
	case ExternalDefaultAsk:
		decision.SourcePolicyResult = policyResultApprovalRequired
		return true, true
	default:
		denyDecision(decision, ReasonSourceDisabled)
		decision.SourcePolicyResult = policyResultDenied
		return false, false
	}
}

func (e *EffectivePolicyEvaluator) hasExplicitSourceGrant(d Descriptor) bool {
	for _, grant := range e.inputs.AllowSources {
		if grant.Match(d.Source) {
			return true
		}
	}
	return false
}

func (e *EffectivePolicyEvaluator) hasExplicitToolGrant(id ToolID) bool {
	if _, ok := e.registryAllowed[id]; ok {
		return true
	}
	if _, ok := e.agentAllowed[id]; ok {
		return true
	}
	return false
}

func (e *EffectivePolicyEvaluator) isTrustedReadOnlySource(d Descriptor) bool {
	if !isReadOnlyAutoApprovable(d) {
		return false
	}
	for _, grant := range e.inputs.TrustedSources {
		if grant.Match(d.Source) {
			return true
		}
	}
	return false
}

func isReadOnlyAutoApprovable(d Descriptor) bool {
	return AccessOf(d) == AccessRead
}

func isSessionVisible(visibility Visibility) bool {
	return visibility == VisibilitySession || visibility == VisibilityModel
}

func denyDecision(decision *EffectiveToolDecision, reason ReasonCode) {
	decision.VisibleToSession = false
	decision.Callable = false
	appendDecisionReason(decision, reason)
}

func requireApproval(decision *EffectiveToolDecision, approvalAvailable bool) {
	decision.ApprovalRequired = true
	appendDecisionReason(decision, ReasonApprovalRequired)
	if approvalAvailable {
		return
	}
	decision.VisibleToSession = false
	decision.Callable = false
	appendDecisionReason(decision, ReasonApprovalUnreachable)
}

func applyAvailabilityDecision(decision EffectiveToolDecision, availability Availability) EffectiveToolDecision {
	if availability.Conflicted {
		decision.AvailabilityResult = policyResultConflicted
		decision.VisibleToSession = false
		decision.Callable = false
		appendDecisionReasons(&decision, availability.ReasonCodes)
		return decision
	}
	if availability.Executable {
		decision.AvailabilityResult = policyResultAllowed
		return decision
	}

	decision.AvailabilityResult = policyResultUnavailable
	decision.VisibleToSession = false
	decision.Callable = false
	if len(availability.ReasonCodes) > 0 {
		appendDecisionReasons(&decision, availability.ReasonCodes)
		return decision
	}
	switch {
	case !availability.Enabled:
		appendDecisionReason(&decision, ReasonSourceDisabled)
	case !availability.Available:
		appendDecisionReason(&decision, ReasonBackendUnhealthy)
	case !availability.Authorized:
		appendDecisionReason(&decision, ReasonPolicyDenied)
	default:
		appendDecisionReason(&decision, ReasonBackendNotExecutable)
	}
	return decision
}

func appendDecisionReasons(decision *EffectiveToolDecision, reasons []ReasonCode) {
	for _, reason := range reasons {
		appendDecisionReason(decision, reason)
	}
}

func appendDecisionReason(decision *EffectiveToolDecision, reason ReasonCode) {
	if reason == "" || slices.Contains(decision.ReasonCodes, reason) {
		return
	}
	decision.ReasonCodes = append(decision.ReasonCodes, reason)
}
