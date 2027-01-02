package httpapi

import (
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/sessionmove"
)

func registerSessionMoveRoutes(api operatorRouteGroups, handlers *Handlers) {
	core.RegisterSessionReleaseRoutes(api.group("", remoteproto.ScopeSessions), handlers.BaseHandlers)
	routes := api.group(core.SessionMovesPath, remoteproto.ScopeSessions)
	core.RegisterSessionMoveRoutes(routes, handlers.BaseHandlers)
	if !api.remote {
		return
	}
	agentPeer := api.group("/agent-instance-moves/peer/:id", remoteproto.ScopeSessions)
	for _, op := range instancemove.PeerOperations {
		agentPeer.POST(
			"/"+op,
			RequireScope(remoteproto.ScopeSettings),
			RequireScope(remoteproto.ScopeFilesW),
			handlers.AgentMovePeer(op),
		)
	}
	peer := routes.Group("/peer")
	for _, route := range sessionmove.PeerRoutes() {
		chain := make([]gin.HandlerFunc, 0, len(route.Scopes)+1)
		for _, scope := range route.Scopes {
			chain = append(chain, RequireScope(scope))
		}
		chain = append(chain, handlers.ComputerMovePeer(route.Operation))
		peer.Handle(route.Method, route.Path, chain...)
	}
}
