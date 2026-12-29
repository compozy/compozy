package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
)

var _ tools.MCPCatalogReader = (*CallExecutor)(nil)

type catalogSourceOwners struct {
	entries sync.Map // tools.SourceRef -> mcpauth.Target
}

func WithSavedCatalogs(c *SavedCatalogs) CallExecutorOption {
	return func(e *CallExecutor) { e.catalogs = c }
}

// WatchCredentials connects the single daemon executor to the shared mutation coordinator.
func (e *CallExecutor) WatchCredentials(provider *tools.MCPProvider) {
	if e.authGeneration == nil {
		return
	}
	e.authGeneration.SetCredentialHooks(e.catalogs.deleteTarget, func(target mcpauth.Target) {
		key, err := target.Key()
		if err != nil {
			return
		}
		e.remoteSessions.closeTarget(key)
		e.retireTargetListings(key)
		e.owners.entries.Range(func(source, value any) bool {
			if value == target {
				e.owners.entries.Delete(source)
				if provider != nil {
					owner, ok := source.(tools.SourceRef)
					if !ok {
						panic("invariant: invalid MCP catalog owner")
					}
					provider.InvalidateCatalogSource(owner)
				}
			}
			return true
		})
	})
}

func (e *CallExecutor) retireTargetListings(key string) {
	prefix := key + "\x00"
	if err := e.catalogHTTP.retire(context.Background(), func(k string, _ mcpCatalogHTTPEntry) bool {
		return strings.HasPrefix(k, prefix)
	}, false); err != nil {
		slog.Debug("mcp: cannot close a retired catalog subscription")
	}
	e.toolCache.mu.Lock()
	defer e.toolCache.mu.Unlock()
	for k := range e.toolCache.entries {
		if strings.HasPrefix(k, prefix) {
			e.dropToolListingLocked(k)
		}
	}
	maps.DeleteFunc(
		e.toolCache.normalizations,
		func(k string, _ *mcpToolNormalization) bool { return strings.HasPrefix(k, prefix) },
	)
	maps.DeleteFunc(e.toolCache.polls, func(k string, _ mcpCatalogPoll) bool { return strings.HasPrefix(k, prefix) })
}

type listingServerKey struct{}
type listingServer struct {
	source   tools.SourceRef
	resolved ResolvedServer
	renewed  atomic.Pointer[mcpauth.CredentialEpoch]
}

// The provider and executor must publish under the same grant, including after a scope renewal.
func recordListingEpoch(ctx context.Context, source tools.SourceRef, resolved *ResolvedServer) {
	listing, ok := ctx.Value(listingServerKey{}).(*listingServer)
	if ok && listing.source == source && listing.resolved.credentialEpoch != resolved.credentialEpoch {
		epoch := resolved.credentialEpoch
		listing.renewed.Store(&epoch)
	}
}

func (e *CallExecutor) BeginCatalogRead(
	ctx context.Context,
	source tools.SourceRef,
) (context.Context, func() (func(), bool)) {
	if e.authGeneration == nil {
		return ctx, nil
	}
	resolved, err := e.resolveListingServer(ctx, source)
	if err != nil {
		return ctx, nil
	}
	listing := &listingServer{source: source, resolved: resolved}
	return context.WithValue(ctx, listingServerKey{}, listing), func() (func(), bool) {
		epoch := resolved.credentialEpoch
		if renewed := listing.renewed.Load(); renewed != nil {
			epoch = *renewed
		}
		unlock, current := epoch.LockCurrent()
		if current {
			e.owners.entries.Store(source, resolved.Target.Normalize())
		}
		return unlock, current
	}
}

