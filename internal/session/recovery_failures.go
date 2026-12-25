package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

// RecoveryCause names why the daemon start could not recover one retained session.
type RecoveryCause string

const (
	RecoveryCauseCorrupt         RecoveryCause = "corrupt"
	RecoveryCauseMissingDatabase RecoveryCause = "missing_database"
	RecoveryCauseSchemaAhead     RecoveryCause = "schema_ahead"
	RecoveryCauseLegacyDatabase  RecoveryCause = "legacy_database"
	RecoveryCauseOwnerMismatch   RecoveryCause = "owner_mismatch"
	RecoveryCauseIO              RecoveryCause = "io"
	RecoveryCauseTimeout         RecoveryCause = "timeout"
	RecoveryCauseStopPending     RecoveryCause = "stop_pending"
	RecoveryCauseOther           RecoveryCause = "other"
)

// NextStep tells the operator how to make the session recoverable. The start never changes the files
// of a session that it holds back, so each step stays possible.
func (c RecoveryCause) NextStep() string {
	switch c {
	case RecoveryCauseCorrupt, RecoveryCauseMissingDatabase, RecoveryCauseOwnerMismatch:
		return "Stop CompozyOS, restore the complete session folder from a backup, then start CompozyOS."
	case RecoveryCauseSchemaAhead:
		return "Install the CompozyOS version that opened this session last, or a newer version."
	case RecoveryCauseLegacyDatabase:
		return "Keep the session folder unchanged. Only the older CompozyOS version that wrote it can read it."
	case RecoveryCauseIO:
		return "Check the permissions of the session folder and the free disk space, then restart CompozyOS."
	case RecoveryCauseTimeout:
		return "Close other programs that use the session files, then restart CompozyOS."
	default:
		return "Correct the cause that the error names, then restart CompozyOS."
	}
}

// RecoveryFailure is one retained session that the daemon start held back.
type RecoveryFailure struct {
	SessionID   string
	WorkspaceID string
	Cause       RecoveryCause
	Err         error
}

// NewRecoveryFailure classifies the failure of one session.
func NewRecoveryFailure(sessionID, workspaceID string, err error) RecoveryFailure {
	return RecoveryFailure{
		SessionID: strings.TrimSpace(sessionID), WorkspaceID: strings.TrimSpace(workspaceID),
		Cause: classifyRecoveryFailure(err), Err: err,
	}
}

// classifyRecoveryFailure checks the unsettled stop first, because its cause can be another store than
// the database of the session. Corruption precedes the storage failures, which include it.
func classifyRecoveryFailure(err error) RecoveryCause {
	switch {
	case errors.Is(err, ErrRecoveryPersistence):
		return RecoveryCauseStopPending
	case errors.Is(err, store.ErrSchemaAhead):
		return RecoveryCauseSchemaAhead
	case errors.Is(err, store.ErrLegacyDatabase):
		return RecoveryCauseLegacyDatabase
	case errors.Is(err, sessiondb.ErrSessionDBOwnerMismatch),
		errors.Is(err, sessiondb.ErrSessionDBOwnerMissing),
		errors.Is(err, sessiondb.ErrSessionDBFamilyChanged):
		return RecoveryCauseOwnerMismatch
	case errors.Is(store.ClassifySQLiteOpenError("", err), store.ErrSQLiteCorrupt):
		return RecoveryCauseCorrupt
	case errors.Is(err, ErrSessionNotFound), errors.Is(err, os.ErrNotExist):
		return RecoveryCauseMissingDatabase
	case errors.Is(err, context.DeadlineExceeded), store.IsSQLiteBusy(err):
		return RecoveryCauseTimeout
	case store.IsStorageUnavailable(err):
		return RecoveryCauseIO
	default:
		return RecoveryCauseOther
	}
}

// RecoveryError reports the sessions that one recovery pass could not finish. The pass finished every
// other session, so the caller can hold these sessions back and continue.
type RecoveryError struct {
	Failures []RecoveryFailure
}

const maxRecoveryErrorSamples = 5

func (e *RecoveryError) Error() string {
	samples := e.Failures[:min(len(e.Failures), maxRecoveryErrorSamples)]
	details := make([]string, 0, len(samples)+1)
	for index := range samples {
		details = append(details, fmt.Sprintf("%s: %v", samples[index].SessionID, samples[index].Err))
	}
	if omitted := len(e.Failures) - len(samples); omitted > 0 {
		details = append(details, fmt.Sprintf("%d more", omitted))
	}
	return "session: recovery did not finish: " + strings.Join(details, "; ")
}

func (e *RecoveryError) Unwrap() []error {
	errs := make([]error, 0, len(e.Failures))
	for index := range e.Failures {
		errs = append(errs, e.Failures[index].Err)
	}
	return errs
}

func recoveryError(failures []RecoveryFailure) error {
	if len(failures) == 0 {
		return nil
	}
	return &RecoveryError{Failures: failures}
}

// recoveryFailureRecord keeps the sessions that the last daemon start held back, for doctor.
type recoveryFailureRecord struct {
	mu       sync.Mutex
	sessions map[string]RecoveryFailure
}

// RecordRecoveryFailure keeps a session that the daemon start held back. A later failure of the same
// session replaces the earlier one.
func (m *Manager) RecordRecoveryFailure(failure RecoveryFailure) {
	m.heldRecoveries.mu.Lock()
	defer m.heldRecoveries.mu.Unlock()
	if m.heldRecoveries.sessions == nil {
		m.heldRecoveries.sessions = make(map[string]RecoveryFailure)
	}
	m.heldRecoveries.sessions[failure.SessionID] = failure
}

// RecoveryFailures lists the sessions that the last daemon start held back, in the order of their IDs.
// It omits a session that runs again and a session that was deleted.
func (m *Manager) RecoveryFailures() []RecoveryFailure {
	m.heldRecoveries.mu.Lock()
	held := slices.Collect(maps.Values(m.heldRecoveries.sessions))
	m.heldRecoveries.mu.Unlock()
	held = slices.DeleteFunc(held, func(failure RecoveryFailure) bool {
		if _, active := m.Get(failure.SessionID); active {
			return true
		}
		_, err := os.Stat(filepath.Join(m.homePaths.SessionsDir, failure.SessionID))
		return errors.Is(err, os.ErrNotExist)
	})
	slices.SortFunc(held, func(left, right RecoveryFailure) int {
		return cmp.Compare(left.SessionID, right.SessionID)
	})
	return held
}
