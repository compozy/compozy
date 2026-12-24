package core

import (
	"context"
	"fmt"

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
						"Backfill complete: %t. Awaiting repair: %d. Missing records that cannot be recovered: %d. Key conflicts: %d.",
						health.BackfillComplete,
						health.RepairPending,
						health.Unrecoverable,
						health.KeyConflicts,
					),
					Severity:      contract.SeverityOK,
					DataFreshness: contract.FreshnessLive,
				}
				if !health.BackfillComplete || health.RepairPending+health.Unrecoverable+health.KeyConflicts > 0 {
					spec.Severity = contract.SeverityWarn
					spec.Code = contract.CodeDaemonHealthUnavailable
				}
				return []contract.DiagnosticItem{diagnostics.NewItem(spec)}, nil
			},
		},
	)
}
