package mcp

import (
	"context"

	"github.com/compozy/compozy/internal/tools"
)

type hostedBootstrapRegistry interface {
	BootstrapSessionProjection(context.Context, tools.Scope) ([]tools.ToolView, error)
}

type hostedBootstrapCallRegistry interface {
	BootstrapSessionCall(context.Context, tools.Scope, tools.CallRequest) (tools.ToolResult, error)
}

// bootstrapProjection caches bootstrap views only when the binding and authoritative generation remain valid.
func (s *HostedService) bootstrapProjection(
	ctx context.Context,
	record *hostedBindRecord,
) (HostedProjectionResponse, error) {
	if record == nil {
		return HostedProjectionResponse{}, ErrHostedBindNotFound
	}
	registry := s.currentRegistry()
	if registry == nil {
		return HostedProjectionResponse{}, ErrHostedRegistryRequired
	}
	if runtime, ok := registry.(*tools.RuntimeRegistry); ok && runtime.RestoreHostedCatalog(ctx, record.scope()) {
		ctx, _ = runtime.HostedProjectionContext(ctx)
	}
	if record.eagerTools {
		bootstrapCtx, cancel := context.WithTimeout(ctx, record.initialDeadline.Sub(s.now().UTC()))
		defer cancel()
		response, err := s.projectionForGeneration(bootstrapCtx, record, registry, buildHostedProjection)
		return cloneHostedProjectionResponse(response), err
	}
	bootstrap, ok := registry.(hostedBootstrapRegistry)
	if !ok {
		return s.projection(ctx, record)
	}
	redaction := projectionRedactionRevision(registry)
	generation, known := s.bootstrapProjectionGeneration(ctx, record)
	views, err := bootstrap.BootstrapSessionProjection(ctx, record.scope())
	if err != nil {
		return HostedProjectionResponse{}, err
	}
	response := record.digestMemo.snapshot(views)
	var after string
	var stillKnown bool
	if known {
		after, stillKnown = s.bootstrapProjectionGeneration(ctx, record)
	}
	if redaction != projectionRedactionRevision(registry) {
		return cloneHostedProjectionResponse(filterUnsafeMCPMetadata(response, record)), nil
	}
	if !stillKnown || after != generation {
		return cloneHostedProjectionResponse(response), nil
	}
	key := hostedProjectionFlightKey{bindID: record.bindID, generation: generation}
	if !s.finishProjectionGeneration(key, record, response, true) {
		return HostedProjectionResponse{}, ErrHostedBindNotFound
	}
	return cloneHostedProjectionResponse(response), nil
}

func (s *HostedService) bootstrapProjectionGeneration(
	ctx context.Context,
	record *hostedBindRecord,
) (string, bool) {
	if s == nil || s.projectionGeneration == nil || record == nil {
		return "", false
	}
	if bootstrap, ok := s.currentRegistry().(interface {
		BootstrapProjectionGeneration(context.Context, tools.Scope) (string, bool)
	}); ok {
		return bootstrap.BootstrapProjectionGeneration(ctx, record.scope())
	}
	return s.projectionGeneration(ctx, record.scope())
}
