package core

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
)

func (h *BaseHandlers) registerCaseDoctorProbe(registry *doctor.Registry) error {
	provider, ok := h.SessionCatalog.(interface{ CaseLedger() cases.Ledger })
	if !ok {
		return nil
	}
	source, ok := provider.CaseLedger().(interface {
		Health(context.Context) (cases.Health, error)
	})
	if !ok {
		return nil
	}
	return registry.Register(
		&doctor.ProbeFunc{
			ProbeID:       "runtime.cases",
			ProbeCategory: contract.CategoryDaemon,
			RunFunc: func(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
				health, err := source.Health(ctx)
				if err != nil {
					return nil, err
				}
				spec := diagnostics.ItemSpec{
					ID:       "runtime.cases",
					Code:     contract.CodeDaemonStatusOK,
					Category: contract.CategoryDaemon,
					Title:    "Case ledger",
					Message: fmt.Sprintf(
						"Backfill complete: %t. Cases that wait for repair: %d. "+
							"Cases with a record that cannot be recovered: %d. Cases with a recorded key conflict: %d.%s%s",
						health.BackfillComplete,
						health.RepairPending,
						health.Unrecoverable,
						health.KeyConflicts,
						caseKeyWarningText(health.KeyWarnings, "case_key_invalid", "an invalid"),
						caseKeyWarningText(health.KeyWarnings, "case_key_conflict", "a conflicting"),
					),
					Severity:      contract.SeverityOK,
					DataFreshness: contract.FreshnessLive,
				}
				if !health.BackfillComplete || health.RepairPending+health.Unrecoverable > 0 ||
					len(health.KeyWarnings) > 0 {
					spec.Severity = contract.SeverityWarn
					spec.Code = contract.CodeDaemonHealthUnavailable
				}
				return []contract.DiagnosticItem{
					diagnostics.NewItem(spec, diagnostics.WithEvidence(caseDoctorEvidence(&health))),
				}, nil
			},
		},
	)
}

// caseDoctorEvidence gives the facts of the message as fields, so a client can write them in its own language.
func caseDoctorEvidence(health *cases.Health) map[string]any {
	warnings := make([]any, 0, len(health.KeyWarnings))
	for _, warning := range health.KeyWarnings {
		warnings = append(warnings, map[string]any{
			"code": warning.Code, "profile": warning.ProfileName,
			"agent": warning.AgentName, "source": warning.SourceID,
		})
	}
	return map[string]any{
		"backfill_complete": health.BackfillComplete,
		"repair_pending":    health.RepairPending,
		"unrecoverable":     health.Unrecoverable,
		"key_conflicts":     health.KeyConflicts,
		"source_warnings":   warnings,
	}
}

// caseKeyWarningText names each agent and source that sent such a case_key in its last poll.
func caseKeyWarningText(warnings []cases.KeyWarning, code, kind string) string {
	names := []string{}
	for _, warning := range warnings {
		if warning.Code == code {
			names = append(names, fmt.Sprintf(
				"%s/%s (profile %s)", warning.AgentName, warning.SourceID, warning.ProfileName,
			))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf(" Sources that send %s case_key: %s.", kind, strings.Join(names, ", "))
}
