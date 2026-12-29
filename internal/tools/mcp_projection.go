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
	deadline := p.projectionDiscoveryDeadline(ctx)
	if len(sources) == 1 && borrowed {
		var timeout time.Duration
		if !deadline.IsZero() {
			timeout = max(time.Until(deadline), time.Nanosecond)
		}
		sourceDescriptors, sourceComplete, listErr := p.readProjectionSourceDescriptors(
			ctx, sources[0], scope.ProfileID, timeout, true,
		)
		if listErr != nil {
			if abortsAggregateListing(ctx) {
				return nil, false, listErr
			}
			logIsolatedListingFailure(ctx, "mcp_source", sourceKey(sources[0]), listErr)
			p.recordDiscoveryFailure(ctx, sources[0], listErr)
			return nil, false, nil
		}
		return sourceDescriptors, sourceComplete, nil
	}
	descriptors := make([]Descriptor, 0)
	complete := true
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

type mcpProjectionSlices struct {
	slices                   [][]Descriptor
	complete                 bool
	allValid                 bool
	hasAgentReadOnlyOverride bool
}

func (p *MCPProvider) listProjectionSlices(ctx context.Context, scope Scope) (mcpProjectionSlices, error) {
	if p == nil || isNilInterface(p.exec) || isNilInterface(p.sources) {
		return mcpProjectionSlices{}, NewValidationError(
			"provider",
			ReasonDependencyMissing,
			"mcp provider is required",
		)
	}
	if err := contextErr(ctx, ""); err != nil {
		return mcpProjectionSlices{}, err
	}
	if pinned, found := p.pinnedProjectionInputs(ctx, scope); found {
		result := mcpProjectionSlices{
			slices:   make([][]Descriptor, 0, len(pinned.sources)),
			complete: true,
			allValid: true,
		}
		for _, source := range pinned.sources {
			current := source.currentDescriptors()
			if len(current) > 0 {
				result.slices = append(result.slices, current)
			}
			if !source.allValid {
				result.allValid = false
			}
			if source.hasAgentReadOnlyOverride {
				result.hasAgentReadOnlyOverride = true
			}
		}
		return result, nil
	}
	sources, err := p.activeMCPSourcesForProjection(ctx, scope, "")
	if err != nil {
		return mcpProjectionSlices{}, err
	}
	result := mcpProjectionSlices{
		slices:   make([][]Descriptor, 0, len(sources)),
		complete: true,
		allValid: true,
	}
	deadline := p.projectionDiscoveryDeadline(ctx)
	for idx, source := range sources {
		var timeout time.Duration
		if !deadline.IsZero() {
			timeout = max(time.Until(deadline)/time.Duration(len(sources)-idx), time.Nanosecond)
		}
		sourceDescriptors, sourceComplete, sourceValid, sourceAgentOverride, listErr := p.readProjectionSourceSlice(
			ctx, source, scope.ProfileID, timeout,
		)
		if listErr != nil {
			if abortsAggregateListing(ctx) {
				return mcpProjectionSlices{}, listErr
			}
			logIsolatedListingFailure(ctx, "mcp_source", sourceKey(source), listErr)
			p.recordDiscoveryFailure(ctx, source, listErr)
			result.complete = false
			continue
		}
		result.complete = result.complete && sourceComplete
		result.allValid = result.allValid && sourceValid
		result.hasAgentReadOnlyOverride = result.hasAgentReadOnlyOverride || sourceAgentOverride
		if len(sourceDescriptors) > 0 {
			result.slices = append(result.slices, sourceDescriptors)
		}
	}
	return result, nil
}

func (p *MCPProvider) readProjectionSourceSlice(
	ctx context.Context, source SourceRef, profileID string, timeout time.Duration,
) ([]Descriptor, bool, bool, bool, error) {
	if cachedMCPProjection(ctx) {
		if p.consent != nil {
			admitted, err := p.consent(ctx, source, profileID)
			if err != nil {
				return nil, false, false, false, err
			}
			if !admitted {
				return nil, true, true, false, nil
			}
		}
		value, ok := p.discovered.Load(source)
		if !ok {
			return nil, true, true, false, nil
		}
		snapshot, ok := value.(*mcpDiscoverySnapshot)
		if !ok {
			panic("invariant: discovered MCP source has an unexpected type")
		}
		return snapshot.currentDescriptors(), true, snapshot.allValid, snapshot.hasAgentReadOnlyOverride, nil
	}
	descriptors, complete, err := p.listSourceDescriptorsBorrowed(ctx, source, profileID, timeout)
	if err != nil {
		return nil, false, false, false, err
	}
	valid, agentOverride := false, true
	if len(descriptors) == 0 {
		valid, agentOverride = true, false
	} else if value, ok := p.discovered.Load(source); ok {
		if snapshot, ok := value.(*mcpDiscoverySnapshot); ok {
			if current := snapshot.currentDescriptors(); sameDescriptorSlice(current, descriptors) {
				valid = snapshot.allValid
				agentOverride = snapshot.hasAgentReadOnlyOverride
			}
		}
	}
	return descriptors, complete, valid, agentOverride, nil
}

