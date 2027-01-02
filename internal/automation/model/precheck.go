package model

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
)

const SourceChanged = "source.changed"

type Precheck struct {
	Kind       string         `json:"kind"`
	With       jsontext.Value `json:"with,omitempty"`
	Filter     []FilterRule   `json:"filter,omitempty"`
	RunOnFirst bool           `json:"run_on_first,omitzero"`
}

type FilterRule struct {
	Field string   `json:"field"           toml:"field"`
	Op    string   `json:"op"              toml:"op"`
	Value []string `json:"value,omitempty" toml:"value,omitempty"`
}

func (p *Precheck) Validate(workspace string) error {
	if p == nil {
		return nil
	}
	switch p.Kind {
	case "file", "script":
		if workspace == "" {
			return errors.New("the precheck requires a project")
		}
	case "http", "mcp":
	default:
		ext, kind, ok := strings.Cut(p.Kind, "/")
		if !ok || ext == "" || kind == "" || strings.Contains(kind, "/") {
			return errors.New("invalid precheck kind")
		}
	}
	if !validParams(p.With) {
		return errors.New("precheck.with must be an object of at most 4096 bytes")
	}
	return validateFilterRules(p.Filter)
}

func validParams(raw jsontext.Value) bool {
	return len(raw) == 0 || len(raw) <= 4096 && raw.Kind() == '{' && raw.IsValid()
}

func (t Trigger) validateSource() error {
	if (t.TemplateID != "") != (t.Event == SourceChanged) {
		return errors.New("source.changed requires a trigger template")
	}
	if !validParams(t.TemplateConfig) || t.TemplateID == "" && len(t.TemplateConfig) > 0 {
		return errors.New("invalid trigger template configuration")
	}
	if t.TemplateID == "file.changed" && t.WorkspaceID == "" {
		return errors.New("file.changed requires a project")
	}
	return validateFilterRules(t.FilterRules)
}

func validateFilterRules(rules []FilterRule) error {
	for i, r := range rules {
		if !validTriggerFilterDataPath(r.Field) || !r.validOperand() {
			return fmt.Errorf("invalid filter rule at index %d", i)
		}
	}
	return nil
}
func (r FilterRule) validOperand() bool {
	switch r.Op {
	case "exists":
		return len(r.Value) == 1 && (strings.EqualFold(r.Value[0], "true") || strings.EqualFold(r.Value[0], "false"))
	case "in":
		return len(r.Value) > 0
	case "equals", "not_equals", "contains", "not_contains", "starts_with", "gt", "lt":
		return len(r.Value) == 1
	}
	return false
}
