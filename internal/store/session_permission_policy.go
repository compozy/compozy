package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PermissionIntent distinguishes live scope inheritance from an authored list.
type PermissionIntent string

const (
	PermissionInherit PermissionIntent = "inherit"
	PermissionList    PermissionIntent = "list"
)

// SessionPermissionPolicy captures stored permission intent and concrete atoms.
type SessionPermissionPolicy struct {
	DelegationApprovals string           `json:"-"`
	WorkspacePathsMode  PermissionIntent `json:"workspace_paths_mode,omitempty"`
	MCPServersMode      PermissionIntent `json:"mcp_servers_mode,omitempty"`
	ToolsMode           PermissionIntent `json:"tools_mode,omitempty"`
	AncestorMCPCeiling  *[]string        `json:"ancestor_mcp_ceiling,omitzero"`
	Tools               []string         `json:"tools"`
	Skills              []string         `json:"skills"`
	MCPServers          []string         `json:"mcp_servers"`
	WorkspacePaths      []string         `json:"workspace_paths"`
	// Materialized fields distinguish generated delegation budgets from authored ceilings.
	// They are internal persistence metadata and are omitted by public contract mappers.
	MaterializedTools      bool `json:"materialized_tools,omitempty"`
	MaterializedMCPServers bool `json:"materialized_mcp_servers,omitempty"`
}

// NormalizeSessionPermissionPolicy returns a policy with stable, trimmed atom lists.
func NormalizeSessionPermissionPolicy(policy SessionPermissionPolicy) SessionPermissionPolicy {
	var ceiling *[]string
	if policy.AncestorMCPCeiling != nil {
		ceiling = new(normalizePolicyAtoms(*policy.AncestorMCPCeiling))
	}
	return SessionPermissionPolicy{
		DelegationApprovals:    policy.DelegationApprovals,
		WorkspacePathsMode:     policy.WorkspacePathsMode,
		MCPServersMode:         policy.MCPServersMode,
		ToolsMode:              policy.ToolsMode,
		AncestorMCPCeiling:     ceiling,
		Tools:                  normalizePolicyAtoms(policy.Tools),
		Skills:                 normalizePolicyAtoms(policy.Skills),
		MCPServers:             normalizePolicyAtoms(policy.MCPServers),
		WorkspacePaths:         normalizePolicyAtoms(policy.WorkspacePaths),
		MaterializedTools:      policy.MaterializedTools,
		MaterializedMCPServers: policy.MaterializedMCPServers,
	}
}

// normalizeSessionPermissionPolicyInPlace normalizes freshly decoded policy slices without cloning canonical lists.
func normalizeSessionPermissionPolicyInPlace(policy SessionPermissionPolicy) SessionPermissionPolicy {
	if policy.AncestorMCPCeiling != nil {
		normalized := normalizePolicyAtomsInPlace(*policy.AncestorMCPCeiling)
		policy.AncestorMCPCeiling = &normalized
	}
	policy.Tools = normalizePolicyAtomsInPlace(policy.Tools)
	policy.Skills = normalizePolicyAtomsInPlace(policy.Skills)
	policy.MCPServers = normalizePolicyAtomsInPlace(policy.MCPServers)
	policy.WorkspacePaths = normalizePolicyAtomsInPlace(policy.WorkspacePaths)
	return policy
}

func validateSessionPermissionPolicy(policy SessionPermissionPolicy) error {
	if err := validatePermissionIntent(policy.WorkspacePathsMode); err != nil {
		return err
	}
	if err := validatePermissionIntent(policy.MCPServersMode); err != nil {
		return err
	}
	if err := validatePermissionIntent(policy.ToolsMode); err != nil {
		return err
	}
	for idx, value := range policy.Tools {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("store: session permission policy tools contains an empty atom")
		}
		if err := validateCanonicalToolIDAtom(value); err != nil {
			return fmt.Errorf(
				"store: session permission policy tools[%d] must be canonical ToolID: %w",
				idx,
				err,
			)
		}
	}
	if err := validateNonEmptyPolicyAtoms("skills", policy.Skills); err != nil {
		return err
	}
	if err := validateNonEmptyPolicyAtoms("mcp_servers", policy.MCPServers); err != nil {
		return err
	}
	if err := validateNonEmptyPolicyAtoms("workspace_paths", policy.WorkspacePaths); err != nil {
		return err
	}
	return nil
}

func validatePermissionIntent(mode PermissionIntent) error {
	if mode != "" && mode != PermissionInherit && mode != PermissionList {
		return fmt.Errorf("store: invalid permission intent %q", mode)
	}
	return nil
}

func validateNonEmptyPolicyAtoms(name string, values []string) error {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("store: session permission policy %s contains an empty atom", name)
		}
	}
	return nil
}

// ValidateChildSessionToolSubset ensures child concrete tool atoms cannot exceed the parent.
func ValidateChildSessionToolSubset(parent SessionPermissionPolicy, child SessionPermissionPolicy) error {
	normalizedParent := NormalizeSessionPermissionPolicy(parent)
	normalizedChild := NormalizeSessionPermissionPolicy(child)
	if err := validateSessionPermissionPolicy(normalizedParent); err != nil {
		return fmt.Errorf("store: parent session permission policy invalid: %w", err)
	}
	if err := validateSessionPermissionPolicy(normalizedChild); err != nil {
		return fmt.Errorf("store: child session permission policy invalid: %w", err)
	}

	parentTools := make(map[string]struct{}, len(normalizedParent.Tools))
	for _, tool := range normalizedParent.Tools {
		parentTools[tool] = struct{}{}
	}
	for _, tool := range normalizedChild.Tools {
		if _, ok := parentTools[tool]; !ok {
			return fmt.Errorf("store: child session tool %q exceeds parent permission policy", tool)
		}
	}
	return nil
}

