package daemon

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/resources"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	toolManagedIDPrefix      = "daemon.sync.tool."
	mcpServerManagedIDPrefix = "daemon.sync.mcp_server."
)

type toolMCPPublisher interface {
	Sync(context.Context) error
	SyncConfig(context.Context, *compozyconfig.Config) error
}

type toolMCPPublisherFunc func(context.Context) error

func (f toolMCPPublisherFunc) Sync(ctx context.Context) error {
	if f == nil {
		return nil
	}
	return f(ctx)
}

func (f toolMCPPublisherFunc) SyncConfig(ctx context.Context, _ *compozyconfig.Config) error {
	return f.Sync(ctx)
}

type toolPublicationInput struct {
	sourceKey string
	scope     resources.ResourceScope
	owner     *resources.ResourceOwner
	spec      toolspkg.Tool
}

type mcpServerPublicationInput struct {
	sourceKey string
	scope     resources.ResourceScope
	owner     *resources.ResourceOwner
	spec      compozyconfig.MCPServer
}

type toolMCPDesiredResources struct {
	tools      []toolPublicationInput
	mcpServers []mcpServerPublicationInput
	// heldMCPScopes keep their published MCP servers this pass: their declarations
	// could not be read, so absence is not evidence that a server was removed.
	heldMCPScopes []resources.ResourceScope
}

type toolMCPDeclarationProvider func(context.Context) (toolMCPDesiredResources, error)

type toolMCPConfigDeclarationProvider func(context.Context, *compozyconfig.Config) (toolMCPDesiredResources, error)

type toolMCPSourceSyncer struct {
	declarationWatch *mcpDeclarationWatcher
	syncMu           sync.Mutex
	raw              resources.RawStore
	toolStore        resources.Store[toolspkg.Tool]
	toolCodec        resources.KindCodec[toolspkg.Tool]
	mcpStore         resources.Store[compozyconfig.MCPServer]
	mcpCodec         resources.KindCodec[compozyconfig.MCPServer]
	actor            resources.MutationActor
	logger           *slog.Logger
	trigger          func(context.Context, resources.ResourceKind, resources.ReconcileReason) error
	config           toolMCPConfigDeclarationProvider
	providers        []toolMCPDeclarationProvider
	prepareMCP       func(context.Context, []toolMCPDesiredResources) error
	held             *heldSourceTracker
}

func newToolMCPSourceSyncer(
	raw resources.RawStore,
	toolStore resources.Store[toolspkg.Tool],
	toolCodec resources.KindCodec[toolspkg.Tool],
	mcpStore resources.Store[compozyconfig.MCPServer],
	mcpCodec resources.KindCodec[compozyconfig.MCPServer],
	actor resources.MutationActor,
	logger *slog.Logger,
	trigger func(context.Context, resources.ResourceKind, resources.ReconcileReason) error,
	providers ...toolMCPDeclarationProvider,
) toolMCPPublisher {
	syncer := newToolMCPSourceSyncerWithConfigProvider(
		raw,
		toolStore,
		toolCodec,
		mcpStore,
		mcpCodec,
		actor,
		logger,
		trigger,
		nil,
		providers...,
	)
	if syncer == nil {
		return nil
	}
	return syncer
}

func newToolMCPSourceSyncerWithConfigProvider(
	raw resources.RawStore,
	toolStore resources.Store[toolspkg.Tool],
	toolCodec resources.KindCodec[toolspkg.Tool],
	mcpStore resources.Store[compozyconfig.MCPServer],
	mcpCodec resources.KindCodec[compozyconfig.MCPServer],
	actor resources.MutationActor,
	logger *slog.Logger,
	trigger func(context.Context, resources.ResourceKind, resources.ReconcileReason) error,
	configProvider toolMCPConfigDeclarationProvider,
	providers ...toolMCPDeclarationProvider,
) *toolMCPSourceSyncer {
	if raw == nil || toolStore == nil || toolCodec == nil || mcpStore == nil || mcpCodec == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &toolMCPSourceSyncer{
		raw:       raw,
		toolStore: toolStore,
		toolCodec: toolCodec,
		mcpStore:  mcpStore,
		mcpCodec:  mcpCodec,
		actor:     actor,
		logger:    logger,
		trigger:   trigger,
		config:    configProvider,
		providers: append([]toolMCPDeclarationProvider(nil), providers...),
	}
}

