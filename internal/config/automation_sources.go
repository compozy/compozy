package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

type AutomationJobPrecheck struct {
	Kind       string                     `toml:"kind"`
	With       map[string]any             `toml:"with,omitempty"`
	RunOnFirst bool                       `toml:"run_on_first,omitempty"`
	Filter     []automationpkg.FilterRule `toml:"filter,omitempty"`
}

func (p *AutomationJobPrecheck) Model() (*automationpkg.Precheck, error) {
	if p == nil {
		return nil, nil
	}
	params, err := json.Marshal(p.With, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	return &automationpkg.Precheck{Kind: p.Kind, With: params, Filter: p.Filter, RunOnFirst: p.RunOnFirst}, nil
}

func (t AutomationTrigger) TemplateParams() (jsontext.Value, error) {
	if t.TemplateConfig == nil {
		return nil, nil
	}
	return json.Marshal(t.TemplateConfig, json.Deterministic(true))
}

func (t parsedAutomationTrigger) toAutomationTrigger(defaultFireLimit automationpkg.FireLimitConfig) AutomationTrigger {
	trigger := AutomationTrigger{
		TemplateID: t.TemplateID, TemplateConfig: t.TemplateConfig, FilterRules: t.FilterRules,
		ActionID:            t.ActionID,
		DeliveryMode:        t.DeliveryMode,
		TargetInstanceScope: t.TargetInstanceScope,
		Scope:               t.Scope,
		Name:                t.Name,
		AgentName:           t.AgentName,
		Workspace:           t.Workspace,
		Prompt:              t.Prompt,
		Event:               t.Event,
		Filter:              mergeStringMaps(nil, t.Filter),
		TargetKind:          t.TargetKind,
		LoopTarget:          cloneAutomationLoopTarget(t.LoopTarget),
		Enabled:             true,
		Retry:               automationpkg.DefaultRetryConfig(),
		FireLimit:           defaultFireLimit,
		Source:              automationpkg.JobSourceConfig,
		EndpointSlug:        t.EndpointSlug,
		WebhookSecretRef:    t.WebhookSecretRef,
	}
	if trigger.TemplateID != "" && trigger.Event == "" {
		trigger.Event = automationpkg.SourceChanged
	}
	if t.Enabled != nil {
		trigger.Enabled = *t.Enabled
	}
	if t.Retry != nil {
		trigger.Retry = *t.Retry
	}
	if t.FireLimit != nil {
		trigger.FireLimit = *t.FireLimit
	}

	return trigger
}
