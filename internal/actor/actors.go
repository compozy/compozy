package actor

import (
	"fmt"
	"strings"
)

// FullAccessAuthority returns the v1 broad domain authority granted to
// authenticated first-class surfaces after ingress-level authentication
// and capability checks succeed.
func FullAccessAuthority() Authority {
	return Authority{
		Read:            true,
		Write:           true,
		CreateGlobal:    true,
		CreateWorkspace: true,
	}
}

// DeriveHumanContext derives one trusted local-human actor context for
// CLI, web, HTTP, or UDS ingress.
func DeriveHumanContext(actorRef string, originKind OriginKind, originRef string) (Context, error) {
	return DeriveHumanContextForWorkspace(actorRef, "", originKind, originRef)
}

// DeriveHumanContextForWorkspace derives a trusted local-human actor bound to an optional route workspace.
func DeriveHumanContextForWorkspace(
	actorRef string,
	workspaceID string,
	originKind OriginKind,
	originRef string,
) (Context, error) {
	switch originKind.Normalize() {
	case OriginKindCLI, OriginKindWeb, OriginKindUDS, OriginKindHTTP:
	default:
		return Context{}, fmt.Errorf(
			"%w: human ingress requires cli, web, uds, or http origin, got %q",
			ErrValidation,
			originKind,
		)
	}
	return deriveContext(
		KindHuman,
		actorRef,
		originKind,
		originRef,
		CallerScope{WorkspaceID: strings.TrimSpace(workspaceID), Operator: true},
	)
}

// DeriveAgentSessionContext derives one trusted agent-session actor
// context. The session ref becomes both the immutable actor ref and origin ref.
func DeriveAgentSessionContext(sessionRef string, workspaceID string) (Context, error) {
	return deriveContext(
		KindAgentSession,
		sessionRef,
		OriginKindAgentSession,
		sessionRef,
		agentCallerScope(sessionRef, workspaceID),
	)
}

// DeriveAgentSessionContextForOrigin derives one trusted agent-session
// actor context for an authenticated agent ingress operation.
func DeriveAgentSessionContextForOrigin(
	sessionRef string,
	workspaceID string,
	originKind OriginKind,
	originRef string,
) (Context, error) {
	return deriveAgentSessionActorForOrigin(
		sessionRef,
		originKind,
		originRef,
		agentCallerScope(sessionRef, workspaceID),
	)
}

// DeriveUserSessionContextForOrigin binds authenticated User work to its concrete profile.
func DeriveUserSessionContextForOrigin(
	sessionRef, profileID string,
	originKind OriginKind,
	originRef string,
) (Context, error) {
	if strings.TrimSpace(profileID) == "" {
		return Context{}, fmt.Errorf("%w: User actor profile is required", ErrValidation)
	}
	actor, err := deriveAgentSessionActorForOrigin(sessionRef, originKind, originRef, CallerScope{
		SessionID: strings.TrimSpace(sessionRef), UserProfileID: strings.TrimSpace(profileID),
	})
	if err != nil {
		return Context{}, err
	}
	actor.ReadScope = ReadScope{ProfileID: strings.TrimSpace(profileID)}
	return actor, nil
}

func deriveAgentSessionActorForOrigin(
	sessionRef string,
	originKind OriginKind,
	originRef string,
	scope CallerScope,
) (Context, error) {
	switch originKind.Normalize() {
	case OriginKindCLI, OriginKindUDS, OriginKindHTTP, OriginKindAgentSession:
	default:
		return Context{}, fmt.Errorf(
			"%w: agent-session ingress requires cli, uds, http, or agent_session origin, got %q",
			ErrValidation,
			originKind,
		)
	}
	if originRef == "" {
		originRef = sessionRef
	}
	return deriveContext(
		KindAgentSession,
		sessionRef,
		originKind,
		originRef,
		scope,
	)
}

// DeriveAutomationLinkedAgentSessionContext derives one trusted
// agent-session actor context for work created explicitly by an automation-
// launched session. The session remains the immutable actor while the origin is
// anchored to the automation activation that launched it.
func DeriveAutomationLinkedAgentSessionContext(
	sessionRef string,
	workspaceID string,
	originRef string,
) (Context, error) {
	if originRef == "" {
		originRef = sessionRef
	}
	return deriveContext(
		KindAgentSession,
		sessionRef,
		OriginKindAutomation,
		originRef,
		agentCallerScope(sessionRef, workspaceID),
	)
}

