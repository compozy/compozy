package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"

	speedpkg "github.com/compozy/compozy/internal/speed"
)

const SessionCreationProfileVersion = 6

// UserSessionCreationProfileVersion binds new User sessions to @user and a profile.
const UserSessionCreationProfileVersion = 7

// SessionCreationProfile is the immutable, secret-free runtime policy used to
// create or reseed a session. New fields require a profile version bump.
type SessionCreationProfile struct {
	Version         int                         `json:"version"`
	AgentName       string                      `json:"agent_name"`
	Provider        string                      `json:"provider"`
	Model           string                      `json:"model,omitempty"`
	ReasoningEffort string                      `json:"reasoning_effort,omitempty"`
	Speed           speedpkg.Speed              `json:"speed"`
	ACPOptions      []SessionACPOptionSelection `json:"acp_options,omitempty"`
	ProfileID       string                      `json:"profile_id"`
	WorkspaceID     string                      `json:"workspace_id"`
	CWD             string                      `json:"cwd"`
	WorktreeRef     string                      `json:"worktree_ref,omitempty"`

	Permissions     string   `json:"permissions"`
	AllowedTools    []string `json:"allowed_tools,omitempty"`
	AgentTools      []string `json:"agent_tools,omitempty"`
	AgentToolsets   []string `json:"agent_toolsets,omitempty"`
	DeniedTools     []string `json:"denied_tools,omitempty"`
	RuntimeMode     string   `json:"runtime_mode,omitempty"`
	PromptOverlay   string   `json:"prompt_overlay,omitempty"`
	ContractOverlay string   `json:"contract_overlay,omitempty"`

	legacySandboxMode string
	legacySandboxRef  string
}

// SessionCreationOptions are deterministic per-session options excluded from
// the stable policy digest but included in the creation digest.
type SessionCreationOptions struct {
	SessionID string `json:"session_id"`
	Name      string `json:"name,omitempty"`

	SessionType string `json:"session_type"`

	legacyNetworkOwnerKey      string
	legacyNetworkParticipation json.RawMessage
}

// NormalizeSessionCreationProfile produces the only canonical digest input.
func NormalizeSessionCreationProfile(profile SessionCreationProfile) SessionCreationProfile {
	return normalizeSessionCreationProfile(profile, true)
}

func normalizeSessionCreationProfile(profile SessionCreationProfile, cloneSlices bool) SessionCreationProfile {
	profile.AgentName = strings.TrimSpace(profile.AgentName)
	profile.Provider = strings.TrimSpace(profile.Provider)
	profile.Model = strings.TrimSpace(profile.Model)
	profile.ReasoningEffort = strings.TrimSpace(profile.ReasoningEffort)
	profile.Speed = speedpkg.Speed(strings.TrimSpace(string(profile.Speed)))
	if profile.Speed == "" {
		profile.Speed = speedpkg.SpeedNormal
	}
	profile.ACPOptions = NormalizeSessionACPOptionSelections(profile.ACPOptions)
	profile.ProfileID = strings.TrimSpace(profile.ProfileID)
	profile.WorkspaceID = strings.TrimSpace(profile.WorkspaceID)
	profile.CWD = strings.TrimSpace(profile.CWD)
	profile.WorktreeRef = strings.TrimSpace(profile.WorktreeRef)
	profile.legacySandboxMode = strings.ToLower(strings.TrimSpace(profile.legacySandboxMode))
	profile.legacySandboxRef = strings.TrimSpace(profile.legacySandboxRef)
	profile.Permissions = strings.TrimSpace(profile.Permissions)
	profile.RuntimeMode = strings.ToLower(strings.TrimSpace(profile.RuntimeMode))
	profile.PromptOverlay = strings.TrimSpace(profile.PromptOverlay)
	profile.ContractOverlay = strings.TrimSpace(profile.ContractOverlay)
	profile.AllowedTools = normalizeCreationProfileStrings(profile.AllowedTools, cloneSlices)
	profile.AgentTools = normalizeCreationProfileStrings(profile.AgentTools, cloneSlices)
	profile.AgentToolsets = normalizeCreationProfileStrings(profile.AgentToolsets, cloneSlices)
	profile.DeniedTools = normalizeCreationProfileStrings(profile.DeniedTools, cloneSlices)
	return profile
}

// Validate enforces the complete immutable profile contract.
func (p SessionCreationProfile) Validate() error {
	return normalizeSessionCreationProfile(p, false).validateNormalized()
}

