package extensionpkg

import (
	"context"

	"github.com/compozy/compozy/internal/session"
)

func (h *HostAPIHandler) populateSessionSummaryFacts(
	ctx context.Context, info *session.Info, summary *hostAPISessionSummary,
) error {
	summary.StoppedBy, summary.StopSeq = info.StopActor, info.StopSeq
	// Annotated rows are used for reconciliation against provider notifications.
	if info.Annotation == nil {
		return nil
	}
	turn, err := session.ReadExtensionSessionTurn(ctx, h.sessions, info)
	if err == nil {
		summary.Turn = turn
	}
	return err
}
