package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	registrypkg "github.com/compozy/compozy/internal/registry"
	"github.com/compozy/compozy/internal/store"
)

func extensionEventSummaryStore(writer extensionLifecycleEventWriter) extensionLifecycleEventWriter {
	if writer == nil {
		return nil
	}
	return writer
}

func (s *daemonExtensionService) List(ctx context.Context) ([]contract.ExtensionPayload, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	infos, err := s.registry.List()
	if err != nil {
		return nil, err
	}

	items := make([]contract.ExtensionPayload, 0, len(infos))
	for infoIndex := range infos {
		item, err := s.Status(ctx, infos[infoIndex].Name)
		if errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *daemonExtensionService) Provenance(
	ctx context.Context,
	name string,
) (contract.ExtensionProvenancePayload, error) {
	if err := s.checkReady(); err != nil {
		return contract.ExtensionProvenancePayload{}, err
	}
	payload, err := s.Status(ctx, name)
	if err != nil {
		return contract.ExtensionProvenancePayload{}, err
	}
	if payload.Provenance == nil {
		return contract.ExtensionProvenancePayload{}, extensionpkg.ErrExtensionNotFound
	}
	return *payload.Provenance, nil
}

func (s *daemonExtensionService) Status(ctx context.Context, name string) (contract.ExtensionPayload, error) {
	if err := s.checkReady(); err != nil {
		return contract.ExtensionPayload{}, err
	}

	ext, err := s.lookup(name)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	if projector, ok := s.runtime.(profiledExtensionRuntime); ok {
		ext, _, err = projector.ProjectForProfile(
			ctx,
			extensionpkg.GlobalInstanceKey(name),
			extensionDefaultProfileLens(),
		)
		if err != nil {
			return contract.ExtensionPayload{}, err
		}
	}
	return s.payloadFromExtension(ctx, ext, extensionDefaultProfileLens())
}

// reload publishes a manager-wide refresh for operations without a selected package.
func (s *daemonExtensionService) reload(ctx context.Context) error {
	if s.runtime == nil {
		return nil
	}

	reloadErr := s.runtime.Reload(ctx)
	return errors.Join(reloadErr, s.syncReloadedExtensionConsumers(ctx))
}

// Target failures and consumer synchronization failures abort mutations; unrelated activation failures do not.
func (s *daemonExtensionService) reloadExtensions(ctx context.Context, names ...string) error {
	if runtime, ok := s.runtime.(interface {
		ReloadForExtensions(context.Context, []string) error
	}); ok {
		return errors.Join(
			runtime.ReloadForExtensions(ctx, names),
			s.syncReloadedExtensionConsumers(ctx, names...),
		)
	}
	return s.reload(ctx)
}

func (s *daemonExtensionService) reloadExtensionProfile(
	ctx context.Context, name, profileID string, enabled bool,
) error {
	if runtime, ok := s.runtime.(interface {
		ReloadForExtensionProfile(context.Context, string, string, bool) error
	}); ok {
		return errors.Join(
			runtime.ReloadForExtensionProfile(ctx, name, profileID, enabled),
			s.syncReloadedExtensionConsumers(ctx, name),
		)
	}
	return s.reloadExtensions(ctx, name)
}

// syncReloadedExtensionConsumers publishes the resources after a reload. A reload that started
// completes even when its request or its rollback limit ends. The consumers must follow the new
// runtime state, so their synchronization has its own limit.
func (s *daemonExtensionService) syncReloadedExtensionConsumers(ctx context.Context, names ...string) error {
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), extensionConsumerSyncTimeout)
	defer cancel()
	return s.syncExtensionConsumers(syncCtx, names...)
}