func toolMCPSyncActor() resources.MutationActor {
	return resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   "tool-mcp-sync",
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   "tool-mcp-sync",
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}
}

func (s *toolMCPSourceSyncer) Sync(ctx context.Context) error {
	return s.syncConfig(ctx, nil)
}

func (s *toolMCPSourceSyncer) SyncConfig(ctx context.Context, cfg *compozyconfig.Config) error {
	if s == nil || s.declarationWatch == nil || ctx == nil {
		return ignoreHeldExtensions(s.syncConfig(ctx, cfg))
	}
	watcher := s.declarationWatch
	watcher.mu.Lock()
	defer watcher.mu.Unlock()
	err := ignoreHeldExtensions(s.syncConfig(ctx, cfg))
	// Settings already wrote desired files. Observe both apply and rollback so the
	// file watcher does not silently reapply a rejected desired configuration.
	observeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	snapshot, observeErr := watcher.capture(observeCtx)
	if observeErr == nil {
		watcher.snapshots = snapshot
	}
	return errors.Join(err, observeErr)
}

func (s *toolMCPSourceSyncer) syncConfig(ctx context.Context, cfg *compozyconfig.Config) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("daemon: tool/mcp sync context is required")
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	desired, projectionErr := s.desiredResources(ctx, cfg)
	if projectionErr != nil && !isExtensionProjectionError(projectionErr) {
		return projectionErr
	}

	toolChanged, err := s.syncTools(ctx, desired.tools)
	if err != nil {
		return err
	}
	mcpChanged, err := s.syncMCPServers(ctx, desired.mcpServers, desired.heldMCPScopes)
	if err != nil {
		return err
	}

	if toolChanged && s.trigger != nil {
		if err := s.trigger(ctx, toolspkg.ToolResourceKind, resources.ReconcileReasonWrite); err != nil {
			return err
		}
	}
	if mcpChanged && s.trigger != nil {
		if err := s.trigger(ctx, compozyconfig.MCPServerResourceKind, resources.ReconcileReasonWrite); err != nil {
			return err
		}
	}

	return projectionErr
}

type desiredToolResource struct {
	id      string
	scope   resources.ResourceScope
	owner   *resources.ResourceOwner
	spec    toolspkg.Tool
	encoded []byte
}

type desiredMCPServerResource struct {
	id      string
	scope   resources.ResourceScope
	owner   *resources.ResourceOwner
	spec    compozyconfig.MCPServer
	encoded []byte
}

type toolMCPDesiredSet struct {
	tools         map[string]*desiredToolResource
	mcpServers    map[string]desiredMCPServerResource
	heldMCPScopes map[resources.ResourceScope]struct{}
	// held lists the items that this pass left out.
	held heldSources
}

