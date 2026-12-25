package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/windowmanager"
)

type extensionKitResourcePublisher interface {
	Sync(context.Context) error
}

type extensionKitSourceSyncer struct {
	jobs         resources.Store[automationpkg.Job]
	jobCodec     resources.KindCodec[automationpkg.Job]
	triggers     resources.Store[automationpkg.Trigger]
	triggerCodec resources.KindCodec[automationpkg.Trigger]
	layouts      resources.Store[windowmanager.LayoutResource]
	layoutCodec  resources.KindCodec[windowmanager.LayoutResource]
	actor        resources.MutationActor
	registry     *extensionpkg.Registry
	runtime      func() extensionRuntime
	profiles     extensionProfileCatalog
	logger       *slog.Logger
	held         *heldSourceTracker
	trigger      func(context.Context, resources.ResourceKind, resources.ReconcileReason) error
}

func (d *Daemon) newExtensionKitResourcePublisher(
	state *bootState,
	registry *extensionpkg.Registry,
) (extensionKitResourcePublisher, error) {
	if state == nil || state.resourceKernel == nil || state.resourceCodecs == nil {
		return nil, nil
	}
	jobCodec, jobStore, err := state.resolveDaemonResourceStore[automationpkg.Job](
		automationpkg.JobResourceKind,
		"extension automation job",
	)
	if err != nil {
		return nil, err
	}
	triggerCodec, triggerStore, err := state.resolveDaemonResourceStore[automationpkg.Trigger](
		automationpkg.TriggerResourceKind,
		"extension automation trigger",
	)
	if err != nil {
		return nil, err
	}
	layoutCodec, layoutStore, err := state.resolveDaemonResourceStore[windowmanager.LayoutResource](
		windowmanager.WindowLayoutResourceKind,
		"extension window layout",
	)
	if err != nil {
		return nil, err
	}
	var profiles extensionProfileCatalog
	if state.deps.Profiles != nil {
		profiles = state.deps.Profiles
	}
	return &extensionKitSourceSyncer{
		jobs: jobStore, jobCodec: jobCodec,
		triggers: triggerStore, triggerCodec: triggerCodec,
		layouts: layoutStore, layoutCodec: layoutCodec,
		actor: extensionKitSyncActor(), registry: registry, runtime: state.currentExtensionRuntime,
		profiles: profiles,
		logger:   state.logger,
		held:     state.heldSources,
		trigger: func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
			if state.resourceReconcile == nil {
				return nil
			}
			_, err := state.resourceReconcile.Trigger(ctx, kind, reason)
			return err
		},
	}, nil
}

func extensionKitSyncActor() resources.MutationActor {
	return resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   "extension-kit-sync",
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   "extension-kit-sync",
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}
}

func (s *extensionKitSourceSyncer) Sync(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("daemon: extension kit sync context is required")
	}
	jobs, triggers, layouts, projectionErr := s.desired(ctx)
	if projectionErr != nil && !isExtensionProjectionError(projectionErr) {
		return projectionErr
	}
	// The automation runtime deletes the enabled state that a person set when its job or trigger
	// disappears, so an extension that does not load keeps its published records.
	held := heldExtensions(projectionErr)
	s.held.report(ctx, "extension kits", held)
	jobChanged, err := syncManagedResources(
		ctx, s.actor, s.jobs, s.jobCodec, jobs,
		"extension automation job", held...,
	)
	if err != nil {
		return err
	}
	triggerChanged, err := syncManagedResources(
		ctx, s.actor, s.triggers, s.triggerCodec, triggers,
		"extension automation trigger", held...,
	)
	if err != nil {
		return err
	}
	layoutChanged, err := syncManagedResources(
		ctx,
		s.actor,
		s.layouts,
		s.layoutCodec,
		layouts,
		"extension window layout",
		held...,
	)
	if err != nil {
		return err
	}
	for _, changed := range []struct {
		value bool
		kind  resources.ResourceKind
	}{
		{value: jobChanged, kind: automationpkg.JobResourceKind},
		{value: triggerChanged, kind: automationpkg.TriggerResourceKind},
		{value: layoutChanged, kind: windowmanager.WindowLayoutResourceKind},
	} {
		if changed.value && s.trigger != nil {
			if err := s.trigger(ctx, changed.kind, resources.ReconcileReasonWrite); err != nil {
				return err
			}
		}
	}
	return projectionErr
}

