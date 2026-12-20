package session

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// minSpawnedGovernedDepth is the shallowest governed depth a spawned session can have.
const minSpawnedGovernedDepth = 1

// WithSpawnMaxChildren sets the live governed-child cap of sessions whose stored spawn
// budget leaves max_children unset (session.spawn.max_children). A non-positive value
// selects store.DefaultSpawnMaxChildren. Spawned children store the resolved cap, so a
// changed value applies to sessions without a stored cap only.
func WithSpawnMaxChildren(maxChildren int) Option {
	return func(manager *Manager) {
		manager.spawnMaxChildren = maxChildren
	}
}

// effectiveSpawnBudget resolves unset caps with the configured defaults.
func (m *Manager) effectiveSpawnBudget(budget store.SessionSpawnBudget) store.SessionSpawnBudget {
	return store.EffectiveSessionSpawnBudget(budget, m.spawnMaxChildren)
}

// ChildSpawnAllowance is the spawn budget a session holds for its own governed children.
type ChildSpawnAllowance struct {
	// Budget is the effective budget the spawn engine enforces for this session's children.
	Budget store.SessionSpawnBudget
	// GovernedDepth counts only spawned-type ancestors, unlike the display lineage depth.
	GovernedDepth int
	// Allowed reports whether the session's depth still admits a governed child.
	Allowed bool
	// BlockedReason explains a false Allowed in agent-readable terms.
	BlockedReason string
}

// ChildSpawnAllowance resolves a session's child-spawn allowance with the same
// ancestor walk the spawn engine uses. The session itself need not be registered yet;
// only its spawned-type ancestors are looked up.
func (m *Manager) ChildSpawnAllowance(ctx context.Context, info *Info) (ChildSpawnAllowance, error) {
	governance, err := m.spawnGovernanceForParent(ctx, info)
	if err != nil {
		return ChildSpawnAllowance{}, err
	}
	budget := m.effectiveSpawnBudget(LineageSpawnBudget(info.Lineage))
	return childSpawnAllowance(info.ID, budget, governance.depth), nil
}

// ChildSpawnAllowanceFor is the lookup-free allowance. User, coordinator, and
// provenance-linked sessions sit at governed depth 0, so their result is exact. A
// spawned session's depth needs the ancestor walk; without it the session is reported
// at the shallowest spawned depth and never as eligible, since a deeper actual depth
// could exceed the cap. defaultMaxChildren is the configured cap for an unset
// max_children; a non-positive value selects store.DefaultSpawnMaxChildren.
func ChildSpawnAllowanceFor(
	sessionType Type,
	budget store.SessionSpawnBudget,
	defaultMaxChildren int,
) ChildSpawnAllowance {
	effective := store.EffectiveSessionSpawnBudget(budget, defaultMaxChildren)
	if normalizeSessionType(sessionType) != SessionTypeSpawned {
		return childSpawnAllowance("", effective, 0)
	}
	allowance := childSpawnAllowance("", effective, minSpawnedGovernedDepth)
	if allowance.Allowed {
		allowance.Allowed = false
		allowance.BlockedReason = fmt.Sprintf(
			"%s: governed depth could not be resolved for this spawned session; "+
				"compozy__session_spawn reports the authoritative refusal, and compozy__subagent_delegate has no depth cap.",
			SpawnLimitMaxDepth,
		)
	}
	return allowance
}

// childSpawnAllowance evaluates an already effective budget at the governed depth.
func childSpawnAllowance(sessionID string, budget store.SessionSpawnBudget, depth int) ChildSpawnAllowance {
	allowance := ChildSpawnAllowance{
		Budget:        budget,
		GovernedDepth: depth,
		Allowed:       true,
	}
	if childDepth := depth + 1; childDepth > allowance.Budget.MaxDepth {
		refusal := &SpawnDepthError{Parent: sessionID, ChildDepth: childDepth, Max: allowance.Budget.MaxDepth}
		allowance.Allowed = false
		allowance.BlockedReason = fmt.Sprintf("%s: %s", SpawnLimitMaxDepth, refusal.Recovery())
	}
	return allowance
}
