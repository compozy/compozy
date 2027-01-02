package automation

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat/source"
)

const (
	fileChangedTemplate = "file.changed"
	issueOpenedTemplate = "github.issue_opened"
)

func (m *Manager) TriggerTemplates(ctx context.Context) ([]TriggerTemplate, error) {
	operators := templateOperators()
	templates := []TriggerTemplate{
		{ID: fileChangedTemplate, Source: "Files", Needs: "a project", Fields: []string{"path", "change"},
			Operators: slices.Clone(operators), Sample: jsontext.Value(`{"path":"notes/a.md","change":"modified"}`)},
		{
			ID:        issueOpenedTemplate,
			Source:    "GitHub",
			Needs:     "the GitHub extension",
			Fields:    []string{"number", "title", "author", "labels", "url"},
			Operators: operators,
			Sample: jsontext.Value(
				`{"number":1,"title":"Crash","author":"sam","labels":["bug"],"url":"https://github.com/example/repo/issues/1"}`,
			),
		},
	}
	scope, ok := ctx.Value(templateScopeKey{}).(source.CatalogScope)
	if !ok {
		scope = source.CatalogScope{}
	}
	extra, err := m.extensionTemplates(ctx, scope)
	if err != nil {
		return nil, err
	}
	templates = append(templates, extra...)
	for _, item := range templates {
		if err := item.Validate(); err != nil {
			return nil, err
		}
	}
	return templates, nil
}

func (m *Manager) extensionTemplates(ctx context.Context, scope source.CatalogScope) ([]TriggerTemplate, error) {
	if m.dispatcher == nil {
		return nil, nil
	}
	checks, ok := m.dispatcher.checks.(*SourceChecks)
	if !ok || checks.Templates == nil {
		return nil, nil
	}
	return checks.Templates(ctx, scope)
}

func (m *Manager) templateOwner(ctx context.Context, t *Trigger) (PrecheckOwner, error) {
	o := PrecheckOwner{
		Kind:        triggerOwnerKind,
		ID:          t.ID,
		ProfileID:   t.ProfileID,
		WorkspaceID: t.WorkspaceID,
		Interval:    time.Minute,
	}
	switch t.TemplateID {
	case fileChangedTemplate:
		o.Precheck.Kind = "file"
	case issueOpenedTemplate:
		o.Precheck.Kind = "github/issues"
		o.Interval = 5 * time.Minute
	default:
		templates, err := m.extensionTemplates(
			ctx,
			source.CatalogScope{ProfileID: t.ProfileID, WorkspaceID: t.WorkspaceID},
		)
		if err != nil {
			return o, err
		}
		for _, tpl := range templates {
			if tpl.ID == t.TemplateID {
				o.Precheck.Kind = tpl.Reader
				break
			}
		}
		if o.Precheck.Kind == "" {
			return o, source.Failure("source_kind_unavailable", "the trigger extension is unavailable")
		}
	}
	var params map[string]jsontext.Value
	if len(t.TemplateConfig) > 0 {
		if err := json.Unmarshal(t.TemplateConfig, &params); err != nil {
			return o, err
		}
	}
	if raw, ok := params["every"]; ok {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return o, err
		}
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			return o, errors.New("automation: invalid template interval")
		}
		o.Interval = interval
		delete(params, "every")
	}
	raw, err := json.Marshal(params, json.Deterministic(true))
	if err != nil {
		return o, err
	}
	o.Precheck.With = raw
	return o, source.ValidatePrecheck(o.Precheck.Kind, raw)
}

