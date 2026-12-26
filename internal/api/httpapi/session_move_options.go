package httpapi

import (
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/sessionmove"
)

func WithSessionMoveCoordinator(coordinator *sessionmove.Coordinator) Option {
	return func(server *Server) { server.moveCoordinator = coordinator }
}

func WithCredentials(engine *credential.Engine) Option {
	return func(s *Server) { s.credentials = engine }
}

func WithCredentialSources(sources credential.Connections) Option {
	return func(s *Server) { s.credentialSources = sources }
}
