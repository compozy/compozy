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
		return collectPinnedMCPDescriptors(pinned.sources, ownerFilter, borrowed), true, nil
	}
	sources, err := p.activeMCPSourcesForProjection(ctx, scope, ownerFilter)
	if err != nil {
		return nil, false, err
	}
	descriptors := make([]Descriptor, 0)
	complete := true
	deadline := p.projectionDiscoveryDeadline(ctx)
	for idx, source := range sources {
		var timeout time.Duration
		if !deadline.IsZero() {
			timeout = max(time.Until(deadline)/time.Duration(len(sources)-idx), time.Nanosecond)
		}
		sourceDescriptors, sourceComplete, listErr := p.readProjectionSourceDescriptors(
			ctx, source, scope.ProfileID, timeout, borrowed,
		)
		if listErr != nil {
			if abortsAggregateListing(ctx) {
				return nil, false, listErr
			}
			// One server's failure must not hide the tools of other MCP servers.
			logIsolatedListingFailure(ctx, "mcp_source", sourceKey(source), listErr)
			p.recordDiscoveryFailure(ctx, source, listErr)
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

func collectPinnedMCPDescriptors(
	sources []*mcpDiscoverySnapshot, ownerFilter string, borrowed bool,
) []Descriptor {
	var descriptors []Descriptor
	for _, source := range sources {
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
	return descriptors
}

func (p *MCPProvider) activeMCPSourcesForProjection(
	ctx context.Context, scope Scope, ownerFilter string,
) ([]SourceRef, error) {
	sources, err := p.sources.ListMCPSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("tools: list mcp sources: %w", err)
	}
	if ownerFilter == "" {
		p.retainDiscoveredSources(sources)
	}
	sources = MCPSourcesForScope(sources, scope)
	if ownerFilter == "" && p.reliability != nil {
		p.reliability.retainActiveSources(scope, sources)
	}
	if ownerFilter == "" {
		return sources, nil
	}
	filtered := make([]SourceRef, 0, len(sources))
	for _, source := range sources {
		canonicalOwner, segErr := canonicalMCPSegment("mcp.server", mcpSourceServerName(source))
		if segErr != nil || canonicalOwner == ownerFilter {
			filtered = append(filtered, source)
		}
	}
	return filtered, nil
}

func (p *MCPProvider) projectionDiscoveryDeadline(ctx context.Context) time.Time {
	if p.discoveryBudget <= 0 {
		return time.Time{}
	}
	deadline := time.Now().Add(p.discoveryBudget)
	if callerDeadline, ok := ctx.Deadline(); ok {
		remaining := time.Now().Add(time.Until(callerDeadline) / 2)
		if remaining.Before(deadline) {
			return remaining
		}
	}
	return deadline
}

func (p *MCPProvider) readProjectionSourceDescriptors(
	ctx context.Context, source SourceRef, profileID string, timeout time.Duration, borrowed bool,
) ([]Descriptor, bool, error) {
	switch {
	case borrowed && cachedMCPProjection(ctx) && p.consent == nil:
		return p.cachedSourceDescriptorsBorrowed(source), true, nil
	case borrowed:
		return p.listSourceDescriptorsBorrowed(ctx, source, profileID, timeout)
	default:
		return p.listSourceDescriptors(ctx, source, profileID, timeout)
	}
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
