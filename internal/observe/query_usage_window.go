package observe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
)

type sessionUsageReceipts interface {
	ListSessionUsageReceipts(context.Context, string, string, []string) ([]store.TokenUsageReceipt, error)
	ConfirmZeroTokenUsageReceipts(context.Context, string, string, []string) error
}

// The durable Done timestamp defines both membership and coverage. Receipts are
// looked up by turn ID because their usage-sample timestamp can differ.
func (o *Observer) queryTokenUsageWindow(
	ctx context.Context, q store.TokenStatsQuery,
) (_ []store.TokenStats, err error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	if !validObservedSessionID(q.SessionID) || q.WorkspaceID == "" {
		return nil, nil
	}
	source, ok := o.registry.(sessionUsageReceipts)
	if !ok {
		return nil, errors.New("observe: session usage receipt store is unavailable")
	}
	path := store.SessionDBFile(filepath.Join(o.homePaths.SessionsDir, q.SessionID))
	owner := store.SessionDBOwner{SessionID: q.SessionID, WorkspaceID: q.WorkspaceID}
	ledger, err := sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open completed-turn ledger for %q: %w", q.SessionID, err)
	}
	defer func() {
		if closeErr := ledger.Close(context.WithoutCancel(ctx)); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close completed-turn ledger for %q: %w", q.SessionID, closeErr))
		}
	}()

	query := store.EventQuery{Type: acp.EventTypeDone, Since: q.From, Until: q.To, Forward: true, Limit: 128}
	stat := store.TokenStats{SessionID: q.SessionID, ReceiptCoverageComplete: true}
	seen := make(map[string]struct{})
	hasEvents := false
	for {
		rows, err := ledger.Query(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("read completed turns for %q: %w", q.SessionID, err)
		}
		hasEvents = hasEvents || len(rows) > 0
		if err := addUsageWindowPage(ctx, source, q, rows, seen, &stat); err != nil {
			return nil, err
		}
		if len(rows) < query.Limit {
			break
		}
		query.AfterSequence = rows[len(rows)-1].Sequence
	}
	if stat.TurnCount == 0 {
		if !hasEvents {
			return nil, nil
		}
		stat.TotalTokens = new(int64)
	}
	return []store.TokenStats{stat}, nil
}

func addUsageWindowPage(
	ctx context.Context, source sessionUsageReceipts, q store.TokenStatsQuery,
	events []store.SessionEvent, seen map[string]struct{}, stat *store.TokenStats,
) error {
	ids := make([]string, 0, len(events))
	knownZeros := make(map[string]bool, len(events))
	for index := range events {
		row := &events[index]
		event, err := transcript.UnmarshalAgentEvent(row.Content)
		if err != nil {
			return fmt.Errorf("decode completed turn %q: %w", row.ID, err)
		}
		if isLocalUsageCompletion(row.ID, event) {
			continue
		}
		id := row.TurnID
		if id == "" {
			stat.ReceiptCoverageComplete = false
			stat.TurnCount++
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		knownZeros[id] = doneReportsZeroTokens(event.Usage)
		stat.TurnCount++
	}
	receipts, err := source.ListSessionUsageReceipts(ctx, q.SessionID, q.ProfileID, ids)
	if err != nil {
		return err
	}
	var confirmedZero []string
	for _, receipt := range receipts {
		known := receipt.HasTokenTelemetry
		if !known && receipt.TotalTokens == 0 && knownZeros[receipt.TurnID] {
			confirmedZero = append(confirmedZero, receipt.TurnID)
			known = true
		}
		if !known {
			stat.ReceiptCoverageComplete = false
			continue
		}
		if stat.TotalTokens == nil {
			stat.TotalTokens = new(int64)
		}
		*stat.TotalTokens += min(receipt.TotalTokens, math.MaxInt64-*stat.TotalTokens)
	}
	stat.ReceiptCoverageComplete = stat.ReceiptCoverageComplete && len(receipts) == len(ids)
	return source.ConfirmZeroTokenUsageReceipts(ctx, q.SessionID, q.ProfileID, confirmedZero)
}

func isLocalUsageCompletion(eventID string, event acp.AgentEvent) bool {
	if hasBudgetUsageEvidence(event) {
		return false
	}
	return event.PromptStopReason == acp.PromptStopReasonCancelled ||
		strings.HasPrefix(eventID, "goal-command-completed:")
}

func doneReportsZeroTokens(usage *acp.TokenUsage) bool {
	if usage == nil {
		return false
	}
	if usage.TotalTokens != nil {
		return *usage.TotalTokens == 0
	}
	return (usage.InputTokens != nil || usage.OutputTokens != nil) &&
		derefOrZero(usage.InputTokens) == 0 && derefOrZero(usage.OutputTokens) == 0
}
