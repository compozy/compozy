package observe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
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

const defaultUsageWindowPageSize = 128

// WithUsageWindowPageSize sets the number of completed turns read per receipt batch.
// Nonpositive values retain the default.
func WithUsageWindowPageSize(size int) Option {
	return func(observer *Observer) {
		if size > 0 {
			observer.usageWindowPageSize = size
		}
	}
}

// UsageLedgerLender lends an event reader that is already open for the exact session owner.
// It returns false when it has none.
type UsageLedgerLender func(
	ctx context.Context, owner store.SessionDBOwner,
) (reader store.EventWindowReader, release func() error, ok bool)

// WithUsageLedgerLender lets usage windows reuse open session handles. Without it, or when it has no
// handle, each window opens the session database.
func WithUsageLedgerLender(lender UsageLedgerLender) Option {
	return func(observer *Observer) {
		observer.borrowUsageLedger = lender
	}
}

// QueryTurnTokens returns the usage receipts of the given turns that have a token report.
func (o *Observer) QueryTurnTokens(
	ctx context.Context, sessionID, profileID string, turnIDs []string,
) ([]store.TokenUsageReceipt, error) {
	source, ok := o.registry.(sessionUsageReceipts)
	if !ok {
		return nil, errors.New("observe: usage receipts are not available")
	}
	receipts, err := source.ListSessionUsageReceipts(ctx, sessionID, profileID, turnIDs)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(receipts, func(receipt store.TokenUsageReceipt) bool {
		return !receipt.HasTokenTelemetry
	}), nil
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
	owner := store.SessionDBOwner{SessionID: q.SessionID, WorkspaceID: q.WorkspaceID}
	if o.borrowUsageLedger != nil {
		if ledger, release, ok := o.borrowUsageLedger(ctx, owner); ok {
			stats, readErr := o.readTokenUsageWindow(ctx, ledger, source, q)
			if releaseErr := release(); releaseErr != nil {
				readErr = errors.Join(readErr, fmt.Errorf("release usage ledger for %q: %w", q.SessionID, releaseErr))
			}
			// A session that stops during the read closes its recorder. Its file has the same events.
			if !errors.Is(readErr, store.ErrClosed) {
				return stats, readErr
			}
		}
	}
	path := store.SessionDBFile(filepath.Join(o.homePaths.SessionsDir, q.SessionID))
	ledger, err := sessiondb.OpenExistingSessionReader(ctx, owner, path)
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
	return o.readTokenUsageWindow(ctx, ledger, source, q)
}

func (o *Observer) readTokenUsageWindow(
	ctx context.Context, ledger store.EventWindowReader, source sessionUsageReceipts, q store.TokenStatsQuery,
) ([]store.TokenStats, error) {
	first, last, err := ledger.EventWindowSequences(ctx, acp.EventTypeDone, q.From, q.To)
	if err != nil {
		return nil, fmt.Errorf("locate completed turns for %q: %w", q.SessionID, err)
	}
	stat := store.TokenStats{SessionID: q.SessionID, ReceiptCoverageComplete: true}
	if first == 0 {
		stat.TotalTokens = new(int64)
		return []store.TokenStats{stat}, nil
	}
	query := store.EventQuery{
		Type: acp.EventTypeDone, Since: q.From, Until: q.To, Forward: true,
		AfterSequence: first - 1, Limit: o.usageWindowPageSize,
	}
	if last < math.MaxInt64 {
		query.BeforeSequence = last + 1
	}
	seen := make(map[string]struct{})
	for query.AfterSequence < last {
		rows, err := ledger.Query(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("read completed turns for %q: %w", q.SessionID, err)
		}
		if err := addUsageWindowPage(ctx, source, q, rows, seen, &stat); err != nil {
			return nil, err
		}
		if len(rows) < query.Limit {
			break
		}
		query.AfterSequence = rows[len(rows)-1].Sequence
	}
	if stat.TurnCount == 0 {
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

// isLocalUsageCompletion reports a Done that never gets a usage receipt. Live
// receipt handling and recovery both skip a Done without budget usage evidence,
// such as a local cancellation or a recorded Goal command response.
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