func validateCanonicalToolIDAtom(value string) error {
	n := len(value)
	if n == 0 {
		return fmt.Errorf("id is required")
	}
	if n > 64 {
		return fmt.Errorf("id exceeds 64 characters")
	}
	// Single-pass ASCII validation matching the exact canonical ToolID segment rules.
	hasSeparator := false
	segStart := 0
	for i := 0; i < n; {
		if value[i] == '_' && i+1 < n && value[i+1] == '_' {
			if i+2 < n && value[i+2] == '_' {
				return fmt.Errorf("reserved separator is ambiguous")
			}
			if err := validateToolIDSegment(value[segStart:i]); err != nil {
				return err
			}
			hasSeparator = true
			i += 2
			segStart = i
			continue
		}
		i++
	}
	if !hasSeparator {
		return fmt.Errorf("id must include canonical namespace separator")
	}
	return validateToolIDSegment(value[segStart:n])
}

func validateToolIDSegment(segment string) error {
	if segment == "" {
		return fmt.Errorf("id contains an empty segment")
	}
	if segment[0] == '_' || segment[len(segment)-1] == '_' {
		return fmt.Errorf("segment uses reserved underscore boundary")
	}
	if segment[0] < 'a' || segment[0] > 'z' {
		return fmt.Errorf("segment must start with a lowercase letter")
	}
	for i := 1; i < len(segment); i++ {
		c := segment[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return fmt.Errorf("segment contains an unsupported character")
	}
	return nil
}

func hasEdgeWhitespace(value string) bool {
	if value == "" {
		return false
	}
	first := value[0]
	if first <= ' ' {
		return first == ' ' || first == '\t' || first == '\n' || first == '\r' || first == '\v' || first == '\f'
	}
	if first >= utf8.RuneSelf {
		r, _ := utf8.DecodeRuneInString(value)
		if unicode.IsSpace(r) {
			return true
		}
	}
	last := value[len(value)-1]
	if last <= ' ' {
		return last == ' ' || last == '\t' || last == '\n' || last == '\r' || last == '\v' || last == '\f'
	}
	if last >= utf8.RuneSelf {
		r, _ := utf8.DecodeLastRuneInString(value)
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func isCanonicalPolicyAtoms(values []string) bool {
	for i, value := range values {
		if hasEdgeWhitespace(value) {
			return false
		}
		if i > 0 && values[i-1] >= value {
			return false
		}
	}
	return true
}

func normalizePolicyAtoms(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	if isCanonicalPolicyAtoms(values) {
		return slices.Clone(values)
	}
	normalized := make([]string, len(values))
	for i, value := range values {
		normalized[i] = strings.TrimSpace(value)
	}
	slices.Sort(normalized)
	return slices.Compact(normalized)
}

func normalizePolicyAtomsInPlace(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	if isCanonicalPolicyAtoms(values) {
		return values
	}
	for i, value := range values {
		values[i] = strings.TrimSpace(value)
	}
	slices.Sort(values)
	return slices.Compact(values)
}

// EncodeSessionPermissionPolicy marshals normalized permission policy metadata.
func EncodeSessionPermissionPolicy(policy SessionPermissionPolicy) (string, error) {
	normalized := NormalizeSessionPermissionPolicy(policy)
	if err := validateSessionPermissionPolicy(normalized); err != nil {
		return "", err
	}
	data, err := marshalStoredPolicy(normalized)
	if err != nil {
		return "", fmt.Errorf("store: marshal session permission policy: %w", err)
	}
	return string(data), nil
}

// DecodeSessionPermissionPolicy unmarshals permission policy metadata from the global session catalog.
func DecodeSessionPermissionPolicy(raw string) (SessionPermissionPolicy, error) {
	policy, err := parseSessionPermissionPolicy(raw)
	if err != nil {
		return SessionPermissionPolicy{}, err
	}
	normalized := normalizeSessionPermissionPolicyInPlace(policy)
	if err := validateSessionPermissionPolicy(normalized); err != nil {
		return SessionPermissionPolicy{}, err
	}
	return normalized, nil
}

func parseSessionPermissionPolicy(raw string) (SessionPermissionPolicy, error) {
	var policy storedPolicy
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &policy); err != nil {
			return SessionPermissionPolicy{}, fmt.Errorf("store: parse session permission policy json: %w", err)
		}
	}
	policy.SessionPermissionPolicy.DelegationApprovals = policy.Approvals
	return policy.SessionPermissionPolicy, nil
}

// Only the catalog stores the remote approval ceiling.
type storedPolicy struct {
	SessionPermissionPolicy
	Approvals string `json:"delegation_approvals,omitempty"`
}

func marshalStoredPolicy(policy SessionPermissionPolicy) ([]byte, error) {
	return json.Marshal(storedPolicy{policy, policy.DelegationApprovals})
}
