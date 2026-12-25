package doctor

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
)

const (
	SessionRecoveryProbeID       = "runtime.session_recovery"
	maxSessionRecoveryItems      = 20
	maxSessionRecoveryErrorBytes = 512
)

// SessionRecoveryFailureSource lists the sessions that the last daemon start held back.
type SessionRecoveryFailureSource interface {
	RecoveryFailures() []session.RecoveryFailure
}

// SessionRecoveryProbe names each session that the last daemon start could not recover.
type SessionRecoveryProbe struct {
	Source SessionRecoveryFailureSource
}

var _ Probe = (*SessionRecoveryProbe)(nil)

func (*SessionRecoveryProbe) ID() string       { return SessionRecoveryProbeID }
func (*SessionRecoveryProbe) Category() string { return contract.CategoryDaemon }

func (p *SessionRecoveryProbe) Run(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
	failures := p.Source.RecoveryFailures()
	if len(failures) == 0 {
		return []contract.DiagnosticItem{diagnostics.NewItem(diagnostics.ItemSpec{
			ID: SessionRecoveryProbeID, Code: contract.CodeDaemonStatusOK, Category: contract.CategoryDaemon,
			Title: "Every session recovered", Message: "The last daemon start held no session back.",
			Severity: contract.SeverityOK, DataFreshness: contract.FreshnessLive,
		})}, nil
	}
	named := failures[:min(len(failures), maxSessionRecoveryItems)]
	items := make([]contract.DiagnosticItem, 0, len(named)+1)
	for index := range named {
		items = append(items, sessionRecoveryItem(&named[index]))
	}
	if omitted := len(failures) - len(named); omitted > 0 {
		items = append(items, diagnostics.NewItem(diagnostics.ItemSpec{
			ID: SessionRecoveryProbeID, Code: contract.CodeDaemonHealthUnavailable, Category: contract.CategoryDaemon,
			Title: "More sessions were held back",
			Message: fmt.Sprintf("The last daemon start held %d sessions back. This report names the first %d. "+
				"Search the daemon log for \"daemon: session held back\" to see more.", len(failures), len(named)),
			Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
		}, diagnostics.WithEvidence(map[string]any{
			"held_count": len(failures), "omitted_count": omitted,
		})))
	}
	return items, nil
}

func sessionRecoveryItem(failure *session.RecoveryFailure) contract.DiagnosticItem {
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID: "doctor.session." + failure.SessionID + ".recovery", Code: contract.CodeDaemonHealthUnavailable,
		Category: contract.CategoryDaemon,
		Title:    fmt.Sprintf("Session %s was held back", failure.SessionID),
		Message: fmt.Sprintf("The last daemon start could not recover this session (%s). "+
			"Its files stay in place, and the other sessions are not affected. %s",
			failure.Cause, failure.Cause.NextStep()),
		Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithSuggestedCommand("compozy session status "+failure.SessionID),
		diagnostics.WithEvidence(map[string]any{
			"session_id":        failure.SessionID,
			evidenceWorkspaceID: failure.WorkspaceID,
			"cause":             string(failure.Cause),
			"error":             diagnostics.RedactAndBound(failure.Err.Error(), maxSessionRecoveryErrorBytes),
		}),
	)
}
