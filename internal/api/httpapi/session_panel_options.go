package httpapi

import "github.com/compozy/compozy/internal/sessionpanel"

func WithSessionPanels(service *sessionpanel.Service) Option {
	return func(server *Server) { server.sessionPanels = service }
}
