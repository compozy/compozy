package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/resources"
)

const loopManagedIDPrefix = "daemon.sync.loop."

type loopResourcePublisher interface {
	Sync(context.Context) error
}

type loopPublicationInput struct {
	sourceKey string
	scope     resources.ResourceScope
	owner     *resources.ResourceOwner
	spec      looppkg.ResourceSpec
}

// loopDeclarations are the Loops of one provider. The publisher keeps the published records of the
// held sources, because a definition that does not load is not a removed Loop.
type loopDeclarations struct {
	loops []loopPublicationInput
	held  heldSources
}

type loopDeclarationProvider func(context.Context) (loopDeclarations, error)

type loopSourceSyncer struct {
	syncMu    sync.Mutex
	store     resources.Store[looppkg.ResourceSpec]
	codec     resources.KindCodec[looppkg.ResourceSpec]
	actor     resources.MutationActor
	logger    *slog.Logger
	trigger   func(context.Context, resources.ResourceKind, resources.ReconcileReason) error
	providers []loopDeclarationProvider
	held      *heldSourceTracker
}

var _ loopResourcePublisher = (*loopSourceSyncer)(nil)

func newLoopProjector(
	catalog *resourceCatalog[looppkg.ResourceSpec],
) resources.TypedProjector[looppkg.ResourceSpec] {
	if catalog == nil {
		return nil
	}
	return &resourceCatalogProjector[looppkg.ResourceSpec]{
		kind:      looppkg.ResourceKind,
		catalog:   catalog,
		cloneSpec: looppkg.CloneResourceSpec,
	}
}

func appendLoopProjectorRegistration(
	registrations []resources.ProjectorRegistration,
	deps *resourceReconcileDriverDeps,
) ([]resources.ProjectorRegistration, error) {
	if deps.LoopCatalog == nil {
		return registrations, nil
	}
	return appendTypedProjectorRegistration(
		registrations,
		deps.CodecRegistry,
		looppkg.ResourceKind,
		newLoopProjector(deps.LoopCatalog),
	)
}

func newLoopSourceSyncer(
	store resources.Store[looppkg.ResourceSpec],
	codec resources.KindCodec[looppkg.ResourceSpec],
	actor resources.MutationActor,
	logger *slog.Logger,
	trigger func(context.Context, resources.ResourceKind, resources.ReconcileReason) error,
	providers ...loopDeclarationProvider,
) loopResourcePublisher {
	if store == nil || codec == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &loopSourceSyncer{
		store:     store,
		codec:     codec,
		actor:     actor,
		logger:    logger,
		trigger:   trigger,
		providers: append([]loopDeclarationProvider(nil), providers...),
	}
}

func (d *Daemon) newLoopPublisher(
	state *bootState,
	registry *extensionpkg.Registry,
) (loopResourcePublisher, error) {
	if state == nil || state.resourceKernel == nil || state.resourceCodecs == nil {
		return nil, nil
	}
	codec, err := resources.ResolveCodec[looppkg.ResourceSpec](state.resourceCodecs, looppkg.ResourceKind)
	if err != nil {
		return nil, err
	}
	store, err := resources.NewStore[looppkg.ResourceSpec](resourceRawStore(state.resourceKernel), codec)
	if err != nil {
		return nil, err
	}
	var profiles extensionProfileCatalog
	if state.deps.Profiles != nil {
		profiles = state.deps.Profiles
	}
	publisher := newLoopSourceSyncer(
		store,
		codec,
		loopSyncActor(),
		state.logger,
		func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
			if state.resourceReconcile == nil {
				return nil
			}
			_, err := state.resourceReconcile.Trigger(ctx, kind, reason)
			return err
		},
		daemonLoopDeclarationProvider(d.homePaths, state.registry, state.workspaceResolver, state.logger),
		extensionLoopDeclarationProvider(
			registry,
			state.currentExtensionRuntime,
			profiles,
		),
	)
	if syncer, ok := publisher.(*loopSourceSyncer); ok {
		syncer.held = state.heldSources
	}
	return publisher, nil
}

func loopSyncActor() resources.MutationActor {
	return resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   "loop-sync",
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   "loop-sync",
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}
}

func (s *loopSourceSyncer) Sync(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("daemon: loop sync context is required")
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	desired, held, projectionErr := s.desiredLoops(ctx)
	if projectionErr != nil && !isExtensionProjectionError(projectionErr) {
		return projectionErr
	}
	changed, err := s.syncLoops(ctx, desired, held)
	if err != nil {
		return err
	}
	if changed && s.trigger != nil {
		if err := s.trigger(ctx, looppkg.ResourceKind, resources.ReconcileReasonWrite); err != nil {
			return err
		}
	}
	return projectionErr
}