func (p *MCPProvider) findProjectionDescriptors(
	ctx context.Context,
	scope Scope,
	id ToolID,
	ownerFilter string,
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
		var matches []Descriptor
		allValid := true
		for _, source := range pinned.sources {
			if ownerFilter != "" {
				canonicalOwner, err := canonicalMCPSegment("mcp.server", mcpSourceServerName(source.source))
				if err == nil && canonicalOwner != ownerFilter {
					continue
				}
			}
			current := source.currentDescriptors()
			if !source.allValid {
				allValid = false
			}
			matches = appendDescriptorMatches(matches, current, id)
		}
		return matches, allValid, nil
	}
	sources, err := p.activeMCPSourcesForProjection(ctx, scope, ownerFilter)
	if err != nil {
		return nil, false, err
	}
	var matches []Descriptor
	allValid := true
	deadline := p.projectionDiscoveryDeadline(ctx)
	for idx, source := range sources {
		var timeout time.Duration
		if !deadline.IsZero() {
			timeout = max(time.Until(deadline)/time.Duration(len(sources)-idx), time.Nanosecond)
		}
		sourceDescriptors, _, sourceValid, _, listErr := p.readProjectionSourceSlice(
			ctx, source, scope.ProfileID, timeout,
		)
		if listErr != nil {
			if abortsAggregateListing(ctx) {
				return nil, false, listErr
			}
			logIsolatedListingFailure(ctx, "mcp_source", sourceKey(source), listErr)
			p.recordDiscoveryFailure(ctx, source, listErr)
			continue
		}
		allValid = allValid && sourceValid
		matches = appendDescriptorMatches(matches, sourceDescriptors, id)
	}
	return matches, allValid, nil
}

func appendDescriptorMatches(dst, sorted []Descriptor, id ToolID) []Descriptor {
	if len(sorted) == 0 {
		return dst
	}
	idx, found := slices.BinarySearchFunc(sorted, id, func(d Descriptor, target ToolID) int {
		return strings.Compare(string(d.ID), string(target))
	})
	if found {
		for idx > 0 && sorted[idx-1].ID == id {
			idx--
		}
		for idx < len(sorted) && sorted[idx].ID == id {
			dst = append(dst, sorted[idx])
			idx++
		}
		return dst
	}
	// Fallback linear scan if an unvalidated custom slice was not sorted.
	if !slices.IsSortedFunc(sorted, func(a, b Descriptor) int {
		return strings.Compare(string(a.ID), string(b.ID))
	}) {
		for i := range sorted {
			if sorted[i].ID == id {
				dst = append(dst, sorted[i])
			}
		}
	}
	return dst
}

func sameDescriptorSlice(a, b []Descriptor) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

func collectPinnedMCPDescriptors(
	sources []*mcpDiscoverySnapshot, ownerFilter string, borrowed bool,
) []Descriptor {
	if len(sources) == 1 && borrowed && ownerFilter == "" {
		return sources[0].currentDescriptors()
	}
	slicesList := make([][]Descriptor, 0, len(sources))
	total := 0
	for _, source := range sources {
		if ownerFilter != "" {
			canonicalOwner, err := canonicalMCPSegment("mcp.server", mcpSourceServerName(source.source))
			if err == nil && canonicalOwner != ownerFilter {
				continue
			}
		}
		current := source.currentDescriptors()
		if len(current) == 0 {
			continue
		}
		slicesList = append(slicesList, current)
		total += len(current)
	}
	if len(slicesList) == 1 && borrowed {
		return slicesList[0]
	}
	if total == 0 {
		return nil
	}
	descriptors := make([]Descriptor, 0, total)
	for _, current := range slicesList {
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

type projectionDiscoveryDeadlineKey struct{}

// WithProjectionDiscoveryDeadline supplies a renewable caller deadline for MCP discovery budgeting.
func WithProjectionDiscoveryDeadline(ctx context.Context, deadline func() time.Time) context.Context {
	return context.WithValue(ctx, projectionDiscoveryDeadlineKey{}, deadline)
}

func (p *MCPProvider) projectionDiscoveryDeadline(ctx context.Context) time.Time {
	if p.discoveryBudget <= 0 {
		return time.Time{}
	}
	now := time.Now()
	deadline := now.Add(p.discoveryBudget)
	callerDeadline, hasDeadline := ctx.Deadline()
	if read, ok := ctx.Value(projectionDiscoveryDeadlineKey{}).(func() time.Time); ok && read != nil {
		if bound := read(); !bound.IsZero() && (!hasDeadline || bound.Before(callerDeadline)) {
			callerDeadline, hasDeadline = bound, true
		}
	}
	if hasDeadline {
		remaining := now.Add(callerDeadline.Sub(now) / 2)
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
