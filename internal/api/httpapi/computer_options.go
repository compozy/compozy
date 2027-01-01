package httpapi

import (
	"net/http"

	"github.com/compozy/compozy/internal/api/core"
)

func WithSessionCreateRegistry(registry *core.SessionCreateRegistry) Option {
	return func(server *Server) { server.sessionCreateRegistry = registry }
}

func WithComputers(service core.ComputersService) Option {
	return func(server *Server) { server.computers = service }
}

func (s *Server) surfaceHandler() http.Handler {
	return core.AliasLocalComputer(s.engine)
}