// syncExtensionConsumers publishes the resources again. With names, only the failures of these
// extensions are an error: another broken extension must not abort the change of a healthy one.
func (s *daemonExtensionService) syncExtensionConsumers(ctx context.Context, names ...string) error {
	const waitError = "daemon: wait for extension consumer sync: %w"
	if err := ctx.Err(); err != nil {
		return fmt.Errorf(waitError, err)
	}

	gate := s.extensionConsumerSyncGate()
	select {
	case <-ctx.Done():
		return fmt.Errorf(waitError, ctx.Err())
	case <-gate:
	}
	defer func() {
		gate <- struct{}{}
	}()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf(waitError, err)
	}

	var syncErr error
	if s.agentSkill != nil {
		syncErr = errors.Join(syncErr, projectionErrorFor(s.agentSkill.Sync(ctx), names))
	}
	if s.hookBinds != nil {
		syncErr = errors.Join(syncErr, s.hookBinds.Sync(ctx))
	}
	if s.toolMCP != nil {
		syncErr = errors.Join(syncErr, projectionErrorFor(s.toolMCP.Sync(ctx), names))
	}
	if s.loops != nil {
		syncErr = errors.Join(syncErr, projectionErrorFor(s.loops.Sync(ctx), names))
	}
	if s.extensionKit != nil {
		syncErr = errors.Join(syncErr, projectionErrorFor(s.extensionKit.Sync(ctx), names))
	}
	return syncErr
}

func (s *daemonExtensionService) lookup(name string) (*extensionpkg.Extension, error) {
	return loadExtensionSnapshot(s.registry, s.runtime, s.logger, name)
}

func loadExtensionSnapshot(
	registry *extensionpkg.Registry,
	runtime extensionRuntime,
	logger *slog.Logger,
	name string,
) (*extensionpkg.Extension, error) {
	if registry == nil {
		return nil, errors.New("daemon: extension registry is required")
	}

	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, errors.New("extension: extension name is required")
	}

	if runtime != nil {
		ext, err := runtime.Get(trimmed)
		if err == nil {
			populateExtensionManifest(logger, ext)
			return ext, nil
		}
		if !errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			return nil, err
		}
	}

	if _, err := registry.ResolveInstallation(context.Background(), trimmed, extensionpkg.InstallationScope{
		ProfileID: store.DefaultProfileID,
	}); err != nil {
		return nil, err
	}

	info, err := registry.Get(trimmed)
	if err != nil {
		return nil, err
	}

	ext := &extensionpkg.Extension{
		Info: *info,
		Status: extensionpkg.ExtensionStatus{
			Name:    info.Name,
			Version: info.Version,
			Source:  info.Source,
			Enabled: info.Enabled,
		},
	}
	populateExtensionManifest(logger, ext)
	return ext, nil
}

func populateExtensionManifest(logger *slog.Logger, ext *extensionpkg.Extension) {
	if ext == nil || ext.Manifest != nil || strings.TrimSpace(ext.Info.ManifestPath) == "" {
		return
	}

	manifest, err := extensionpkg.LoadInstalledManifest(&ext.Info)
	if err != nil {
		if logger != nil {
			logger.Debug(
				"daemon: load extension manifest for status failed",
				"path",
				ext.Info.ManifestPath,
				"error",
				err,
			)
		}
		return
	}
	ext.Manifest = manifest
}

