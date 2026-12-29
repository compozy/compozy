package tools

import (
	"context"
	"crypto/sha256"
	"strings"
	"sync"
	"time"
)

// The executor holds the credential lock while the provider publishes a listing.
type MCPCatalogReader interface {
	BeginCatalogRead(context.Context, SourceRef) (context.Context, func() (func(), bool))
	RestoreCatalog(context.Context, SourceRef, func(MCPToolListing, time.Time, [sha256.Size]byte) bool) bool
	CatalogBindingCurrent(context.Context, SourceRef, [sha256.Size]byte) bool
}

type savedCatalogEntry struct {
	version   [sha256.Size]byte
	listed    time.Time
	firstCall sync.Mutex
}

func (p *MCPProvider) savedCatalog(source SourceRef) (*savedCatalogEntry, bool) {
	value, found := p.savedCatalogs.Load(source)
	if !found {
		return nil, false
	}
	entry, ok := value.(*savedCatalogEntry)
	if !ok {
		panic("invariant: saved MCP source has an unexpected type")
	}
	return entry, true
}

func (p *MCPProvider) beginCatalogRead(ctx context.Context, source SourceRef) (context.Context, func() (func(), bool)) {
	if reader, ok := p.exec.(MCPCatalogReader); ok {
		return reader.BeginCatalogRead(ctx, source)
	}
	return ctx, nil
}

func (p *MCPProvider) useSavedCatalog(ctx context.Context, source SourceRef) bool {
	if FreshMCPDiscovery(ctx) {
		return false
	}
	reader, ok := p.exec.(MCPCatalogReader)
	if !ok {
		return false
	}
	if entry, found := p.savedCatalog(source); found {
		if !reader.CatalogBindingCurrent(ctx, source, entry.version) {
			p.forgetDiscovered(func(candidate SourceRef) bool {
				current, _ := p.savedCatalogs.Load(candidate)
				return candidate == source && current == entry
			})
			if p.catalog != nil {
				p.catalog.sourceChanged(ctx, source, "")
			}
			return false
		}
		return !BackgroundMCPDiscovery(ctx) || time.Since(entry.listed) < 24*time.Hour
	}
	if _, found := p.discovered.Load(source); found {
		return false
	}
	return reader.RestoreCatalog(
		ctx,
		source,
		func(listing MCPToolListing, listed time.Time, version [sha256.Size]byte) bool {
			p.discoveryMu.Lock()
			defer p.discoveryMu.Unlock()
			if _, found := p.discovered.Load(source); found {
				return true
			}
			if p.discoveryGenerations == nil {
				p.discoveryGenerations = make(map[SourceRef]mcpDiscoveryGeneration)
			}
			if _, found := p.discoveryGenerations[source]; !found {
				p.discoveryGenerations[source] = mcpDiscoveryGeneration{}
			}
			p.savedCatalogs.Store(source, &savedCatalogEntry{listed: listed, version: version})
			if _, err := p.normalizeDiscoveredCatalog(
				source,
				listing,
				false,
			); err != nil {
				p.savedCatalogs.Delete(source)
				return false
			}
			if p.catalog != nil {
				p.catalog.sourceChanged(ctx, source, "")
			}
			return true
		},
	)
}

// RestoreHostedCatalog reads only the bindings that this session can use. It never starts a server.
func (r *RuntimeRegistry) RestoreHostedCatalog(ctx context.Context, scope Scope) bool {
	restored := false
	for _, candidate := range r.providers {
		p, ok := candidate.(*MCPProvider)
		if !ok || p.catalog == nil {
			continue
		}
		if _, ok := p.exec.(MCPCatalogReader); !ok {
			continue
		}
		sources, err := p.sources.ListMCPSources(ctx)
		if err != nil {
			continue
		}
		for source := range p.catalogDemandForScopes(ctx, sources, map[Scope]int{scope: 1}) {
			if ctx.Err() != nil {
				return false
			}
			if p.useSavedCatalog(ctx, source) {
				restored = true
			}
		}
	}
	return restored
}

// InvalidateCatalogSource runs under the target lock after a change of account or scopes.
func (p *MCPProvider) InvalidateCatalogSource(source SourceRef) {
	// Keep the ordering of concurrent reads. The credential fence rejects readers of the old grant.
	// A discovery that renewed its own scopes can still publish unless a newer check superseded it.
	p.discoveryMu.Lock()
	p.savedCatalogs.Delete(source)
	p.discovered.Delete(source)
	p.discoveryFailures.Delete(source)
	p.discoveryMu.Unlock()
	if p.catalog != nil {
		if p.catalog.invalidate != nil {
			p.catalog.invalidate()
		}
		p.catalog.signal()
	}
}

func (r *RuntimeRegistry) ensureLiveCatalog(ctx context.Context, scope Scope, id ToolID) (context.Context, error) {
	if !strings.HasPrefix(string(id), mcpNamespace+"__") {
		return ctx, nil
	}
	owner, err := MCPToolOwner(id)
	if err != nil {
		return ctx, nil
	}
	for _, provider := range r.providers {
		p, ok := provider.(*MCPProvider)
		if !ok {
			continue
		}
		if _, ok := p.exec.(MCPCatalogReader); !ok {
			continue
		}
		sources, err := p.activeMCPSourcesForProjection(ctx, scope, owner)
		if err != nil {
			return ctx, err
		}
		for _, source := range sources {
			if _, found := p.discovered.Load(source); !found {
				if p.consent != nil {
					admitted, err := p.consent(ctx, source, scope.ProfileID)
					if err != nil {
						return ctx, err
					}
					if !admitted {
						continue
					}
				}
				p.useSavedCatalog(ctx, source)
			}
			if _, found := p.savedCatalogs.Load(source); !found {
				continue
			}
			if err := p.checkSavedSource(ctx, source, id); err != nil {
				return ctx, err
			}
			ctx = WithCachedMCPProjection(
				r.FreshReadContext(context.WithValue(ctx, pinnedProjectionInputsKey{}, pinnedProjectionInputs{})),
			)
		}
	}
	return ctx, nil
}

func (p *MCPProvider) checkSavedSource(ctx context.Context, source SourceRef, id ToolID) error {
	entry, ok := p.savedCatalog(source)
	if !ok {
		return nil
	}
	entry.firstCall.Lock()
	defer entry.firstCall.Unlock()
	if _, found := p.savedCatalogs.Load(source); !found {
		return nil
	}
	result, err := p.CheckMCPSource(ctx, source, nil)
	if err != nil {
		return err
	}
	if result.Rejection != nil {
		return result.Rejection
	}
	if _, stillSaved := p.savedCatalogs.Load(source); stillSaved || !result.complete {
		return NewToolError(
			ErrorCodeUnavailable,
			id,
			"MCP server did not confirm the tool list.",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		)
	}
	return nil
}
