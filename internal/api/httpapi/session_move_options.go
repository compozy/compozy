package httpapi

import "github.com/compozy/compozy/internal/sessionmove"

func WithSessionMoveCoordinator(coordinator *sessionmove.Coordinator) Option {
	return func(server *Server) { server.moveCoordinator = coordinator }
}
