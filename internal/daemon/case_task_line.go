package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// caseTaskLedger answers whether a task that is about to be delivered belongs to a case.
type caseTaskLedger interface {
	SubagentTracked(context.Context, string) (bool, error)
	AdmissionTracked(context.Context, string) (bool, error)
}

var _ session.CaseTaskNotifier = (*hooksNotifier)(nil)

func bootCaseLedger(state *bootState) cases.Ledger {
	provider, ok := state.registry.(interface{ CaseLedger() cases.Ledger })
	if !ok {
		return nil
	}
	return provider.CaseLedger()
}

// caseTaskLine is the line that a task of a case gets before its text. A session that cannot call the
// tool gets none.
func caseTaskLine(
	ctx context.Context,
	state *bootState,
	sessionID string,
	tracked func(context.Context, caseTaskLedger) (bool, error),
) string {
	ledger, ok := bootCaseLedger(state).(caseTaskLedger)
	if !ok || state.toolRegistry == nil || state.sessions == nil {
		return ""
	}
	belongs, err := tracked(ctx, ledger)
	if err != nil {
		state.logger.WarnContext(ctx, "case task lookup failed", "session_id", sessionID, "error", err)
		return ""
	}
	if !belongs {
		return ""
	}
	info, err := state.sessions.Status(ctx, sessionID)
	if err != nil {
		state.logger.WarnContext(ctx, "case task session unavailable", "session_id", sessionID, "error", err)
		return ""
	}
	view, err := state.toolRegistry.Get(ctx, toolspkg.Scope{
		SessionID: info.ID, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID, AgentName: info.AgentName,
	}, toolspkg.ToolIDCaseConclude)
	if err != nil || !view.Decision.Callable {
		return ""
	}
	return cases.ConcludeLine
}

func subagentCaseLine(state *bootState) func(context.Context, *store.SessionSubagent) string {
	return func(ctx context.Context, row *store.SessionSubagent) string {
		if row.ChildSessionID == nil {
			return ""
		}
		return caseTaskLine(ctx, state, *row.ChildSessionID,
			func(ctx context.Context, ledger caseTaskLedger) (bool, error) {
				return ledger.SubagentTracked(ctx, row.ID)
			})
	}
}

// CaseTaskLine answers the line for a queued pick.
func (n *hooksNotifier) CaseTaskLine(ctx context.Context, sessionID, queueEntryID string) string {
	if n.caseTask == nil {
		return ""
	}
	return n.caseTask(ctx, sessionID, queueEntryID)
}

func pickCaseLine(state *bootState) func(context.Context, string, string) string {
	return func(ctx context.Context, sessionID, queueEntryID string) string {
		return caseTaskLine(ctx, state, sessionID,
			func(ctx context.Context, ledger caseTaskLedger) (bool, error) {
				return ledger.AdmissionTracked(ctx, queueEntryID)
			})
	}
}