// An isolated extension error comes with the complete healthy set.
func (s *toolMCPSourceSyncer) desiredResources(
	ctx context.Context,
	cfg *compozyconfig.Config,
) (toolMCPDesiredSet, error) {
	desired := toolMCPDesiredSet{
		tools:         make(map[string]*desiredToolResource),
		mcpServers:    make(map[string]desiredMCPServerResource),
		heldMCPScopes: make(map[resources.ResourceScope]struct{}),
	}

	var projectionErr error
	providers := make([]toolMCPDesiredResources, 0, len(s.providers)+1)
	if s.config != nil {
		items, err := s.config(ctx, cfg)
		if err != nil {
			return desired, err
		}
		providers = append(providers, items)
	}
	for _, provider := range s.providers {
		if provider == nil {
			continue
		}
		items, err := provider(ctx)
		if err != nil && !isExtensionProjectionError(err) {
			return desired, err
		}
		projectionErr = joinExtensionProjectionErrors(projectionErr, err)
		providers = append(providers, items)
	}

	if s.prepareMCP != nil {
		if err := s.prepareMCP(ctx, providers); err != nil {
			return desired, err
		}
	}
	for _, items := range providers {
		for _, scope := range items.heldMCPScopes {
			desired.heldMCPScopes[scope.Normalize()] = struct{}{}
		}
		if err := s.appendDesiredTools(ctx, &desired, items.tools); err != nil {
			return desired, err
		}
		if err := s.appendDesiredMCPServers(ctx, &desired, items.mcpServers); err != nil {
			return desired, err
		}
	}
	// A partial set of a held scope would sit beside the servers that stay.
	for id := range desired.mcpServers {
		server := desired.mcpServers[id]
		if _, held := desired.heldMCPScopes[server.scope]; held && server.owner == nil {
			delete(desired.mcpServers, id)
		}
	}

	s.held.report(ctx, "tools and MCP servers", slices.Concat(desired.held, heldExtensions(projectionErr)))

	return desired, joinExtensionProjectionErrors(projectionErr, desired.held.extensionError())
}

func (s *toolMCPSourceSyncer) appendDesiredTools(
	ctx context.Context,
	desired *toolMCPDesiredSet,
	items []toolPublicationInput,
) error {
	for i := range items {
		item := &items[i]
		spec, encoded, err := validateAndEncodeTool(ctx, s.toolCodec, item.scope, item.spec)
		if err == nil {
			err = checkPublishedSpecSize(encoded)
		}
		if err != nil {
			held, err := heldInvalidItem(ctx, heldSource{
				kind: heldSourceTool, name: item.spec.ID.String(), scope: item.scope,
			}, item.owner, err)
			if err != nil {
				return err
			}
			desired.held = append(desired.held, held)
			continue
		}
		id := managedPublicationID(toolManagedIDPrefix, item.scope.Normalize(), item.sourceKey, encoded, item.owner)
		desired.tools[id] = &desiredToolResource{
			id:      id,
			scope:   item.scope.Normalize(),
			owner:   item.owner,
			spec:    spec,
			encoded: encoded,
		}
	}
	return nil
}

// appendDesiredMCPServers holds the complete config scope of an invalid server, because its config
// does not load as a whole. An extension loses only its invalid server.
func (s *toolMCPSourceSyncer) appendDesiredMCPServers(
	ctx context.Context,
	desired *toolMCPDesiredSet,
	items []mcpServerPublicationInput,
) error {
	for i := range items {
		item := &items[i]
		spec, encoded, err := validateAndEncodeMCPServer(ctx, s.mcpCodec, item.scope, item.spec)
		if err == nil {
			err = checkPublishedSpecSize(encoded)
		}
		if err != nil {
			held, err := heldInvalidItem(ctx, heldSource{
				kind: heldSourceMCPServer, name: item.spec.Name, path: item.spec.DefinitionSource, scope: item.scope,
			}, item.owner, err)
			if err != nil {
				return err
			}
			desired.held = append(desired.held, held)
			if item.owner == nil {
				desired.heldMCPScopes[item.scope.Normalize()] = struct{}{}
			}
			continue
		}
		id := managedPublicationID(
			mcpServerManagedIDPrefix,
			item.scope.Normalize(),
			item.sourceKey,
			encoded,
			item.owner,
		)
		desired.mcpServers[id] = desiredMCPServerResource{
			id:      id,
			scope:   item.scope.Normalize(),
			owner:   item.owner,
			spec:    spec,
			encoded: encoded,
		}
	}
	return nil
}
