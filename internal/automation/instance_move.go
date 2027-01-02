package automation

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
)

type MoveDefinitions struct {
	Jobs     []storedJob
	Triggers []Trigger
}

func (m *Manager) ExportMoveDefinitions(
	ctx context.Context,
	jobs, triggers []string,
	enabled map[string]bool,
) (MoveDefinitions, error) {
	var out MoveDefinitions
	for _, id := range jobs {
		job, err := m.GetJob(ctx, id)
		if err != nil {
			return out, err
		}
		if job.Source != JobSourceDynamic {
			return out, ErrDefinitionReadOnly
		}
		job.Enabled = enabled[id]
		out.Jobs = append(
			out.Jobs,
			storedJob{Job: job, AuthorInstance: job.AuthorInstanceID(), Words: job.AuthorWordsJSON()},
		)
	}
	for _, id := range triggers {
		tr, err := m.GetTrigger(ctx, id)
		if err != nil {
			return out, err
		}
		if tr.Source != JobSourceDynamic {
			return out, ErrDefinitionReadOnly
		}
		tr.Enabled = enabled[id]
		tr.WebhookID, tr.EndpointSlug, tr.WebhookSecretRef = "", "", ""
		out.Triggers = append(out.Triggers, tr)
	}
	return out, nil
}

func moveTarget(x *instancemove.Transfer, profile, workspace, name, scope string) bool {
	if scope == string(AutomationScopeGlobal) {
		workspace = ""
	}
	return profile == x.Source.ProfileID && workspace == x.Source.WorkspaceID && name == x.AgentName
}

func (defs *MoveDefinitions) ValidateMove(x *instancemove.Transfer, jobs, triggers []string) error {
	var actualJobs, actualTriggers []string
	for i := range defs.Jobs {
		j := &defs.Jobs[i]
		if j.Source != JobSourceDynamic || j.TargetKind != TargetKindAgentInstance || j.ID == "" ||
			!moveTarget(x, j.ProfileID, j.WorkspaceID, j.AgentName, j.TargetInstanceScope) {
			return ErrDefinitionReadOnly
		}
		actualJobs = append(actualJobs, j.ID)
	}
	for i := range defs.Triggers {
		t := &defs.Triggers[i]
		if t.Source != JobSourceDynamic || t.TargetKind != TargetKindAgentInstance || t.ID == "" ||
			t.WebhookID != "" || t.EndpointSlug != "" || t.WebhookSecretRef != "" ||
			!moveTarget(x, t.ProfileID, t.WorkspaceID, t.AgentName, t.TargetInstanceScope) {
			return ErrDefinitionReadOnly
		}
		actualTriggers = append(actualTriggers, t.ID)
	}
	if !slices.Equal(jobs, actualJobs) || !slices.Equal(triggers, actualTriggers) {
		return ErrDefinitionReadOnly
	}
	return nil
}

func (m *Manager) ImportMoveDefinitions(
	ctx context.Context,
	x *instancemove.Transfer,
	defs *MoveDefinitions,
	previous []model.MoveResource,
) (map[string]string, error) {
	revisions := map[string]string{}
	if len(defs.Jobs)+len(defs.Triggers)+len(previous) == 0 {
		return revisions, nil
	}
	if !m.resourceDefinitionsEnabled() {
		return nil, ErrDefinitionReadOnly
	}
	if err := m.reconcileMoveDeletions(ctx, x, defs, previous, true); err != nil {
		return nil, err
	}
	scope := AutomationScopeGlobal
	if x.Target.WorkspaceID != "" {
		scope = AutomationScopeWorkspace
	}
	actor := m.resourceActorForSource(JobSourceDynamic)
	for i := range defs.Jobs {
		j := &defs.Jobs[i]
		j.ProfileID, j.WorkspaceID, j.Scope = x.Target.ProfileID, x.Target.WorkspaceID, scope
		j.SetAuthorEvidence(j.AuthorInstance, j.Words)
		if j.TargetInstanceScope == x.Source.WorkspaceID {
			j.TargetInstanceScope = x.Target.WorkspaceID
		}
		version, err := m.localMoveJobVersion(ctx, x, &j.Job)
		if err != nil {
			return nil, err
		}
		_, err = m.jobResources.Put(
			ctx,
			actor,
			resources.Draft[Job]{ID: j.ID, Scope: ResourceScopeForAutomation(j.Scope, j.WorkspaceID),
				ExpectedVersion: version, Spec: j.Job},
		)
		if err != nil {
			return nil, err
		}
		revisions[j.ID] = actRevision(j.Job)
	}
	for i := range defs.Triggers {
		t := cloneTrigger(defs.Triggers[i])
		old, err := m.localMoveTrigger(ctx, x, &t)
		if err != nil {
			return nil, err
		}
		t.ProfileID, t.WorkspaceID, t.Scope = x.Target.ProfileID, x.Target.WorkspaceID, scope
		if t.TargetInstanceScope == x.Source.WorkspaceID {
			t.TargetInstanceScope = x.Target.WorkspaceID
		}
		if err := bindMoveWebhook(&t, &old.Spec); err != nil {
			return nil, err
		}
		_, err = m.triggerResources.Put(
			ctx,
			actor,
			resources.Draft[Trigger]{ID: t.ID, Scope: ResourceScopeForAutomation(t.Scope, t.WorkspaceID),
				ExpectedVersion: old.Version, Spec: t},
		)
		if err != nil {
			return nil, err
		}
	}
	return revisions, m.ReconcileProfileAutomations(ctx, x.Target.ProfileID)
}

