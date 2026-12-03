package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (p *MCPProvider) listProjection(ctx context.Context, scope Scope) ([]Descriptor, bool, error) {
	return p.listProjectionFiltered(ctx, scope, "", false)
}

func (p *MCPProvider) listProjectionBorrowed(ctx context.Context, scope Scope) ([]Descriptor, bool, error) {
	return p.listProjectionFiltered(ctx, scope, "", true)
}

func (p *MCPProvider) listProjectionForOwner(
	ctx context.Context, scope Scope, owner string, borrowed bool,
) ([]Descriptor, bool, error) {
	return p.listProjectionFiltered(ctx, scope, owner, borrowed)
}

func (p *MCPProvider) listProjectionFiltered(
	ctx context.Context, scope Scope, ownerFilter string, borrowed bool,
) ([]Descriptor, bool, error) {
	if p == nil || isNilInterface(p.exec) || isNilInterface(p.sources) {
		return nil, false, NewValidationError(
			"provider",
			ReasonDependencyMissing,
			"mcp provider is required",
		)
	}
	if err := contextErr(ctx, ""); err != nil {
		return nil, false, err
	}
	if pinned, found := p.pinnedProjectionInputs(ctx, scope); found {
		var descriptors []Descriptor
		for _, source := range pinned.sources {
			if ownerFilter != "" {
				canonicalOwner, err := canonicalMCPSegment("mcp.server", mcpSourceServerName(source.source))
				if err == nil && canonicalOwner != ownerFilter {
					continue
				}
			}
			current := source.currentDescriptors()
			if !borrowed {
				current = cloneDescriptors(current)
			}
			descriptors = append(descriptors, current...)
		}
		return descriptors, true, nil
	}
	sources, err := p.sources.ListMCPSources(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("tools: list mcp sources: %w", err)
	}
	if ownerFilter == "" {
		p.retainDiscoveredSources(sources)
	}
	sources = MCPSourcesForScope(sources, scope)
	if ownerFilter == "" && p.reliability != nil {
		p.reliability.retainActiveSources(scope, sources)
	}
	if ownerFilter != "" {
		filtered := make([]SourceRef, 0, len(sources))
		for _, source := range sources {
			canonicalOwner, err := canonicalMCPSegment("mcp.server", mcpSourceServerName(source))
			if err != nil || canonicalOwner == ownerFilter {
				filtered = append(filtered, source)
			}
		}
		sources = filtered
	}
	descriptors := make([]Descriptor, 0)
	complete := true
	var deadline time.Time
	if p.discoveryBudget > 0 {
		deadline = time.Now().Add(p.discoveryBudget)
		if callerDeadline, ok := ctx.Deadline(); ok {
			remaining := time.Now().Add(time.Until(callerDeadline) / 2)
			if remaining.Before(deadline) {
				deadline = remaining
			}
		}
	}
	for idx, source := range sources {
		var timeout time.Duration
		if !deadline.IsZero() {
			timeout = max(time.Until(deadline)/time.Duration(len(sources)-idx), time.Nanosecond)
		}
		var sourceDescriptors []Descriptor
		var sourceComplete bool
		if borrowed && cachedMCPProjection(ctx) && p.consent == nil {
			sourceDescriptors, sourceComplete = p.cachedSourceDescriptorsBorrowed(source), true
		} else if borrowed {
			sourceDescriptors, sourceComplete, err = p.listSourceDescriptorsBorrowed(ctx, source, scope.ProfileID, timeout)
		} else {
			sourceDescriptors, sourceComplete, err = p.listSourceDescriptors(ctx, source, scope.ProfileID, timeout)
		}
		if err != nil {
			if abortsAggregateListing(ctx) {
				return nil, false, err
			}
			// One server's failure must not hide the tools of other MCP servers.
			logIsolatedListingFailure(ctx, "mcp_source", sourceKey(source), err)
			p.recordDiscoveryFailure(ctx, source, err)
			complete = false
			continue
		}
		complete = complete && sourceComplete
		descriptors = append(descriptors, sourceDescriptors...)
	}
	slices.SortFunc(descriptors, func(left, right Descriptor) int {
		return strings.Compare(left.ID.String(), right.ID.String())
	})
	return descriptors, complete, nil
}

func applyMCPReadAuthority(d *Descriptor, overrides map[string]bool) {
	approved := overrides[string(d.ID)]
	if !d.mcpReadOnlyOverride || (!d.mcpReadOnlyOperatorOverride && !approved) ||
		d.Backend.Kind != BackendMCP ||
		d.Destructive {
		return
	}
	d.ReadOnly, d.ConcurrencySafe, d.OpenWorld, d.Risk = true, true, false, RiskRead
}
