package doctor

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
)

const OrphanedSessionsProbeID = "runtime.orphaned_sessions"

const orphanedEvidenceWorkspaceID = "workspace_id"

// evidenceSessionID names the session a diagnostic item reports. Every probe uses the
// same key so a consumer reads one session field across probes.
const evidenceSessionID = "session_id"

// OrphanedSessionSource lists residual catalog rows the boot sweep deliberately kept.
type OrphanedSessionSource interface {
	RetainedOrphanedSessions(context.Context) ([]session.OrphanedSessionSummary, error)
}

// OrphanedSessionsProbe reports catalog rows whose directory is gone but which were
// retained for budget reconciliation or because they are an instance main session.
type OrphanedSessionsProbe struct {
	Source OrphanedSessionSource
}

var _ Probe = (*OrphanedSessionsProbe)(nil)

func (*OrphanedSessionsProbe) ID() string       { return OrphanedSessionsProbeID }
func (*OrphanedSessionsProbe) Category() string { return contract.CategorySession }

func (p *OrphanedSessionsProbe) Run(
	ctx context.Context, _ *ProbeEnv,
) ([]contract.DiagnosticItem, error) {
	if p.Source == nil {
		return nil, nil
	}
	rows, err := p.Source.RetainedOrphanedSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf(
			"doctor: orphaned sessions probe %q: %w",
			OrphanedSessionsProbeID,
			err,
		)
	}
	if len(rows) == 0 {
		return []contract.DiagnosticItem{diagnostics.NewItem(diagnostics.ItemSpec{
			ID: OrphanedSessionsProbeID, Code: contract.CodeSessionDirectoryMissing,
			Category: contract.CategorySession, Severity: contract.SeverityOK,
			DataFreshness: contract.FreshnessLive,
			Title:         "No retained orphaned sessions",
			Message:       "Every catalog session with a missing folder has been resolved.",
		})}, nil
	}
	items := make([]contract.DiagnosticItem, 0, len(rows))
	for _, row := range rows {
		title, message := orphanedSessionDiagnosticText(row.Reason)
		items = append(items, diagnostics.NewItem(diagnostics.ItemSpec{
			ID:   OrphanedSessionsProbeID + ":" + row.ID,
			Code: contract.CodeSessionDirectoryMissing, Category: contract.CategorySession,
			Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
			Title: title, Message: message,
		}, diagnostics.WithEvidence(map[string]any{
			evidenceSessionID: row.ID, "profile_id": row.ProfileID, orphanedEvidenceWorkspaceID: row.WorkspaceID,
			"reason": row.Reason,
		})))
	}
	return items, nil
}

func orphanedSessionDiagnosticText(reason string) (string, string) {
	switch reason {
	case "budget_unresolved":
		return "Orphaned session retained for budget reconciliation",
			"The session folder is gone and a token receipt it owns has no resolvable budget owner " +
				"in the current session ancestry. The row is kept until that ownership resolves; " +
				"removing it needs the receipt to be attributed to an instance first."
	case "instance_main":
		return "Orphaned instance main session retained",
			"The session folder is gone but the row is the main session of a live agent instance. " +
				"Rotate or archive the instance before removing it."
	default:
		return "Orphaned session cleanup pending",
			fmt.Sprintf("The session folder is gone and the row could not be removed yet (%s). "+
				"This is a refusal, not a pending cleanup: the daemon boot sweep meets the same refusal, "+
				"so retrying the boot does not release the row. The refusal message names the blocker; "+
				"clear it, then remove the session explicitly.", reason)
	}
}
