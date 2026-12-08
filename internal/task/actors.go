package task

import actorpkg "github.com/compozy/compozy/internal/actor"

// Phase 1-2 bridge: deleted with internal/task in Phase 3.

// FullAccessAuthority returns the v1 broad task-domain authority granted to
// authenticated first-class task surfaces after ingress-level authentication
// and capability checks succeed.
func FullAccessAuthority() Authority {
	return actorpkg.FullAccessAuthority()
}

// DeriveHumanActorContext derives one trusted local-human actor context for
// CLI, web, HTTP, or UDS task ingress.
func DeriveHumanActorContext(actorRef string, originKind OriginKind, originRef string) (ActorContext, error) {
	return actorpkg.DeriveHumanContext(actorRef, originKind, originRef)
}

// DeriveHumanActorContextForWorkspace derives a trusted local-human actor bound to an optional route workspace.
func DeriveHumanActorContextForWorkspace(
	actorRef string,
	workspaceID string,
	originKind OriginKind,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveHumanContextForWorkspace(actorRef, workspaceID, originKind, originRef)
}

// DeriveAgentSessionActorContext derives one trusted agent-session actor
// context. The session ref becomes both the immutable actor ref and origin ref.
func DeriveAgentSessionActorContext(sessionRef string, workspaceID string) (ActorContext, error) {
	return actorpkg.DeriveAgentSessionContext(sessionRef, workspaceID)
}

// DeriveAgentSessionActorContextForOrigin derives one trusted agent-session
// actor context for an authenticated agent ingress operation.
func DeriveAgentSessionActorContextForOrigin(
	sessionRef string,
	workspaceID string,
	originKind OriginKind,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveAgentSessionContextForOrigin(sessionRef, workspaceID, originKind, originRef)
}

// DeriveUserSessionActorContextForOrigin binds authenticated User work to its concrete profile.
func DeriveUserSessionActorContextForOrigin(
	sessionRef, profileID string,
	originKind OriginKind,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveUserSessionContextForOrigin(sessionRef, profileID, originKind, originRef)
}

// DeriveAutomationLinkedAgentSessionActorContext derives one trusted
// agent-session actor context for work created explicitly by an automation-
// launched session.
func DeriveAutomationLinkedAgentSessionActorContext(
	sessionRef string,
	workspaceID string,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveAutomationLinkedAgentSessionContext(sessionRef, workspaceID, originRef)
}

// DeriveAutomationLinkedUserSessionActorContext is the User-scope form of
// DeriveAutomationLinkedAgentSessionActorContext.
func DeriveAutomationLinkedUserSessionActorContext(
	sessionRef string,
	profileID string,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveAutomationLinkedUserSessionContext(sessionRef, profileID, originRef)
}

// DeriveAutomationActorContext derives one trusted automation actor context.
func DeriveAutomationActorContext(actorRef string, originRef string) (ActorContext, error) {
	return actorpkg.DeriveAutomationContext(actorRef, originRef)
}

// DeriveAutomationActorContextForWorkspace derives one trusted automation
// actor constrained to a registered workspace.
func DeriveAutomationActorContextForWorkspace(
	actorRef string,
	workspaceID string,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveAutomationContextForWorkspace(actorRef, workspaceID, originRef)
}

// DeriveExtensionActorContext derives one trusted extension actor context.
func DeriveExtensionActorContext(actorRef string, originRef string) (ActorContext, error) {
	return actorpkg.DeriveExtensionContext(actorRef, originRef)
}

// DeriveExtensionActorContextForWorkspace derives one trusted extension actor
// constrained to a registered workspace.
func DeriveExtensionActorContextForWorkspace(
	actorRef string,
	workspaceID string,
	originRef string,
) (ActorContext, error) {
	return actorpkg.DeriveExtensionContextForWorkspace(actorRef, workspaceID, originRef)
}

// DeriveDaemonActorContext derives one trusted daemon-owned actor context.
func DeriveDaemonActorContext(actorRef string, originRef string) (ActorContext, error) {
	return actorpkg.DeriveDaemonContext(actorRef, originRef)
}