func (p SessionCreationProfile) validateNormalized() error {
	if p.Version < 3 || p.Version > UserSessionCreationProfileVersion {
		return fmt.Errorf("store: unsupported session creation profile version %d", p.Version)
	}
	if p.Version == UserSessionCreationProfileVersion &&
		(p.WorkspaceID != workspaceaccess.UserSelector || p.WorktreeRef != "") {
		return fmt.Errorf("store: User creation profile requires @user without a worktree")
	}
	if p.Version < SessionCreationProfileVersion {
		if err := p.validateLegacyWitness(); err != nil {
			return err
		}
	}
	if _, err := speedpkg.Parse(string(p.Speed)); err != nil {
		return fmt.Errorf("store: session creation profile: %w", err)
	}
	if err := ValidateSessionACPOptionSelections(p.ACPOptions); err != nil {
		return fmt.Errorf("store: session creation profile ACP options: %w", err)
	}
	if p.AgentName == "" {
		return fmt.Errorf("store: session creation profile agent_name is required")
	}
	if p.Provider == "" {
		return fmt.Errorf("store: session creation profile provider is required")
	}
	if p.CWD == "" {
		return fmt.Errorf("store: session creation profile cwd is required")
	}
	if (p.Version >= 4 || p.WorkspaceID == "") && p.ProfileID == "" {
		return fmt.Errorf("store: session creation profile profile_id is required")
	}
	return nil
}

// CanonicalJSON returns the stable serialized profile used by persistence and hashing.
func (p SessionCreationProfile) CanonicalJSON() ([]byte, error) {
	normalized := normalizeSessionCreationProfile(p, false)
	if err := normalized.validateNormalized(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("store: marshal session creation profile: %w", err)
	}
	return payload, nil
}

// Ref returns the content-addressed immutable profile reference.
func (p SessionCreationProfile) Ref() (string, error) {
	payload, err := p.CanonicalJSON()
	if err != nil {
		return "", err
	}
	return profileRefFromCanonical(payload), nil
}

// PolicySpecDigest hashes stable effective policy/profile/contract inputs.
func (p SessionCreationProfile) PolicySpecDigest() (string, error) {
	payload, err := p.CanonicalJSON()
	if err != nil {
		return "", err
	}
	return policySpecDigestFromCanonical(payload), nil
}

// CreationDigest binds a stable policy to one preallocated session identity.
func (p SessionCreationProfile) CreationDigest(opts SessionCreationOptions) (string, error) {
	policyDigest, err := p.PolicySpecDigest()
	if err != nil {
		return "", err
	}
	return creationDigestFromPolicy(p.Version, policyDigest, opts)
}

func profileRefFromCanonical(payload []byte) string {
	return "profile:sha256:" + sha256Hex(payload)
}

func policySpecDigestFromCanonical(payload []byte) string {
	hasher := sha256.New()
	_, _ = hasher.Write([]byte("compozy-session-policy-v1\x00"))
	_, _ = hasher.Write(payload)
	var sum [sha256.Size]byte
	return "policy:sha256:" + hex.EncodeToString(hasher.Sum(sum[:0]))
}

func creationDigestFromPolicy(profileVersion int, policyDigest string, opts SessionCreationOptions) (string, error) {
	opts.SessionID = strings.TrimSpace(opts.SessionID)
	opts.Name = strings.TrimSpace(opts.Name)
	opts.SessionType = strings.TrimSpace(opts.SessionType)
	if opts.SessionID == "" || opts.SessionType == "" {
		return "", fmt.Errorf("store: session creation digest requires session_id and session_type")
	}
	if profileVersion < SessionCreationProfileVersion {
		opts.legacyNetworkOwnerKey = strings.TrimSpace(opts.legacyNetworkOwnerKey)
		if opts.legacyNetworkOwnerKey == "" || len(opts.legacyNetworkParticipation) == 0 {
			return "", fmt.Errorf("store: legacy session creation options require the retained network witness")
		}
	}
	creationJSON, err := json.Marshal(opts)
	if err != nil {
		return "", fmt.Errorf("store: marshal session creation options: %w", err)
	}
	hasher := sha256.New()
	_, _ = hasher.Write([]byte(policyDigest))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write(creationJSON)
	var sum [sha256.Size]byte
	return "creation:sha256:" + hex.EncodeToString(hasher.Sum(sum[:0])), nil
}

// SessionCreationIdentityStore persists the immutable per-session witness.
type SessionCreationIdentityStore interface {
	RegisterSessionWithCreationIdentity(
		context.Context,
		*SessionInfo,
		SessionCreationIdentity,
	) (SessionCreationRegistration, error)
	GetSessionCreationIdentity(context.Context, string) (SessionCreationIdentity, error)
}

// SessionCreationProfileStore persists and loads content-addressed profiles.
type SessionCreationProfileStore interface {
	PutSessionCreationProfile(context.Context, SessionCreationProfile) (string, error)
	GetSessionCreationProfile(context.Context, string) (SessionCreationProfile, error)
}

// SessionCreationStore is the complete durable idempotent-creation catalog.
type SessionCreationStore interface {
	SessionCreationIdentityStore
	SessionCreationProfileStore
}

func normalizeCreationProfileStrings(values []string, clone bool) []string {
	if len(values) == 0 {
		return nil
	}
	if isCanonicalCreationProfileStrings(values) {
		if clone {
			return slices.Clone(values)
		}
		return values
	}
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	slices.Sort(normalized)
	return normalized
}

func isCanonicalCreationProfileStrings(values []string) bool {
	for i, value := range values {
		if value == "" || strings.TrimSpace(value) != value {
			return false
		}
		if i > 0 && values[i-1] >= value {
			return false
		}
	}
	return true
}

func sha256Hex(payload []byte) string {
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}
