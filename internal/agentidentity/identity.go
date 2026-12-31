// Package agentidentity resolves daemon-validated caller identity for
// agent-facing CLI and UDS operations.
package agentidentity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	// EnvSessionID is the daemon-issued session identifier visible inside agent sessions.
	EnvSessionID = "COMPOZY_SESSION_ID"
	// EnvAgent is the daemon-issued agent name visible inside agent sessions.
	EnvAgent = "COMPOZY_AGENT"

	// HeaderSessionID carries EnvSessionID over the local UDS HTTP transport.
	HeaderSessionID = "X-Compozy-Session-ID"
	// HeaderAgent carries EnvAgent over the local UDS HTTP transport.
	HeaderAgent = "X-Compozy-Agent"
	// HeaderShellSession tells the daemon that a command runs in the shell of a managed session. It is not an
	// identity: it only closes the tools and the approvals that are for a person, and lowers the permission
	// level of a tool call to the level of that session. It gives no right and changes no scope.
	HeaderShellSession = "X-Compozy-Shell-Session"
)

// ResolveOptions configures agent caller resolution.
type ResolveOptions struct {
	Credentials         Credentials
	Lookup              SessionLookup
	ExpectedWorkspaceID string
	ExpectedProfileID   string
	WorkspaceAccess     workspaceaccess.Policy
	OriginKind          actorpkg.OriginKind
	OriginRef           string
}

// Caller is a validated agent-session caller and its actor context.
type Caller struct {
	Credentials Credentials
	Session     *SessionSnapshot
	Actor       actorpkg.Context
}

// Resolve validates untrusted caller credentials against the daemon session lookup.
func Resolve(ctx context.Context, opts ResolveOptions) (Caller, error) {
	creds := normalizeCredentials(opts.Credentials)
	if err := validateResolveInputs(ctx, opts.Lookup, creds); err != nil {
		return Caller{}, err
	}
	snapshot, err := lookupSessionSnapshot(ctx, opts.Lookup, creds)
	if err != nil {
		return Caller{}, err
	}
	targetProfileID := strings.TrimSpace(opts.ExpectedProfileID)
	if targetProfileID == "" {
		targetProfileID = snapshot.ProfileID
	}
	expectedWorkspaceID := strings.TrimSpace(opts.ExpectedWorkspaceID)
	target := workspaceaccess.ScopeTarget(expectedWorkspaceID, targetProfileID)
	if (expectedWorkspaceID != "" || opts.ExpectedProfileID != "") &&
		target != workspaceaccess.ScopeTarget(snapshot.WorkspaceID, snapshot.ProfileID) {
		if err := ValidateWorkspaceAccess(ctx, opts.WorkspaceAccess, workspaceaccess.Request{
			Actor: workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   snapshot.ID,
				WorkspaceID: snapshot.WorkspaceID,
				AgentName:   snapshot.AgentName,
			},
			Target: target,
			Seam:   workspaceaccess.SeamIdentity,
		}); err != nil {
			return Caller{}, err
		}
	}
	actor, err := deriveActorContext(
		snapshot.ID,
		snapshot.WorkspaceID,
		snapshot.ProfileID,
		opts.OriginKind,
		opts.OriginRef,
	)
	if err != nil {
		return Caller{}, fmt.Errorf("agent identity: derive actor context: %w", err)
	}

	return Caller{
		Credentials: creds,
		Session:     &snapshot,
		Actor:       actor,
	}, nil
}

func validateResolveInputs(ctx context.Context, lookup SessionLookup, creds Credentials) error {
	if ctx == nil {
		return identityError(
			ErrIdentityLookupUnavailable,
			"identity_lookup_unavailable",
			"agent identity cannot be validated",
			"retry after the daemon is reachable",
		)
	}
	if creds.SessionID == "" {
		return identityError(
			ErrIdentityRequired,
			"identity_required",
			EnvSessionID+" is required for agent commands",
			"run this command from a CompozyOS-managed agent session",
		)
	}
	if creds.AgentName == "" {
		return identityError(
			ErrIdentityRequired,
			"identity_required",
			EnvAgent+" is required for agent commands",
			"run this command from a CompozyOS-managed agent session",
		)
	}
	if lookup == nil {
		return identityError(
			ErrIdentityLookupUnavailable,
			"identity_lookup_unavailable",
			"agent identity cannot be validated",
			"retry after the daemon is reachable",
		)
	}
	return nil
}

