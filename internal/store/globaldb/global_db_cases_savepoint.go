package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/telemetry"
)

// caseMissingWrite identifies one ledger write, however many times it fails.
type caseMissingWrite struct {
	caseID     string
	transition string
	sourceID   string
}

// caseReplayTrace collects what went wrong while one missing write was replayed. Without it, a replay that
// failed again and a replay with nothing left to write look the same.
type caseReplayTrace struct {
	failed     map[caseMissingWrite]bool
	unreadable bool
}

type caseReplayTraceKey struct{}

func withCaseReplayTrace(ctx context.Context) (context.Context, *caseReplayTrace) {
	trace := &caseReplayTrace{failed: map[caseMissingWrite]bool{}}
	return context.WithValue(ctx, caseReplayTraceKey{}, trace), trace
}

type caseMissingAdmissionKey struct{}

// withCaseMissingAdmission keeps the data that only the admission knows, so that a repair can repeat the write.
func withCaseMissingAdmission(ctx context.Context, admission caseAdmission) context.Context {
	return context.WithValue(ctx, caseMissingAdmissionKey{}, admission)
}

// noteCaseReplayUnreadable records that a replay could not tell what it had to write.
func noteCaseReplayUnreadable(ctx context.Context) {
	if trace, ok := ctx.Value(caseReplayTraceKey{}).(*caseReplayTrace); ok {
		trace.unreadable = true
	}
}

// warnCaseRead logs a ledger read that stopped a write before it had a savepoint.
func warnCaseRead(ctx context.Context, message string, args ...any) {
	noteCaseReplayUnreadable(ctx)
	slog.WarnContext(ctx, message, args...)
}

func caseSavepoint(
	ctx context.Context,
	exec globalSQLExecutor,
	transition string,
	caseID *string,
	sourceID string,
	now time.Time,
	write func() error,
) {
	if _, err := exec.ExecContext(ctx, "SAVEPOINT case_ledger"); err != nil {
		telemetry.RecordCaseWriteFailure(ctx, transition)
		warnCaseRead(ctx, "case ledger savepoint failed", "transition", transition, "error", err)
		return
	}
	err := write()
	if err != nil {
		_, rollbackErr := exec.ExecContext(ctx, "ROLLBACK TO SAVEPOINT case_ledger")
		err = errors.Join(err, rollbackErr)
	}
	_, releaseErr := exec.ExecContext(ctx, "RELEASE SAVEPOINT case_ledger")
	err = errors.Join(err, releaseErr)
	if err == nil {
		return
	}
	if *caseID != "" {
		if _, lookupErr := sqlcgen.New(exec).GetCase(ctx, *caseID); errors.Is(lookupErr, sql.ErrNoRows) {
			*caseID = ""
		}
	}
	slog.WarnContext(ctx, "case ledger write failed", "transition", transition, "case_id", *caseID, "error", err)
	telemetry.RecordCaseWriteFailure(ctx, transition)
	if *caseID == "" {
		noteCaseReplayUnreadable(ctx)
		return
	}
	missing := caseMissingWrite{caseID: *caseID, transition: transition, sourceID: sourceID}
	if trace, ok := ctx.Value(caseReplayTraceKey{}).(*caseReplayTrace); ok {
		trace.failed[missing] = true
	}
	if recordErr := recordCaseMissingWrite(ctx, sqlcgen.New(exec), missing, now); recordErr != nil {
		slog.WarnContext(ctx, "case missing record failed", "case_id", *caseID, "error", recordErr)
	}
}

// recordCaseMissingWrite keeps one open row for each missing write. A write that fails again after it was
// repaired gets the next row, so the repaired one does not hide it.
func recordCaseMissingWrite(
	ctx context.Context,
	q *sqlcgen.Queries,
	missing caseMissingWrite,
	now time.Time,
) error {
	sum := sha256.Sum256([]byte(strings.Join(
		[]string{missing.caseID, missing.transition, missing.sourceID}, "\x00",
	)))
	base := caseFactIDPrefix + "_missing_" + hex.EncodeToString(sum[:16]) + "_"
	id := ""
	for generation := 0; ; generation++ {
		id = base + strconv.Itoa(generation)
		repaired, err := q.CaseFactCount(ctx, caseRepairedPrefix+id)
		if err != nil {
			return err
		}
		if repaired == 0 {
			break
		}
	}
	recorded, err := q.CaseFactCount(ctx, id)
	if err != nil || recorded != 0 {
		return err
	}
	record := caseMissingDetail{Transition: missing.transition, SourceID: missing.sourceID}
	if admission, ok := ctx.Value(caseMissingAdmissionKey{}).(caseAdmission); ok {
		record.SignalKeys, record.PriorSubagentID = admission.SignalKeys, admission.PriorSubagentID
	}
	detail, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := q.InsertCaseFact(ctx, sqlcgen.InsertCaseFactParams{
		ID:     id,
		CaseID: missing.caseID,
		Kind:   caseFactWriteMissing,
		At:     store.FormatTimestamp(now),
		Detail: string(detail),
	}); err != nil {
		return err
	}
	// A missing record is no work. The write gives the time of its work when a repair replays it.
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: missing.caseID, UpdatedAt: ""})
}
