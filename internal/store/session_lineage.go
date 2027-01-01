package store

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	SpawnRoleAutoTitle    = "auto-title"
	SpawnRoleActionReview = "action-review"
	SpawnRoleBackground   = "background"
)

func InternalSpawnRoles() []string {
	return []string{SpawnRoleAutoTitle, SpawnRoleActionReview, SpawnRoleBackground}
}

func IsInternalSpawnRole(role string) bool {
	return slices.Contains(InternalSpawnRoles(), strings.ToLower(strings.TrimSpace(role)))
}

// LineageKind is the typed relation between a session and its parent.
type LineageKind string

const (
	// LineageKindRoot marks a session without a relation kind (root sessions).
	LineageKindRoot LineageKind = ""
	// LineageKindProvenance marks a user session created with an explicit parent.
	LineageKindProvenance LineageKind = "provenance"
	// LineageKindSpawn marks a governed spawned or spawn-role session.
	LineageKindSpawn LineageKind = "spawn"
	// LineageKindContinue marks a session continued from another session.
	LineageKindContinue LineageKind = "continue"
	// LineageKindFork marks a session forked from another session.
	LineageKindFork LineageKind = "fork"
	// LineageKindRecovery marks a parented session created to recover the parent.
	LineageKindRecovery LineageKind = "recovery"
	LineageKindSide     LineageKind = "side"
	LineageKindMove     LineageKind = "move"
)

// LineageKindValues returns every persisted lineage kind in canonical order.
func LineageKindValues() []string {
	return []string{
		string(LineageKindRoot),
		string(LineageKindProvenance),
		string(LineageKindSpawn),
		string(LineageKindContinue),
		string(LineageKindFork),
		string(LineageKindRecovery),
		string(LineageKindSide),
		string(LineageKindMove),
	}
}

// Valid reports whether kind is one of the persisted lineage kinds.
func (k LineageKind) Valid() bool {
	switch k {
	case LineageKindRoot, LineageKindProvenance, LineageKindSpawn,
		LineageKindContinue, LineageKindFork, LineageKindRecovery, LineageKindSide, LineageKindMove:
		return true
	default:
		return false
	}
}

// Derived reports whether kind is written by the continue/fork derive path.
func (k LineageKind) Derived() bool {
	return k == LineageKindContinue || k == LineageKindFork
}

func (k LineageKind) Derivation() bool {
	return k.Derived() || k == LineageKindSide
}

// HierarchyParentSessionID returns the parent a session nests under, or "" for a root
// session and for a continued or forked one: continue and fork name their source as
// provenance only, so a user-derived session is a new top-level session.
func HierarchyParentSessionID(lineage *SessionLineage) string {
	if lineage == nil || LineageKind(strings.TrimSpace(string(lineage.Kind))).Derived() {
		return ""
	}
	return strings.TrimSpace(lineage.ParentSessionID)
}

// SessionLineage is the persisted parent/root metadata used for safe spawned sessions.
type SessionLineage struct {
	EffectiveMCPServers []string                `json:"-"`
	ParentSessionID     string                  `json:"parent_session_id,omitempty"`
	RootSessionID       string                  `json:"root_session_id,omitempty"`
	SpawnDepth          int                     `json:"spawn_depth"`
	SpawnRole           string                  `json:"spawn_role,omitempty"`
	Kind                LineageKind             `json:"kind,omitempty"`
	OriginMessageID     string                  `json:"origin_message_id,omitempty"`
	OriginAgentName     string                  `json:"origin_agent_name,omitempty"`
	OriginInvocationID  string                  `json:"origin_invocation_id,omitempty"`
	TTLExpiresAt        *time.Time              `json:"ttl_expires_at,omitempty"`
	AutoStopOnParent    bool                    `json:"auto_stop_on_parent"`
	NotifyCreator       bool                    `json:"notify_creator"`
	SpawnBudget         SessionSpawnBudget      `json:"spawn_budget"`
	PermissionPolicy    *FrozenPermissionPolicy `json:"permission_policy"`
}