// An isolated extension error comes with the complete healthy set.
func (s *extensionKitSourceSyncer) desired(
	ctx context.Context,
) (
	map[string]managedResourceValue[automationpkg.Job],
	map[string]managedResourceValue[automationpkg.Trigger],
	map[string]managedResourceValue[windowmanager.LayoutResource],
	error,
) {
	jobs := make(map[string]managedResourceValue[automationpkg.Job])
	triggers := make(map[string]managedResourceValue[automationpkg.Trigger])
	layouts := make(map[string]managedResourceValue[windowmanager.LayoutResource])
	if s.registry == nil || s.runtime == nil {
		return jobs, triggers, layouts, nil
	}
	manager := s.runtime()
	if manager == nil {
		return jobs, triggers, layouts, nil
	}
	var snapshots []scopedExtensionResourceSnapshot
	var err error
	if s.profiles != nil {
		snapshots, err = extensionResourceSnapshotsForProfiles(
			ctx, s.registry, manager, s.profiles,
		)
	} else {
		snapshots, err = extensionResourceSnapshots(s.registry, manager, s.logger)
	}
	if err != nil && !isExtensionProjectionError(err) {
		return nil, nil, nil, err
	}
	var failures []error
	for _, snapshot := range snapshots {
		ext := snapshot.extension
		if ext == nil || ext.Manifest == nil || !ext.Status.Registered {
			continue
		}
		for _, itemErr := range s.collectDesiredExtensionKitResources(
			ctx,
			ext,
			snapshot.scope,
			snapshot.profileID,
			jobs,
			triggers,
			layouts,
		) {
			failures = append(failures, &extensionResourceError{extension: ext.Info.Name, err: itemErr})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	return jobs, triggers, layouts, joinExtensionProjectionErrors(err, newExtensionProjectionError(failures))
}

// collectDesiredExtensionKitResources returns one error for each invalid item and adds the others.
func (s *extensionKitSourceSyncer) collectDesiredExtensionKitResources(
	ctx context.Context,
	ext *extensionpkg.Extension,
	scope resources.ResourceScope,
	profileID string,
	jobs map[string]managedResourceValue[automationpkg.Job],
	triggers map[string]managedResourceValue[automationpkg.Trigger],
	layouts map[string]managedResourceValue[windowmanager.LayoutResource],
) []error {
	owner := extensionOwner(ext.Info.Name)
	var failures []error
	for _, job := range ext.AutomationJobs {
		job = bindExtensionJobScope(job, scope, profileID)
		value, encoded, err := validateAndEncodeResource(ctx, s.jobCodec, scope, job)
		if err != nil {
			failures = append(failures, fmt.Errorf(
				"daemon: validate extension %q job %q: %w",
				ext.Info.Name,
				job.Name,
				err,
			))
			continue
		}
		resourceID := value.ID
		if strings.TrimSpace(resourceID) == "" {
			failures = append(failures, fmt.Errorf(
				"daemon: extension %q job %q has an empty resource ID",
				ext.Info.Name,
				job.Name,
			))
			continue
		}
		id := managedPublicationID("", scope, resourceID, encoded, owner)
		jobs[id] = managedResourceValue[automationpkg.Job]{
			id: id, scope: scope, owner: owner, spec: value, encoded: encoded,
		}
	}
	for _, trigger := range ext.AutomationTriggers {
		trigger = bindExtensionTriggerScope(trigger, scope, profileID)
		value, encoded, err := validateAndEncodeResource(ctx, s.triggerCodec, scope, trigger)
		if err != nil {
			failures = append(failures, fmt.Errorf(
				"daemon: validate extension %q trigger %q: %w",
				ext.Info.Name,
				trigger.Name,
				err,
			))
			continue
		}
		resourceID := value.ID
		if strings.TrimSpace(resourceID) == "" {
			failures = append(failures, fmt.Errorf(
				"daemon: extension %q trigger %q has an empty resource ID",
				ext.Info.Name,
				trigger.Name,
			))
			continue
		}
		id := managedPublicationID("", scope, resourceID, encoded, owner)
		triggers[id] = managedResourceValue[automationpkg.Trigger]{
			id: id, scope: scope, owner: owner, spec: value, encoded: encoded,
		}
	}
	return append(failures, s.collectDesiredExtensionLayouts(ctx, ext, scope, layouts)...)
}

func (s *extensionKitSourceSyncer) collectDesiredExtensionLayouts(
	ctx context.Context,
	ext *extensionpkg.Extension,
	scope resources.ResourceScope,
	layouts map[string]managedResourceValue[windowmanager.LayoutResource],
) []error {
	owner := extensionOwner(ext.Info.Name)
	var failures []error
	for _, layout := range ext.Layouts {
		id := "extension/" + ext.Info.Name + "/window_layout/" + strings.TrimSpace(layout.ID)
		publicationID := managedPublicationID("", scope, id, nil, owner)
		materialized := windowmanager.CloneLayoutResource(layout)
		materialized.ID = publicationID
		value, encoded, err := validateAndEncodeResource(ctx, s.layoutCodec, scope, materialized)
		if err != nil {
			failures = append(failures, fmt.Errorf(
				"daemon: validate extension %q layout %q: %w",
				ext.Info.Name,
				layout.ID,
				err,
			))
			continue
		}
		layouts[publicationID] = managedResourceValue[windowmanager.LayoutResource]{
			id: publicationID, scope: scope, owner: owner, spec: value, encoded: encoded,
		}
	}
	return failures
}

func bindExtensionJobScope(
	job automationpkg.Job,
	scope resources.ResourceScope,
	profileID string,
) automationpkg.Job {
	normalized := scope.Normalize()
	if normalized.Kind == resources.ResourceScopeKindWorkspace {
		job.Scope = automationpkg.AutomationScopeWorkspace
		job.WorkspaceID = normalized.ID
	}
	if normalized.Kind == resources.ResourceScopeKindWorkspaceProfile {
		workspaceID, _, _ := strings.Cut(normalized.ID, "@pf:")
		job.Scope = automationpkg.AutomationScopeWorkspace
		job.WorkspaceID = workspaceID
	}
	if normalized.Kind == resources.ResourceScopeKindProfile ||
		normalized.Kind == resources.ResourceScopeKindWorkspaceProfile {
		job.ProfileID = strings.TrimSpace(profileID)
	}
	return job
}

func bindExtensionTriggerScope(
	trigger automationpkg.Trigger,
	scope resources.ResourceScope,
	profileID string,
) automationpkg.Trigger {
	normalized := scope.Normalize()
	if normalized.Kind == resources.ResourceScopeKindWorkspace {
		trigger.Scope = automationpkg.AutomationScopeWorkspace
		trigger.WorkspaceID = normalized.ID
	}
	if normalized.Kind == resources.ResourceScopeKindWorkspaceProfile {
		workspaceID, _, _ := strings.Cut(normalized.ID, "@pf:")
		trigger.Scope = automationpkg.AutomationScopeWorkspace
		trigger.WorkspaceID = workspaceID
	}
	if normalized.Kind == resources.ResourceScopeKindProfile ||
		normalized.Kind == resources.ResourceScopeKindWorkspaceProfile {
		trigger.ProfileID = strings.TrimSpace(profileID)
	}
	return trigger
}
