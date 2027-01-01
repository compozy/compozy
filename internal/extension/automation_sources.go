package extensionpkg

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/extension/contract"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
)

var automationSourceName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func cloneAutomationTemplates(items []contract.AutomationTemplateDeclaration) []contract.AutomationTemplateDeclaration {
	out := slices.Clone(items)
	for i := range out {
		out[i].Operators = slices.Clone(items[i].Operators)
		out[i].Fields = slices.Clone(items[i].Fields)
		out[i].Sample = cloneTemplateSample(items[i].Sample)
	}
	return out
}

func cloneTemplateSample(sample map[string]any) map[string]any {
	if sample == nil {
		return nil
	}
	out := make(map[string]any, len(sample))
	for k, v := range sample {
		out[k] = cloneSampleValue(v)
	}
	return out
}

func cloneSampleValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneTemplateSample(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneSampleValue(item)
		}
		return out
	case []string:
		return slices.Clone(x)
	default:
		return v
	}
}

func templateFromManifest(m *Manifest, d contract.AutomationTemplateDeclaration) (automation.TriggerTemplate, error) {
	if !automationSourceName.MatchString(d.ID) || !automationSourceName.MatchString(d.Kind) ||
		!slices.Contains(
			m.Resources.PrecheckKinds,
			d.Kind,
		) || !slices.Contains(m.Capabilities.Provides, protocol.CapabilityProvideHeartbeatSource) {
		return automation.TriggerTemplate{}, errors.New("the template needs a local ID and a declared heartbeat source")
	}
	raw, err := json.Marshal(d.Sample, json.Deterministic(true))
	if err != nil {
		return automation.TriggerTemplate{}, err
	}
	tpl := automation.TriggerTemplate{
		ID:        m.Name + "/" + d.ID,
		Source:    m.Name,
		Needs:     m.Name,
		Reader:    m.Name + "/" + d.Kind,
		Fields:    d.Fields,
		Operators: d.Operators,
		Sample:    raw,
	}
	return tpl, tpl.Validate()
}

// A malformed declaration cannot hide the other templates or prevent extension startup.
func validateAutomationSources(m *Manifest) {
	seen := map[string]bool{}
	declared := len(m.Resources.TriggerTemplates)
	valid := slices.DeleteFunc(
		m.Resources.TriggerTemplates,
		func(d contract.AutomationTemplateDeclaration) bool {
			tpl, err := templateFromManifest(m, d)
			if err == nil && seen[tpl.ID] {
				err = errors.New("the template ID must be unique")
			}
			if err == nil {
				seen[tpl.ID] = true
				return false
			}
			m.IngestDiagnostics = append(m.IngestDiagnostics, diagnostics.NewItem(diagnostics.ItemSpec{
				ID:       fmt.Sprintf("extension:%s:template:%d", m.Name, len(m.IngestDiagnostics)),
				Code:     diagnosticcontract.CodeExtensionInputInvalid,
				Severity: diagnosticcontract.SeverityWarn,
				Category: diagnosticcontract.CategoryExtension,
				Title:    "Invalid automation template",
				Message: fmt.Sprintf(
					"Template %q is unavailable. %s",
					d.ID,
					err,
				),
				DataFreshness: diagnosticcontract.FreshnessLive,
			}))
			return true
		},
	)
	// Concurrent installations can validate the same manifest. A valid manifest stays unchanged.
	if len(valid) != declared {
		m.Resources.TriggerTemplates = valid
	}
}

func (m *Manager) AutomationTemplates(
	ctx context.Context,
	scope source.CatalogScope,
) ([]automation.TriggerTemplate, error) {
	var out []automation.TriggerTemplate
	extensions := m.ListForWorkspace(scope.WorkspaceID)
	for i := range extensions {
		info := &extensions[i]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !info.Enabled || !slices.Contains(info.Capabilities.Provides, protocol.CapabilityProvideHeartbeatSource) {
			continue
		}
		ext, err := m.getForInstance(
			ctx,
			ProfileInstanceKey(info.Name, cmp.Or(scope.ProfileID, store.DefaultProfileID), scope.WorkspaceID),
		)
		if err != nil || ext.Manifest == nil || !ext.Status.Enabled {
			continue
		}
		for _, decl := range ext.Manifest.Resources.TriggerTemplates {
			tpl, err := templateFromManifest(ext.Manifest, decl)
			if err == nil {
				out = append(out, tpl)
			}
		}
	}
	return out, nil
}