// Process a snapshot without holding the registration lock across reads or dispatch.
func (m *Manager) runTemplates(ctx context.Context, e *TriggerEngine) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		e.mu.RLock()
		var pending []TriggerRegistration
		for _, reg := range e.registrations {
			if reg.Trigger.Enabled && reg.Trigger.TemplateID != "" {
				pending = append(pending, cloneTriggerRegistration(reg))
			}
		}
		e.mu.RUnlock()
		for i := range pending {
			if ctx.Err() != nil {
				return
			}
			if err := m.pollTemplate(ctx, e, &pending[i]); err != nil && ctx.Err() == nil {
				m.logger.WarnContext(ctx, "automation.template.poll_failed", "trigger_id", pending[i].Trigger.ID)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) pollTemplate(ctx context.Context, e *TriggerEngine, reg *TriggerRegistration) error {
	t := &reg.Trigger
	if err := m.dispatcher.checkInstanceMove(ctx, &DispatchRequest{Trigger: t}); err != nil {
		return err
	}
	owner, err := m.templateOwner(ctx, t)
	owner.Current = func() bool { return e.eventCurrent(t) }
	var result PrecheckResult
	if err == nil && owner.Current() {
		result, err = m.dispatcher.checks.Poll(ctx, owner, t.ID)
	}
	if err != nil {
		if failure, ok := errors.AsType[*source.Error](
			err,
		); ok && failure.DiagnosticCode() == "source_kind_unavailable" &&
			t.TemplateID != fileChangedTemplate &&
			owner.Current() {
			return m.disableUnavailableTemplate(ctx, t)
		}
		return err
	}
	if result.Result != precheckChanged {
		return nil
	}
	for index, item := range result.Items {
		if !owner.Current() {
			return model.ErrPositionChanged
		}
		delivery := fmt.Sprintf("source:%s:%d:%s", t.ID, result.Generation, item.Key)
		data, err := itemData(item)
		if err != nil {
			return err
		}
		data[triggerDeliveryIDKey], data["event_key"] = delivery, delivery
		env := ActivationEnvelope{Kind: model.SourceChanged, Scope: t.Scope, WorkspaceID: t.WorkspaceID,
			Source: ActivationSourceObserver, Data: data}
		var discarded []DiscardedEvent
		if !registrationPassesFilter(*reg, env) {
			event, err := e.filteredEvent(t, env, nil)
			if err != nil {
				return err
			}
			if event.ID == "" {
				return errors.New("automation: no rule explains the discarded item")
			}
			discarded = append(discarded, event)
		} else if err := m.deliverTemplateItem(ctx, e, t, &env, delivery); err != nil {
			return err
		}
		if err := m.recordTemplateProgress(
			ctx,
			t.ID,
			result.Generation,
			result.Items[index+1:],
			discarded,
		); err != nil {
			return err
		}
	}
	if !owner.Current() {
		return model.ErrPositionChanged
	}
	return m.dispatcher.checks.Commit(ctx, owner, t.ID)
}

func (m *Manager) disableUnavailableTemplate(ctx context.Context, t *Trigger) error {
	if _, err := m.SetTriggerEnabled(ctx, t.ID, false); err != nil {
		return err
	}
	m.logger.WarnContext(ctx, "automation.template.disabled", "trigger_id", t.ID, "reason", "source_kind_unavailable")
	return nil
}

func (m *Manager) deliverTemplateItem(
	ctx context.Context,
	e *TriggerEngine,
	t *Trigger,
	env *ActivationEnvelope,
	delivery string,
) error {
	id := webhookDeliveryRunID(t.ID, delivery, 0)
	run, err := m.store.GetRun(ctx, id)
	switch {
	case errors.Is(err, ErrRunNotFound):
		run, err = m.store.CreateRun(
			ctx,
			Run{
				ID:          id,
				TriggerID:   t.ID,
				ProfileID:   t.ProfileID,
				WorkspaceID: new(t.WorkspaceID),
				FireID:      delivery,
				Attribution: runAttributionRecorded,
				Status:      RunScheduled,
				StartedAt:   new(m.now()),
				Attempt:     1,
				Metadata:    map[string]any{triggerDeliveryIDKey: delivery},
			},
		)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	case templateDelivered(&run):
		return nil
	case run.Status == RunRunning:
		return model.ErrPositionChanged
	}
	result, err := m.dispatchUntilAccepted(ctx, func(ctx context.Context, accept func(Run)) (TriggerResult, error) {
		current, err := m.dispatcher.Dispatch(
			ctx,
			DispatchRequest{Kind: DispatchKindTrigger, Trigger: t, ReservedRun: &run,
				Envelope: env, eventCurrent: e.eventCurrent, onAdmitted: accept},
		)
		if current == nil {
			return TriggerResult{}, err
		}
		return acceptedTriggerResult(*current), err
	})
	if len(result.Runs) > 0 && templateDelivered(&result.Runs[0]) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("automation: the template item has no delivery receipt")
}

func templateDelivered(run *Run) bool {
	eventID, ok := run.Metadata["instance_event_id"].(string)
	if (ok && eventID != "") || run.SessionID != "" || run.LoopRunID != "" {
		return true
	}
	if strings.Contains(run.Error, "instance_moving") {
		return false
	}
	return run.Status == RunCancelled || run.Error == ErrTriggerTargetInstanceNotFound.Error()
}

func (m *Manager) templateDisabledReason(ctx context.Context, t *Trigger) error {
	repo, ok := m.store.(PositionStore)
	if !ok || t.Enabled || t.TemplateID == "" {
		return nil
	}
	pos, err := repo.AutomationPosition(ctx, triggerOwnerKind, t.ID)
	if err != nil {
		return err
	}
	t.DisabledReason = pos.LastErrorCode
	return nil
}

// A discarded item and its removal from the pending batch share a transaction.
// A crash after dispatch but before this write is safe because the run ID is stable.
func (m *Manager) recordTemplateProgress(
	ctx context.Context,
	id string,
	generation int64,
	remaining []source.Item,
	discarded []DiscardedEvent,
) error {
	repo, ok := m.store.(PositionStore)
	if !ok {
		return errors.New("automation: trigger position storage is unavailable")
	}
	p, err := repo.AutomationPosition(ctx, triggerOwnerKind, id)
	if err != nil {
		return err
	}
	if p.Generation != generation || p.PendingRunID != id {
		return model.ErrPositionChanged
	}
	data, err := json.Marshal(remaining)
	if err != nil {
		return err
	}
	update := model.PositionUpdate{Before: p, After: p, Discards: discarded}
	update.After.PendingItems = string(data)
	return repo.SaveAutomationPosition(ctx, &update)
}