// CloneSessionLineage shares the frozen policy and copies all mutable metadata.
func CloneSessionLineage(lineage *SessionLineage) *SessionLineage {
	if lineage == nil {
		return nil
	}
	cloned := *lineage
	cloned.EffectiveMCPServers = slices.Clone(lineage.EffectiveMCPServers)
	if lineage.TTLExpiresAt != nil {
		cloned.TTLExpiresAt = new(lineage.TTLExpiresAt.UTC())
	}
	cloned.PermissionPolicy = lineage.PermissionPolicy.canonical()
	return &cloned
}

// NormalizeSessionLineage returns lineage with trimmed identifiers and a root
// record for first-class manual sessions when no lineage was supplied.
func NormalizeSessionLineage(sessionID string, lineage *SessionLineage) *SessionLineage {
	normalized := SessionLineage{}
	if lineage != nil {
		normalized = *lineage
	}
	normalized.ParentSessionID = strings.TrimSpace(normalized.ParentSessionID)
	normalized.RootSessionID = strings.TrimSpace(normalized.RootSessionID)
	normalized.SpawnRole = strings.TrimSpace(normalized.SpawnRole)
	normalized.Kind = LineageKind(strings.TrimSpace(string(normalized.Kind)))
	normalized.OriginMessageID = strings.TrimSpace(normalized.OriginMessageID)
	normalized.OriginAgentName = strings.TrimSpace(normalized.OriginAgentName)
	normalized.OriginInvocationID = strings.TrimSpace(normalized.OriginInvocationID)
	if normalized.TTLExpiresAt != nil {
		normalized.TTLExpiresAt = new(normalized.TTLExpiresAt.UTC())
	}
	normalized.PermissionPolicy = normalized.PermissionPolicy.canonical()

	if normalized.ParentSessionID == "" && normalized.RootSessionID == "" {
		normalized.RootSessionID = strings.TrimSpace(sessionID)
	}
	return &normalized
}