func lookupSessionSnapshot(ctx context.Context, lookup SessionLookup, creds Credentials) (SessionSnapshot, error) {
	snapshot, err := lookup(ctx, creds.SessionID)
	if err != nil {
		if !errors.Is(err, session.ErrSessionNotFound) {
			return SessionSnapshot{}, identityError(
				errors.Join(ErrIdentityLookupUnavailable, err),
				"identity_lookup_unavailable",
				"agent identity cannot be validated",
				"retry after the daemon is reachable",
			)
		}
		return SessionSnapshot{}, identityError(
			ErrIdentityStale,
			"identity_stale",
			"agent session identity is not known to the daemon",
			"start or resume the CompozyOS session, then retry",
		)
	}
	snapshot = normalizeSessionSnapshot(snapshot)
	if snapshot.ID == "" || snapshot.ProfileID == "" || snapshot.State != session.StateActive {
		return SessionSnapshot{}, identityError(
			ErrIdentityStale,
			"identity_stale",
			"agent session identity is not active",
			"start or resume the CompozyOS session, then retry",
		)
	}
	if snapshot.ID != creds.SessionID {
		return SessionSnapshot{}, identityError(
			ErrIdentityMismatch,
			"identity_mismatch",
			"agent session lookup returned a different session",
			"clear stale CompozyOS identity environment variables and retry",
		)
	}
	if snapshot.AgentName != creds.AgentName {
		return SessionSnapshot{}, identityError(
			ErrIdentityMismatch,
			"identity_mismatch",
			EnvAgent+" does not match the daemon session agent",
			"clear stale CompozyOS identity environment variables and retry",
		)
	}
	return snapshot, nil
}

// ResolveShell returns the active session that a shell marker names. The marker is not an identity: use the
// result to refuse or narrow a request, never to give a right.
func ResolveShell(ctx context.Context, lookup SessionLookup, marker string) (SessionSnapshot, error) {
	unavailable := identityError(
		ErrIdentityLookupUnavailable,
		"identity_lookup_unavailable",
		"the CompozyOS session of this shell cannot be validated",
		"retry after the daemon is reachable",
	)
	if ctx == nil || lookup == nil {
		return SessionSnapshot{}, unavailable
	}
	marker = strings.TrimSpace(marker)
	snapshot, err := lookup(ctx, marker)
	if err != nil && !errors.Is(err, session.ErrSessionNotFound) {
		return SessionSnapshot{}, errors.Join(unavailable, err)
	}
	snapshot = normalizeSessionSnapshot(snapshot)
	if err != nil || marker == "" || snapshot.ID != marker || snapshot.State != session.StateActive {
		// Keep session.ErrSessionNotFound in the chain. A caller can then tell a marker that names no session
		// from a session that has ended.
		cause := ErrIdentityStale
		if err != nil {
			cause = errors.Join(ErrIdentityStale, err)
		}
		return SessionSnapshot{}, identityError(
			cause,
			"identity_stale",
			"the CompozyOS session of this shell has ended",
			"to answer as the operator, open a new terminal, or clear "+EnvSessionID+" and "+EnvAgent+
				" in this one, and retry",
		)
	}
	return snapshot, nil
}

// ValidateWorkspaceAccess authorizes a canonical workspace request for a validated actor.
func ValidateWorkspaceAccess(
	ctx context.Context,
	policy workspaceaccess.Policy,
	req workspaceaccess.Request,
) error {
	denied := identityError(
		ErrIdentityUnauthorized,
		"identity_unauthorized",
		"agent session does not belong to the requested workspace",
		workspaceaccess.DenialHint,
	)
	if policy != nil {
		decision, err := policy.Authorize(ctx, req)
		if err != nil {
			return errors.Join(denied, err)
		}
		if decision.Allowed {
			return nil
		}
	}
	return denied
}

func deriveActorContext(
	sessionID string,
	workspaceID string,
	profileID string,
	originKind actorpkg.OriginKind,
	originRef string,
) (actorpkg.Context, error) {
	originKind = originKind.Normalize()
	if originKind == "" {
		originKind = actorpkg.OriginKindAgentSession
	}
	originRef = strings.TrimSpace(originRef)
	if originRef == "" {
		originRef = originRefForKind(originKind)
	}
	if workspaceID == "" {
		return actorpkg.DeriveUserSessionContextForOrigin(sessionID, profileID, originKind, originRef)
	}
	return actorpkg.DeriveAgentSessionContextForOrigin(sessionID, workspaceID, originKind, originRef)
}

func originRefForKind(kind actorpkg.OriginKind) string {
	switch kind.Normalize() {
	case actorpkg.OriginKindCLI:
		return "agent.cli"
	case actorpkg.OriginKindUDS:
		return "agent.uds"
	default:
		return "agent.session"
	}
}
