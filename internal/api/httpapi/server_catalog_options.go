package httpapi

import (
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/voice/localmodel"
)

// WithModelCatalogService injects the daemon-owned provider model catalog service.
func WithModelCatalogService(service core.ModelCatalogService) Option {
	return func(server *Server) {
		server.modelCatalog = service
	}
}

// WithVoiceModelStore injects the daemon-owned on-device dictation model store shared by every transport.
func WithVoiceModelStore(store *localmodel.Store) Option {
	return func(server *Server) {
		server.voiceModels = store
	}
}

// WithMarketplaceCatalogService injects the daemon-owned curated marketplace service.
func WithMarketplaceCatalogService(service core.MarketplaceCatalogService) Option {
	return func(server *Server) {
		server.marketplaceCatalog = service
	}
}

func WithContextWindowResolver(resolver core.ContextWindowResolver) Option {
	return func(server *Server) { server.contextWindowResolver = resolver }
}

func WithProviderProxyService(service core.ProviderProxyService) Option {
	return func(server *Server) { server.providerProxy = service }
}

// WithProviderUsageService injects profile-scoped provider usage.
func WithProviderUsageService(service core.ProviderUsageService) Option {
	return func(server *Server) { server.providerUsage = service }
}

// WithProviderAdapterService injects the managed ACP adapters.
func WithProviderAdapterService(service core.ProviderAdapterService) Option {
	return func(server *Server) { server.providerAdapters = service }
}
