package httpapi

import (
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