func (s *daemonExtensionService) payloadFromExtension(
	ctx context.Context,
	ext *extensionpkg.Extension,
	profile extensionpkg.ProfileLens,
) (contract.ExtensionPayload, error) {
	now := time.Now().UTC()
	if s.now != nil {
		now = s.now()
	}
	payload := extensionpkg.DescribeExtensionForProfile(ext, s.runtime != nil, now, profile.Name)
	if ext == nil {
		return payload, nil
	}
	profile.ID = strings.TrimSpace(profile.ID)
	profile.Name = strings.TrimSpace(profile.Name)
	if profile.ID == "" || profile.Name == "" {
		return contract.ExtensionPayload{}, errors.New("daemon: extension payload profile id and name are required")
	}
	payload.Profile = profile.Name
	if err := s.populateExtensionInstallationProfile(ctx, &payload, profile.ID); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if s.runtime == nil {
		contents, err := extensionpkg.InspectPackageContents(ctx, ext, profile.Name)
		if err != nil {
			return contract.ExtensionPayload{}, err
		}
		payload.Contents = contents
	}
	key := extensionpkg.InstanceKey{Name: ext.Info.Name, WorkspaceID: ext.Status.WorkspaceID}.Normalize()
	if s.envBindings != nil {
		bindings, err := s.envBindings.ResolveEnvBindings(ctx, key.Name, profile.ID, key.WorkspaceID)
		if err != nil {
			return contract.ExtensionPayload{}, fmt.Errorf("daemon: list extension secret bindings for status: %w", err)
		}
		boundDeclared := make(map[string]struct{}, len(bindings))
		declared := make(map[string]struct{}, len(payload.RequiresEnv))
		for _, name := range payload.RequiresEnv {
			declared[strings.TrimSpace(name)] = struct{}{}
		}
		for _, binding := range bindings {
			name := strings.TrimSpace(binding.EnvName)
			payload.BoundEnvKeys = append(payload.BoundEnvKeys, name)
			if _, ok := declared[name]; ok {
				boundDeclared[name] = struct{}{}
			}
		}
		slices.Sort(payload.BoundEnvKeys)
		missing := make([]string, 0, len(payload.MissingEnv))
		for _, name := range payload.MissingEnv {
			if _, bound := boundDeclared[strings.TrimSpace(name)]; !bound {
				missing = append(missing, name)
			}
		}
		payload.MissingEnv = missing
	}
	if err := s.populateExtensionInputStatus(ctx, ext, profile.ID, &payload); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := s.populateExtensionDependencyStatus(ctx, ext, profile.ID, &payload); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := s.populateExtensionMCPDetails(ctx, key, profile, &payload); err != nil {
		return contract.ExtensionPayload{}, err
	}
	payload.Diagnostics = append(payload.Diagnostics, extensionMCPHealthDiagnostics(s.mcpRuntimeHealth, ext)...)
	if err := s.enrichExtensionProfilePayload(ctx, &payload, ext.Manifest); err != nil {
		return contract.ExtensionPayload{}, err
	}
	return payload, nil
}

func extensionDefaultProfileLens() extensionpkg.ProfileLens {
	return extensionpkg.ProfileLens{ID: store.DefaultProfileID, Name: daemonDefaultProfileName}
}

func (s *daemonExtensionService) marketplaceSourceLoader() extensionpkg.MarketplaceSourceLoader {
	return func(ctx context.Context) ([]registrypkg.Source, error) {
		loader := s.marketplaceLoader
		if loader == nil {
			loader = s.defaultDaemonExtensionMarketplaceSourceLoader
		}
		return loader(ctx, s.marketplaceConfig())
	}
}

func (s *daemonExtensionService) checkReady() error {
	if s == nil {
		return errors.New("daemon: extension service is required")
	}
	if s.registry == nil {
		return errors.New("daemon: extension registry is required")
	}
	return nil
}

func validateExtensionWriteActor(actor actorpkg.Context) error {
	if err := actor.Validate(); err != nil {
		return err
	}
	if !actor.Authority.Write {
		return actorpkg.ErrPermissionDenied
	}
	return nil
}

// validateExtensionPermanentRemovalActor keeps permanent removal with operator sessions (Q5 a).
// Agent-session callers carry no operator scope, so they are denied here.
func validateExtensionPermanentRemovalActor(actor actorpkg.Context) error {
	if err := validateExtensionWriteActor(actor); err != nil {
		return err
	}
	if !actor.Scope.Operator {
		return actorpkg.ErrPermissionDenied
	}
	return nil
}

func extensionInstalledBy(actor actorpkg.Context) string {
	actorKind := strings.TrimSpace(string(actor.Actor.Kind.Normalize()))
	actorRef := strings.TrimSpace(actor.Actor.Ref)
	if actorKind == "" {
		return actorRef
	}
	if actorRef == "" {
		return actorKind
	}
	return actorKind + ":" + actorRef
}

func extensionUpdatePayload(value extensionpkg.MarketplaceUpdateResult) contract.ManagedExtensionUpdatePayload {
	return contract.ManagedExtensionUpdatePayload{
		Name:           value.Name,
		Slug:           value.Slug,
		Registry:       value.Registry,
		CurrentVersion: value.CurrentVersion,
		LatestVersion:  value.LatestVersion,
		Path:           value.Path,
		Status:         value.Status,
		Warnings:       append([]contract.DiagnosticItem(nil), value.Warnings...),
		Error:          value.Error,
	}
}
