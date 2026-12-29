package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
)

const checkpointProbeID = "runtime.checkpoints"

func (h *BaseHandlers) registerCheckpointDoctorProbe(registry *doctor.Registry) error {
	source, ok := h.Sessions.(interface {
		CheckpointCaptureCounts() (attempts, failures int)
	})
	if !ok {
		return nil
	}
	return registry.Register(&doctor.ProbeFunc{
		ProbeID:       checkpointProbeID,
		ProbeCategory: contract.CategoryDaemon,
		RunFunc: func(context.Context, *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			attempts, failures := source.CheckpointCaptureCounts()
			if attempts < 10 || failures*2 < attempts {
				return nil, nil
			}
			return []contract.DiagnosticItem{diagnostics.NewItem(diagnostics.ItemSpec{
				ID:            checkpointProbeID,
				Category:      contract.CategoryDaemon,
				Code:          contract.CodeDaemonHealthUnavailable,
				Severity:      contract.SeverityWarn,
				DataFreshness: contract.FreshnessLive,
				Title:         "Checkpoint capture failures",
				Message:       "At least half of recent checkpoint captures failed. Check the stage durations in the daemon log.",
			}, diagnostics.WithEvidence(map[string]any{
				"attempts": attempts, "failures": failures,
			}))}, nil
		},
	})
}