// DecodeCatalogSessionLineage validates persisted lineage and resolves permission intent for older rows.
func DecodeCatalogSessionLineage(
	sessionID, sessionType string, lineage SessionLineage, encodedPolicy string,
) (*SessionLineage, error) {
	policy, err := decodeCatalogPermissionPolicy(encodedPolicy, lineage.Kind, sessionType)
	if err != nil {
		return nil, err
	}
	lineage.PermissionPolicy = policy
	normalized := normalizeDecodedSessionLineage(sessionID, lineage)
	if err := validateNormalizedSessionLineage(sessionID, normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

func normalizeDecodedSessionLineage(sessionID string, normalized SessionLineage) *SessionLineage {
	normalized.ParentSessionID = strings.TrimSpace(normalized.ParentSessionID)
	normalized.RootSessionID = strings.TrimSpace(normalized.RootSessionID)
	normalized.SpawnRole = strings.TrimSpace(normalized.SpawnRole)
	normalized.Kind = LineageKind(strings.TrimSpace(string(normalized.Kind)))
	normalized.OriginMessageID = strings.TrimSpace(normalized.OriginMessageID)
	normalized.OriginAgentName = strings.TrimSpace(normalized.OriginAgentName)
	if normalized.TTLExpiresAt != nil {
		utc := normalized.TTLExpiresAt.UTC()
		normalized.TTLExpiresAt = &utc
	}

	if normalized.ParentSessionID == "" && normalized.RootSessionID == "" {
		normalized.RootSessionID = strings.TrimSpace(sessionID)
	}
	return &normalized
}

// ValidateSessionLineage ensures lineage is structurally usable by spawn policy enforcement.
func ValidateSessionLineage(sessionID string, lineage *SessionLineage) error {
	if lineage == nil {
		return nil
	}
	return validateNormalizedSessionLineage(sessionID, NormalizeSessionLineage(sessionID, lineage))
}

// A peer journal owns this local root. The depth includes the governed ancestors on the source.
func (l *SessionLineage) RemoteSubagentRoot(id string) bool {
	return l != nil && id != "" && l.RootSessionID == id && l.ParentSessionID == "" && l.Kind == LineageKindSpawn &&
		l.SpawnRole == SubagentSpawnRole && !l.AutoStopOnParent && l.SpawnDepth > 0
}

func validateNormalizedSessionLineage(sessionID string, normalized *SessionLineage) error {
	if normalized.SpawnDepth < 0 {
		return fmt.Errorf("store: session lineage spawn depth cannot be negative")
	}
	if err := validateSessionSpawnBudget(normalized.SpawnBudget); err != nil {
		return err
	}
	if err := validateSessionPermissionPolicy(normalized.PermissionPolicy.canonical().policy); err != nil {
		return err
	}

	sessionID = strings.TrimSpace(sessionID)
	switch {
	case normalized.ParentSessionID == "":
		if normalized.SpawnDepth != 0 && !normalized.RemoteSubagentRoot(sessionID) {
			return fmt.Errorf("store: root session lineage depth must be 0")
		}
		if normalized.RootSessionID != "" && sessionID != "" && normalized.RootSessionID != sessionID {
			return fmt.Errorf("store: root session lineage root must match session id")
		}
		if normalized.AutoStopOnParent {
			return fmt.Errorf("store: root session lineage cannot auto-stop on parent")
		}
	case normalized.RootSessionID == "":
		return fmt.Errorf("store: child session lineage root session id is required")
	case normalized.SpawnDepth == 0:
		return fmt.Errorf("store: child session lineage depth must be greater than 0")
	case normalized.ParentSessionID == sessionID:
		return fmt.Errorf("store: child session lineage parent cannot be the session itself")
	case normalized.RootSessionID == sessionID:
		return fmt.Errorf("store: child session lineage root cannot be the session itself")
	}
	return validateSessionLineageKind(normalized)
}

// ValidateSessionLineageForType checks the lineage kind against the owning session type.
func ValidateSessionLineageForType(sessionType string, lineage *SessionLineage) error {
	if lineage == nil {
		return nil
	}
	kind := LineageKind(strings.TrimSpace(string(lineage.Kind)))
	if kind == LineageKindSide && NormalizeSessionType(sessionType) != "user" {
		return fmt.Errorf("store: side lineage requires a user session")
	}
	if NormalizeSessionType(sessionType) == sessionTypeSpawned && kind != LineageKindSpawn {
		return fmt.Errorf("store: spawned session lineage kind must be %q, got %q", LineageKindSpawn, kind)
	}
	return nil
}

func validateSessionLineageKind(lineage *SessionLineage) error {
	if !lineage.Kind.Valid() {
		return fmt.Errorf("store: unsupported session lineage kind %q", lineage.Kind)
	}
	hasParent := lineage.ParentSessionID != ""
	switch lineage.Kind {
	case LineageKindMove:
		if hasParent {
			return fmt.Errorf("store: moved session lineage cannot have a local parent")
		}
	case LineageKindRoot:
		if hasParent {
			return fmt.Errorf("store: parented session lineage requires a kind")
		}
	case LineageKindProvenance, LineageKindRecovery:
		if !hasParent {
			return fmt.Errorf("store: %s session lineage requires a parent session id", lineage.Kind)
		}
	case LineageKindContinue, LineageKindFork, LineageKindSide:
		if !hasParent {
			return fmt.Errorf("store: %s session lineage requires a parent session id", lineage.Kind)
		}
		if lineage.OriginAgentName == "" {
			return fmt.Errorf("store: %s session lineage requires an origin agent name", lineage.Kind)
		}
	case LineageKindSpawn:
	}
	if lineage.OriginMessageID != "" && lineage.Kind != LineageKindFork {
		return fmt.Errorf("store: only fork session lineage may carry an origin message id")
	}
	if lineage.OriginAgentName != "" && !lineage.Kind.Derivation() {
		return fmt.Errorf("store: only continue or fork session lineage may carry an origin agent name")
	}
	return nil
}

// UpgradeSessionLineageKind fills Kind for lineage written before kinds existed, by
// the same rule as the catalog backfill: spawn when the session type is spawned or a
// spawn role is set; provenance when only a parent is set; root otherwise. It is
// idempotent, preserves every other field, and reports whether it changed anything.
func UpgradeSessionLineageKind(sessionType string, lineage *SessionLineage) bool {
	if lineage == nil || strings.TrimSpace(string(lineage.Kind)) != "" {
		return false
	}
	switch {
	case NormalizeSessionType(sessionType) == sessionTypeSpawned || strings.TrimSpace(lineage.SpawnRole) != "":
		lineage.Kind = LineageKindSpawn
	case strings.TrimSpace(lineage.ParentSessionID) != "":
		lineage.Kind = LineageKindProvenance
	default:
		return false
	}
	return true
}
