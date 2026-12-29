package store

import (
	"encoding/json"
	"slices"
)

// FrozenPermissionPolicy shares canonical atoms between immutable session snapshots.
type FrozenPermissionPolicy struct {
	policy  SessionPermissionPolicy
	encoded string
	err     error
}

var _ json.Marshaler = (*FrozenPermissionPolicy)(nil)

var emptyPermissionPolicy = FreezePermissionPolicy(SessionPermissionPolicy{})

// FreezePermissionPolicy detaches all lists from the caller, including the ancestor ceiling.
func FreezePermissionPolicy(policy SessionPermissionPolicy) *FrozenPermissionPolicy {
	return freezeCanonicalPolicy(NormalizeSessionPermissionPolicy(policy))
}

func freezeCanonicalPolicy(policy SessionPermissionPolicy) *FrozenPermissionPolicy {
	encoded, err := json.Marshal(policy)
	return &FrozenPermissionPolicy{policy: policy, encoded: string(encoded), err: err}
}

func (p *FrozenPermissionPolicy) canonical() *FrozenPermissionPolicy {
	if p == nil || (p.encoded == "" && p.err == nil) {
		return emptyPermissionPolicy
	}
	return p
}

// Thaw returns independent lists that the caller can change.
func (p *FrozenPermissionPolicy) Thaw() SessionPermissionPolicy {
	policy := p.canonical().policy
	policy.Tools = slices.Clone(policy.Tools)
	policy.Skills = slices.Clone(policy.Skills)
	policy.MCPServers = slices.Clone(policy.MCPServers)
	policy.WorkspacePaths = slices.Clone(policy.WorkspacePaths)
	if policy.AncestorMCPCeiling != nil {
		policy.AncestorMCPCeiling = new(slices.Clone(*policy.AncestorMCPCeiling))
	}
	return policy
}

// ToolCount reports the number of stored tool IDs without copying the policy.
func (p *FrozenPermissionPolicy) ToolCount() int {
	return len(p.canonical().policy.Tools)
}

// WithIntent fills missing modes for sessions that predate explicit intent.
func (p *FrozenPermissionPolicy) WithIntent(kind LineageKind, sessionType string) *FrozenPermissionPolicy {
	p = p.canonical()
	if p.policy.ToolsMode != "" && p.policy.MCPServersMode != "" {
		return p
	}
	return freezeCanonicalPolicy(withPermissionIntent(p.policy, kind, sessionType))
}

func (p *FrozenPermissionPolicy) MarshalJSON() ([]byte, error) {
	p = p.canonical()
	return []byte(p.encoded), p.err
}

// Encoded returns the persisted JSON after lineage validation.
func (p *FrozenPermissionPolicy) Encoded() (string, error) {
	p = p.canonical()
	return p.encoded, p.err
}

type lineageJSON SessionLineage

var _ json.Unmarshaler = (*SessionLineage)(nil)
var _ json.Marshaler = SessionLineage{}

// MarshalJSON preserves the original zero-value policy object on unnormalized lineage.
func (l SessionLineage) MarshalJSON() ([]byte, error) {
	if l.PermissionPolicy == nil {
		l.PermissionPolicy = freezeCanonicalPolicy(SessionPermissionPolicy{})
	}
	return json.Marshal(lineageJSON(l))
}

// UnmarshalJSON replaces the policy without writing through a shared pointer.
func (l *SessionLineage) UnmarshalJSON(raw []byte) error {
	var decoded struct {
		lineageJSON
		Policy SessionPermissionPolicy `json:"permission_policy"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	*l = SessionLineage(decoded.lineageJSON)
	l.PermissionPolicy = freezeCanonicalPolicy(normalizeSessionPermissionPolicyInPlace(decoded.Policy))
	return nil
}
