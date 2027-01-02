package core

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	configValidateDiagnosticID = "doctor.config.validate"
	applyStateEvidenceKey      = "apply_state"
)

func splitStatusFilter(values []string, raw string) []string {
	values = append(values, raw)
	out := make([]string, 0, len(values))
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func diagnosticItemsFromStatus(status *contract.StatusPayload, includeProviders bool) []contract.DiagnosticItem {
	if status == nil {
		return nil
	}
	items := []contract.DiagnosticItem{
		daemonDiagnosticItem(status),
		configDiagnosticItem(status.Config),
		automationDiagnosticItem(status.Automation),
		skillDiagnosticItem(status.Skills),
		logTailDiagnosticItem(status.LogTail),
		loopExecutionDiagnosticItem(status.LoopExecutions),
	}
	if status.Automation.FailingPrechecks > 0 {
		items = append(items, precheckDiagnosticItem(status.Automation.FailingPrechecks))
	}
	items = append(items, configLayerDiagnosticItems(status.Config.Diagnostics)...)
	if includeProviders {
		items = append(items, providerDiagnosticItems(status.Providers)...)
	}
	for _, server := range status.MCPServers {
		items = append(items, mcpServerDiagnosticItem(server))
	}
	slices.SortStableFunc(items, func(a, b contract.DiagnosticItem) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return items
}

// HeldSourceReader lists the authored items that the daemon holds back, because they do not load.
type HeldSourceReader func() []contract.ConfigLayerDiagnosticPayload

func configLayerDiagnosticItems(values []contract.ConfigLayerDiagnosticPayload) []contract.DiagnosticItem {
	items := make([]contract.DiagnosticItem, 0, len(values))
	for index, value := range values {
		if value.Code != contract.CodeConfigProfileLayerOrphaned {
			items = append(items, heldSourceDiagnosticItem(index, value))
			continue
		}
		items = append(items, diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "doctor.config.profile_layer_orphaned." + strconv.Itoa(index),
			Code:          contract.CodeConfigProfileLayerOrphaned,
			Category:      contract.CategoryConfig,
			Title:         "Profile config layer is dormant",
			Message:       strings.TrimSpace(value.Message),
			Severity:      contract.SeverityWarn,
			DataFreshness: contract.FreshnessLive,
		}, diagnostics.WithEvidence(map[string]any{
			"layer": value.Layer, profileKey: value.Profile, "path": value.Path,
		}), diagnostics.WithSuggestedCommand("compozy profile create "+value.Profile)))
	}
	return items
}

func heldSourceDiagnosticItem(index int, value contract.ConfigLayerDiagnosticPayload) contract.DiagnosticItem {
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "doctor.config.held_source." + strconv.Itoa(index),
		Code:          value.Code,
		Category:      contract.CategoryConfig,
		Title:         "Source does not load: " + strings.ReplaceAll(value.Layer, "_", " "),
		Message:       strings.TrimSpace(value.Message),
		Severity:      contract.SeverityWarn,
		DataFreshness: contract.FreshnessLive,
	}, diagnostics.WithEvidence(map[string]any{
		"layer": value.Layer, profileKey: value.Profile, "path": value.Path,
	}))
}

func providerDiagnosticItems(providers []contract.ProviderStatusPayload) []contract.DiagnosticItem {
	items := make([]contract.DiagnosticItem, 0, len(providers))
	for i := range providers {
		// The user switched the provider off, so its readiness is not a finding.
		if !providers[i].Enabled {
			continue
		}
		items = append(items, providerDiagnosticItem(&providers[i]))
	}
	return items
}

func configDiagnosticItem(status contract.ConfigRuntimeStatusPayload) contract.DiagnosticItem {
	if status.Validated && status.RestartRequired {
		return diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            configValidateDiagnosticID,
			Code:          contract.CodeConfigRestartRequired,
			Category:      contract.CategoryConfig,
			Title:         "Config changes wait for a restart",
			Message:       "The config files are valid, but the daemon still runs with the previous values.",
			Severity:      contract.SeverityWarn,
			DataFreshness: contract.FreshnessLive,
		},
			diagnostics.WithSuggestedCommand("compozy daemon restart"),
			diagnostics.WithEvidence(map[string]any{applyStateEvidenceKey: status.ApplyState}),
		)
	}
	if status.Validated {
		return diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            configValidateDiagnosticID,
			Code:          contract.CodeConfigValidated,
			Category:      contract.CategoryConfig,
			Title:         "Config validates",
			Message:       "Runtime config validates against the current schema.",
			Severity:      contract.SeverityOK,
			DataFreshness: contract.FreshnessLive,
		},
			diagnostics.WithEvidence(map[string]any{applyStateEvidenceKey: status.ApplyState}),
		)
	}
	message := strings.TrimSpace(status.ValidationError)
	if message == "" {
		message = "Runtime config failed validation."
	}
	severity := contract.SeverityCritical
	if status.ApplyState == statusApplyStateUnavailable {
		// The daemon still works. Its next start fails until the files load.
		severity = contract.SeverityError
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            configValidateDiagnosticID,
		Code:          contract.CodeConfigValidateFailed,
		Category:      contract.CategoryConfig,
		Title:         "Config validation failed",
		Message:       message,
		Severity:      severity,
		DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithSuggestedCommand("compozy config validate"),
		diagnostics.WithEvidence(map[string]any{applyStateEvidenceKey: status.ApplyState}),
	)
}