func (e *CallExecutor) resolveListingServer(ctx context.Context, source tools.SourceRef) (ResolvedServer, error) {
	if listing, ok := ctx.Value(listingServerKey{}).(*listingServer); ok && listing.source == source {
		return listing.resolved, nil
	}
	resolved, err := e.resolveServer(ctx, source, "")
	if err != nil {
		return ResolvedServer{}, err
	}
	resolved.credentialEpoch, err = e.authGeneration.CredentialEpoch(resolved.Target)
	if err != nil {
		return ResolvedServer{}, err
	}
	if e.catalogs != nil {
		definition, err := config.MCPDefinitionDigest(resolved.Server, e.digestKey)
		if err == nil {
			resolved.catalogBinding = catalogBinding{
				identity: catalogIdentity{
					source.ProfileID,
					source.WorkspaceID,
					resolved.Server.EffectiveRuntimeName(),
					resolved.Target.Normalize(),
				},
				definition: definition,
			}
		}
	}
	return resolved, nil
}

func (r *ResolvedServer) preparedCatalogBinding() (catalogBinding, bool) {
	binding := r.catalogBinding
	if binding.definition == "" {
		return catalogBinding{}, false
	}
	if r.listingSpec != nil {
		binding.material = []byte(r.listingSpec.digest)
	} else {
		data, err := json.Marshal(struct {
			URL     string
			Headers map[string][]string
		}{r.Server.URL, r.requestHeaders})
		if err != nil {
			return catalogBinding{}, false
		}
		binding.material = data
	}
	return binding, true
}

// RestoreCatalog bypasses transport initialization. The daemon already checked session authority.
func (e *CallExecutor) RestoreCatalog(
	ctx context.Context, source tools.SourceRef,
	publish func(tools.MCPToolListing, time.Time, [sha256.Size]byte) bool,
) bool {
	if e.catalogs == nil {
		return false
	}
	ctx, release := withMCPRequestRedactions(ctx)
	defer release()
	resolved, err := e.resolveListingServer(ctx, source)
	if err != nil || e.authorizeServer(ctx, source, &resolved) != nil {
		return false
	}
	if e.prepareToolListing(ctx, &resolved) != nil {
		return false
	}
	binding, ok := resolved.preparedCatalogBinding()
	if !ok {
		return false
	}
	return e.catalogs.load(binding, resolved.credentialEpoch, func(entry *savedCatalog) bool {
		targetKey, err := resolved.Target.Key()
		if err != nil {
			return false
		}
		discovery, err := e.normalizeToolListing(
			targetKey+"\x00saved:"+e.catalogs.path(binding.identity),
			source,
			&resolved,
			entry.Protocol,
			entry.Tools,
		)
		if err != nil {
			return false
		}
		version, err := binding.version()
		if err != nil {
			return false
		}
		e.owners.entries.Store(source, resolved.Target.Normalize())
		return publish(discovery.Listing(), entry.ListedAt, version)
	})
}

// The in-memory version contains no resolved secret. It expires when the source or its material changes.
func (b catalogBinding) version() ([sha256.Size]byte, error) {
	raw, err := json.Marshal(b.identity)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	h := sha256.New()
	_, _ = h.Write(raw)
	_, _ = h.Write([]byte(b.definition))
	_, _ = h.Write(b.material)
	var result [sha256.Size]byte
	h.Sum(result[:0])
	return result, nil
}

func (e *CallExecutor) CatalogBindingCurrent(
	ctx context.Context,
	source tools.SourceRef,
	version [sha256.Size]byte,
) bool {
	resolved, err := e.resolveListingServer(ctx, source)
	if err != nil || e.authorizeServer(ctx, source, &resolved) != nil || e.prepareToolListing(ctx, &resolved) != nil {
		return false
	}
	binding, ok := resolved.preparedCatalogBinding()
	if !ok {
		return false
	}
	current, err := binding.version()
	return err == nil && current == version
}

func registerStaticCatalogSecrets(ctx context.Context, server config.MCPServer) {
	for key, value := range server.Env {
		if redact.IsSensitiveKey(key) {
			registerMCPRequestSecret(ctx, value)
		}
	}
	for key, value := range server.Headers {
		if redact.IsSensitiveKey(key) {
			registerMCPRequestSecret(ctx, value)
			if strings.EqualFold(key, "Authorization") {
				if _, secret, found := strings.Cut(value, " "); found {
					registerMCPRequestSecret(ctx, secret)
				}
			}
		}
	}
}
