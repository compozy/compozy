package daemon

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) sessionCreator(ctx context.Context, scope toolspkg.Scope) (session.Creator, error) {
	if scope.RemoteCaller != nil {
		return session.RemoteCreator(scope.RemoteCaller), nil
	}
	if scope.AgentShell && scope.ShellSessionID != "" {
		return session.LocalCreator(ctx, n.deps.Sessions, scope.ShellSessionID)
	}
	if id := strings.TrimSpace(scope.SessionID); id != "" {
		return session.LocalCreator(ctx, n.deps.Sessions, id)
	}
	if scope.HumanOperator() {
		return session.Creator{Origin: workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman}}, nil
	}
	return session.Creator{}, nil
}

func (n *daemonNativeTools) creatorViewer(scope toolspkg.Scope) core.SessionMessageViewer {
	actor := nativeCaseActor(scope)
	actor.ProfileID = scope.ProfileID
	if scope.AgentShell {
		actor.SessionID = scope.ShellSessionID
	}
	return core.SessionMessageViewer{Actor: actor, Policy: n.deps.WorkspaceAccess}
}

func (n *daemonNativeTools) withResolverViewer(ctx context.Context, scope toolspkg.Scope) context.Context {
	return core.WithResolverViewer(ctx, n.creatorViewer(scope), n.deps.Sessions)
}