type desiredLoopResource struct {
	id      string
	scope   resources.ResourceScope
	owner   *resources.ResourceOwner
	spec    looppkg.ResourceSpec
	encoded []byte
}

// An isolated extension error comes with the complete healthy set.
func (s *loopSourceSyncer) desiredLoops(
	ctx context.Context,
) (map[string]desiredLoopResource, heldSources, error) {
	desired := make(map[string]desiredLoopResource)
	var held heldSources
	var projectionErr error
	for _, provider := range s.providers {
		if provider == nil {
			continue
		}
		items, err := provider(ctx)
		if err != nil && !isExtensionProjectionError(err) {
			return nil, nil, err
		}
		projectionErr = joinExtensionProjectionErrors(projectionErr, err)
		held = append(held, items.held...)
		for idx := range items.loops {
			item := &items.loops[idx]
			if items.held.leavesOut(item.scope, item.owner) {
				continue
			}
			spec, encoded, err := validateAndEncodeLoop(ctx, s.codec, item.scope, item.spec)
			if err == nil {
				err = checkPublishedSpecSize(encoded)
			}
			if err != nil {
				invalid, err := heldInvalidItem(ctx, heldSource{
					kind: heldSourceLoop, name: item.spec.Name, path: item.spec.FilePath, scope: item.scope,
				}, item.owner, err)
				if err != nil {
					return nil, nil, err
				}
				held = append(held, invalid)
				continue
			}
			id := managedPublicationID(loopManagedIDPrefix, item.scope.Normalize(), item.sourceKey, encoded, item.owner)
			desired[id] = desiredLoopResource{
				id:      id,
				scope:   item.scope.Normalize(),
				owner:   item.owner,
				spec:    spec,
				encoded: encoded,
			}
		}
	}
	s.held.report(ctx, "loops", slices.Concat(held, heldExtensions(projectionErr)))
	projectionErr = joinExtensionProjectionErrors(projectionErr, held.extensionError())
	return desired, slices.Concat(held, heldExtensions(projectionErr)), projectionErr
}

func (s *loopSourceSyncer) syncLoops(
	ctx context.Context,
	desired map[string]desiredLoopResource,
	held heldSources,
) (bool, error) {
	source := s.actor.Source
	current, err := s.store.List(ctx, s.actor, resources.ResourceFilter{
		Kind:   looppkg.ResourceKind,
		Source: &source,
	})
	if err != nil {
		return false, fmt.Errorf("daemon: list managed loops: %w", err)
	}
	currentByID := make(map[string]resources.Record[looppkg.ResourceSpec], len(current))
	for _, record := range current {
		currentByID[record.ID] = record
	}

	changed := false
	for id, desiredLoop := range desired {
		existing, ok := currentByID[id]
		if ok && s.sameLoop(existing, desiredLoop.scope, desiredLoop.owner, desiredLoop.encoded) {
			delete(currentByID, id)
			continue
		}
		expectedVersion := int64(0)
		if ok {
			expectedVersion = existing.Version
		}
		if _, err := s.store.Put(ctx, s.actor, resources.Draft[looppkg.ResourceSpec]{
			ID:              desiredLoop.id,
			Scope:           desiredLoop.scope,
			Owner:           desiredLoop.owner,
			ExpectedVersion: expectedVersion,
			Spec:            desiredLoop.spec,
		}); err != nil {
			return false, fmt.Errorf("daemon: sync loop %q: %w", id, err)
		}
		changed = true
		delete(currentByID, id)
	}
	for _, stale := range currentByID {
		if held.keepsLoop(stale.Scope, stale.Owner, stale.Spec.Name) {
			continue
		}
		if err := s.store.Delete(ctx, s.actor, stale.ID, stale.Version); err != nil {
			return false, fmt.Errorf("daemon: delete stale loop %q: %w", stale.ID, err)
		}
		changed = true
	}
	return changed, nil
}

func (s *loopSourceSyncer) sameLoop(
	record resources.Record[looppkg.ResourceSpec],
	scope resources.ResourceScope,
	owner *resources.ResourceOwner,
	encoded []byte,
) bool {
	if record.Scope != scope {
		return false
	}
	if record.Owner.Normalize() != managedDraftOwner(s.actor, owner) ||
		record.Source.Normalize() != s.actor.Source.Normalize() {
		return false
	}
	currentEncoded, err := s.codec.Encode(record.Spec)
	if err != nil {
		return false
	}
	return bytes.Equal(currentEncoded, encoded)
}