// DeriveAutomationLinkedUserSessionContext is the User-scope form of
// DeriveAutomationLinkedAgentSessionContext: the automation-launched session runs without a
// workspace, so it is bound to its concrete profile instead.
func DeriveAutomationLinkedUserSessionContext(
	sessionRef string,
	profileID string,
	originRef string,
) (Context, error) {
	if strings.TrimSpace(profileID) == "" {
		return Context{}, fmt.Errorf("%w: User actor profile is required", ErrValidation)
	}
	if originRef == "" {
		originRef = sessionRef
	}
	actor, err := deriveContext(
		KindAgentSession,
		sessionRef,
		OriginKindAutomation,
		originRef,
		CallerScope{SessionID: strings.TrimSpace(sessionRef), UserProfileID: strings.TrimSpace(profileID)},
	)
	if err != nil {
		return Context{}, err
	}
	actor.ReadScope = ReadScope{ProfileID: strings.TrimSpace(profileID)}
	return actor, nil
}

// DeriveAutomationContext derives one trusted automation actor context.
// If originRef is empty, the actor ref is reused as the durable origin ref.
func DeriveAutomationContext(actorRef string, originRef string) (Context, error) {
	return DeriveAutomationContextForWorkspace(actorRef, "", originRef)
}

// DeriveAutomationContextForWorkspace derives one trusted automation
// actor constrained to a registered workspace.
func DeriveAutomationContextForWorkspace(
	actorRef string,
	workspaceID string,
	originRef string,
) (Context, error) {
	if originRef == "" {
		originRef = actorRef
	}
	return deriveContext(
		KindAutomation,
		actorRef,
		OriginKindAutomation,
		originRef,
		CallerScope{WorkspaceID: strings.TrimSpace(workspaceID)},
	)
}

// DeriveExtensionContext derives one trusted extension actor context. If
// originRef is empty, the actor ref is reused as the durable origin ref.
func DeriveExtensionContext(actorRef string, originRef string) (Context, error) {
	return DeriveExtensionContextForWorkspace(actorRef, "", originRef)
}

// DeriveExtensionContextForWorkspace derives one trusted extension actor
// constrained to a registered workspace.
func DeriveExtensionContextForWorkspace(
	actorRef string,
	workspaceID string,
	originRef string,
) (Context, error) {
	if originRef == "" {
		originRef = actorRef
	}
	return deriveContext(
		KindExtension,
		actorRef,
		OriginKindExtension,
		originRef,
		CallerScope{WorkspaceID: strings.TrimSpace(workspaceID)},
	)
}

// DeriveDaemonContext derives one trusted daemon-owned actor context. If
// originRef is empty, the actor ref is reused as the durable origin ref.
func DeriveDaemonContext(actorRef string, originRef string) (Context, error) {
	if originRef == "" {
		originRef = actorRef
	}
	return deriveContext(KindDaemon, actorRef, OriginKindDaemon, originRef, CallerScope{})
}

func deriveContext(
	actorKind Kind,
	actorRef string,
	originKind OriginKind,
	originRef string,
	scope CallerScope,
) (Context, error) {
	ctx := Context{
		Actor: Identity{
			Kind: actorKind,
			Ref:  actorRef,
		},
		Origin: Origin{
			Kind: originKind,
			Ref:  originRef,
		},
		Authority: FullAccessAuthority(),
		Scope:     scope,
	}
	if err := ctx.Validate(); err != nil {
		return Context{}, err
	}
	return ctx, nil
}

func agentCallerScope(sessionRef string, workspaceID string) CallerScope {
	return CallerScope{
		SessionID:   strings.TrimSpace(sessionRef),
		WorkspaceID: strings.TrimSpace(workspaceID),
	}
}

func validateActorOriginPair(actor Identity, origin Origin) error {
	switch actor.Kind.Normalize() {
	case KindHuman:
		switch origin.Kind.Normalize() {
		case OriginKindCLI, OriginKindWeb, OriginKindUDS, OriginKindHTTP:
			return nil
		}
	case KindAgentSession:
		switch origin.Kind.Normalize() {
		case OriginKindAgentSession, OriginKindAutomation, OriginKindCLI, OriginKindUDS, OriginKindHTTP:
			return nil
		}
	case KindAutomation:
		if origin.Kind.Normalize() == OriginKindAutomation {
			return nil
		}
	case KindExtension:
		if origin.Kind.Normalize() == OriginKindExtension {
			return nil
		}
	case KindDaemon:
		if origin.Kind.Normalize() == OriginKindDaemon {
			return nil
		}
	default:
		return fmt.Errorf("%w: actor.kind has unsupported value %q", ErrValidation, actor.Kind)
	}

	return fmt.Errorf(
		"%w: actor.kind %q is not allowed with origin.kind %q",
		ErrValidation,
		actor.Kind.Normalize(),
		origin.Kind.Normalize(),
	)
}
