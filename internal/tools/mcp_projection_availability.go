package tools

import (
	"context"
	"slices"
)

var _ ProjectionAvailabilityProvider = (*MCPProvider)(nil)

// ProjectionAvailability discovers once per batch and shares source-level availability within that request.
func (p *MCPProvider) ProjectionAvailability(ctx context.Context, scope Scope, ids []ToolID) map[ToolID]Availability {
	result := make(map[ToolID]Availability, len(ids))
	for _, id := range ids {
		result[id] = Unavailable(ReasonBackendNotExecutable)
	}
	descriptors, err := p.List(ctx, scope)
	if err != nil {
		for _, id := range ids {
			result[id] = Unavailable(ReasonBackendUnhealthy)
		}
		return result
	}
	for id, availability := range p.projectionAvailability(ctx, scope, descriptors) {
		if _, requested := result[id]; requested {
			result[id] = availability
		}
	}
	return result
}

// projectionAvailability checks current authorization against this request's successful discovery.
// Call-time resolution still revalidates the source; a second discovery here could discard healthy tools.
func (p *MCPProvider) projectionAvailability(
	ctx context.Context,
	scope Scope,
	descriptors []Descriptor,
) map[ToolID]Availability {
	result := make(map[ToolID]Availability, len(descriptors))
	if pinned, found := p.pinnedProjectionInputs(ctx, scope); found {
		for i := range descriptors {
			source := descriptors[i].Source
			source.RawToolName = ""
			value, known := pinned.availability[source]
			if !known {
				value = Unavailable(ReasonBackendNotExecutable)
			}
			value.ReasonCodes = slices.Clone(value.ReasonCodes)
			result[descriptors[i].ID] = value
		}
		return result
	}
	sources := make(map[string]Availability)
	for idx := range descriptors {
		descriptor := &descriptors[idx]
		source := descriptor.Source
		source.RawToolName = ""
		key := sourceKey(source)
		availability, found := sources[key]
		if !found {
			handle := &mcpHandle{
				descriptor:  *descriptor,
				exec:        p.exec,
				auth:        p.auth,
				scope:       scope,
				reliability: p.reliability,
				provider:    p,
			}
			availability = handle.Availability(ctx, scope)
			sources[key] = availability
		}
		availability.ReasonCodes = slices.Clone(availability.ReasonCodes)
		result[descriptor.ID] = availability
	}
	return result
}

func (p *MCPProvider) resolveProjectionAvailabilityInto(
	ctx context.Context,
	scope Scope,
	entries []*registryEntry,
	dest map[ToolID]Availability,
) {
	if pinned, found := p.pinnedProjectionInputs(ctx, scope); found {
		for _, entry := range entries {
			source := entry.descriptor.Source
			source.RawToolName = ""
			value, known := pinned.availability[source]
			if !known {
				value = Unavailable(ReasonBackendNotExecutable)
			}
			if len(value.ReasonCodes) > 0 {
				value.ReasonCodes = slices.Clone(value.ReasonCodes)
			}
			dest[entry.descriptor.ID] = validateProjectionAvailability(value)
		}
		return
	}
	sources := make(map[string]Availability)
	for _, entry := range entries {
		source := entry.descriptor.Source
		source.RawToolName = ""
		key := sourceKey(source)
		availability, found := sources[key]
		if !found {
			handle := &mcpHandle{
				descriptor:  entry.descriptor,
				exec:        p.exec,
				auth:        p.auth,
				scope:       scope,
				reliability: p.reliability,
				provider:    p,
			}
			availability = validateProjectionAvailability(handle.Availability(ctx, scope))
			sources[key] = availability
		}
		if len(availability.ReasonCodes) > 0 {
			availability.ReasonCodes = slices.Clone(availability.ReasonCodes)
		}
		dest[entry.descriptor.ID] = availability
	}
}