// AdmitMoveDefinitions rejects collisions before the source reserves a generation.
func (m *Manager) AdmitMoveDefinitions(
	ctx context.Context, x *instancemove.Transfer, defs *MoveDefinitions, previous []model.MoveResource,
) error {
	if !m.resourceDefinitionsEnabled() {
		return ErrDefinitionReadOnly
	}
	for i := range defs.Jobs {
		if _, err := m.localMoveJobVersion(ctx, x, &defs.Jobs[i].Job); err != nil {
			return err
		}
	}
	for i := range defs.Triggers {
		if _, err := m.localMoveTrigger(ctx, x, &defs.Triggers[i]); err != nil {
			return err
		}
	}
	return m.reconcileMoveDeletions(ctx, x, defs, previous, false)
}

func (m *Manager) localMoveJobVersion(ctx context.Context, x *instancemove.Transfer, incoming *Job) (int64, error) {
	old, err := m.jobResources.Get(ctx, m.resourceActor, incoming.ID)
	if errors.Is(err, resources.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	j := &old.Spec
	if j.Source != JobSourceDynamic || j.TargetKind != TargetKindAgentInstance ||
		j.ProfileID != x.Target.ProfileID || j.WorkspaceID != x.Target.WorkspaceID || j.AgentName != x.AgentName ||
		j.AgentName != incoming.AgentName || j.TargetKind != incoming.TargetKind {
		return 0, ErrDefinitionReadOnly
	}
	return old.Version, nil
}

func (m *Manager) localMoveTrigger(
	ctx context.Context, x *instancemove.Transfer, incoming *Trigger,
) (resources.Record[Trigger], error) {
	old, err := m.triggerResources.Get(ctx, m.resourceActor, incoming.ID)
	if errors.Is(err, resources.ErrNotFound) {
		return resources.Record[Trigger]{}, nil
	}
	if err != nil {
		return old, err
	}
	t := &old.Spec
	if t.Source != JobSourceDynamic || t.TargetKind != TargetKindAgentInstance ||
		t.ProfileID != x.Target.ProfileID || t.WorkspaceID != x.Target.WorkspaceID || t.AgentName != x.AgentName ||
		t.AgentName != incoming.AgentName || t.TargetKind != incoming.TargetKind ||
		(t.Event == triggerEventWebhook) != (incoming.Event == triggerEventWebhook) {
		return old, ErrDefinitionReadOnly
	}
	return old, nil
}

func bindMoveWebhook(next, local *Trigger) error {
	if next.Event != triggerEventWebhook {
		return nil
	}
	if local.Event == triggerEventWebhook {
		next.WebhookID, next.EndpointSlug = local.WebhookID, local.EndpointSlug
		next.WebhookSecretRef = local.WebhookSecretRef
		return nil
	}
	// A move preserves the trigger ID. Use fresh local entropy for the address and an empty vault slot.
	slug, err := store.NewID("")
	if err != nil {
		return err
	}
	next.EndpointSlug = slug
	next.WebhookID = stableConfigID(webhookResourcePrefix, slug)
	next.WebhookSecretRef = movedWebhookSecretRef(next)
	return nil
}

// Admission checks the local versions before reservation. Activation repeats the check and deletes by version.
func (m *Manager) reconcileMoveDeletions(ctx context.Context, x *instancemove.Transfer, defs *MoveDefinitions,
	previous []model.MoveResource, apply bool) error {
	incoming := map[resources.ResourceKind]map[string]bool{JobResourceKind: {}, TriggerResourceKind: {}}
	for i := range defs.Jobs {
		incoming[JobResourceKind][defs.Jobs[i].ID] = true
	}
	for i := range defs.Triggers {
		incoming[TriggerResourceKind][defs.Triggers[i].ID] = true
	}
	for _, item := range previous {
		kind := resources.ResourceKind(item.Kind)
		if incoming[kind][item.ID] {
			continue
		}
		var err error
		switch kind {
		case JobResourceKind:
			err = m.retireMovedJob(ctx, x, item, apply)
		case TriggerResourceKind:
			err = m.retireMovedTrigger(ctx, x, item, apply)
		default:
			return ErrDefinitionReadOnly
		}
		if err != nil && !errors.Is(err, resources.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (m *Manager) retireMovedJob(
	ctx context.Context, x *instancemove.Transfer, item model.MoveResource, apply bool,
) error {
	current, err := m.jobResources.Get(ctx, m.resourceActor, item.ID)
	if err != nil {
		return err
	}
	j := &current.Spec
	if j.Source != JobSourceDynamic || j.TargetKind != TargetKindAgentInstance ||
		j.ProfileID != x.Target.ProfileID || j.WorkspaceID != x.Target.WorkspaceID || j.AgentName != x.AgentName ||
		current.Version != item.Version || store.FormatTimestamp(current.CreatedAt) != item.CreatedAt {
		return &instancemove.Refusal{Code: instancemove.Blocked}
	}
	if !apply {
		return nil
	}
	return deleteResourceRecord(ctx, m.jobResources, m.resourceActor, current)
}

func (m *Manager) retireMovedTrigger(
	ctx context.Context, x *instancemove.Transfer, item model.MoveResource, apply bool,
) error {
	current, err := m.triggerResources.Get(ctx, m.resourceActor, item.ID)
	if err != nil {
		return err
	}
	tr := &current.Spec
	if tr.Source != JobSourceDynamic || tr.TargetKind != TargetKindAgentInstance ||
		tr.ProfileID != x.Target.ProfileID || tr.WorkspaceID != x.Target.WorkspaceID || tr.AgentName != x.AgentName ||
		current.Version != item.Version || store.FormatTimestamp(current.CreatedAt) != item.CreatedAt {
		return &instancemove.Refusal{Code: instancemove.Blocked}
	}
	if !apply {
		return nil
	}
	return deleteResourceRecord(ctx, m.triggerResources, m.resourceActor, current)
}
