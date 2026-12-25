package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const (
	bootStepPendingStop     = "pending_stop"
	bootStepDatabaseUpgrade = "database_upgrade"
	bootStepRestartCapture  = "restart_capture"
	bootStepInteraction     = "interaction_recovery"

	bootStorageCheckPattern = ".storage-check-*"
	bootStorageCheckSize    = 64 << 10
)

// sessionRecoveryFailureRecorder keeps the held sessions for doctor.
type sessionRecoveryFailureRecorder interface {
	RecordRecoveryFailure(session.RecoveryFailure)
}

var _ sessionRecoveryFailureRecorder = (*session.Manager)(nil)

// holdSession isolates one session that a recovery pass of the start could not finish. The later passes
// skip it, so they change nothing in it, and the next start tries it again.
func (s *bootState) holdSession(ctx context.Context, step string, failure session.RecoveryFailure) {
	if s.heldSessions == nil {
		s.heldSessions = make(map[string]session.RecoveryFailure)
	}
	s.heldSessions[failure.SessionID] = failure
	s.logger.ErrorContext(ctx, "daemon: session held back",
		"session_id", failure.SessionID,
		"workspace_id", failure.WorkspaceID,
		"step", step,
		"cause", string(failure.Cause),
		"next_step", failure.Cause.NextStep(),
		"error", failure.Err,
	)
	if recorder, ok := s.sessions.(sessionRecoveryFailureRecorder); ok {
		recorder.RecordRecoveryFailure(failure)
	}
}

// withoutHeldSessions keeps the sessions that no earlier pass of this start held back.
func (s *bootState) withoutHeldSessions(infos []*session.Info) []*session.Info {
	if len(s.heldSessions) == 0 {
		return infos
	}
	return bootSessionsFor(infos, func(info *session.Info) bool {
		if info == nil {
			return false
		}
		_, held := s.heldSessions[strings.TrimSpace(info.ID)]
		return !held
	})
}

// bootPassCanceled reports the end of the start. An error that carries a cancellation is no fault of its
// session.
func bootPassCanceled(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// holdFailedSessions holds back each session that a pass could not finish and returns how many there are.
// Both slices have the same order. A storage failure that the sessions share is returned instead. An
// unchanged session has no error and counts as readable, because its boot proof reads the database file.
func (s *bootState) holdFailedSessions(
	ctx context.Context, step string, infos []*session.Info, errs []error,
) (int, error) {
	readable := 0
	failures := make([]session.RecoveryFailure, 0)
	for index, info := range infos {
		switch {
		case errs[index] != nil:
			failures = append(failures, session.NewRecoveryFailure(info.ID, info.WorkspaceID, errs[index]))
		case info != nil:
			readable++
		}
	}
	if err := sharedSessionStorageFailure(readable, failures); err != nil {
		return 0, err
	}
	for index := range failures {
		s.holdSession(ctx, step, failures[index])
	}
	return len(failures), nil
}

// sharedSessionStorageFailure reports a storage that does not work: the pass could read no session, and
// two or more sessions failed with an input or output error. One damaged session never stops the start.
func sharedSessionStorageFailure(readable int, failures []session.RecoveryFailure) error {
	if readable > 0 || len(failures) < 2 {
		return nil
	}
	for index := range failures {
		if failures[index].Cause != session.RecoveryCauseIO {
			return nil
		}
	}
	return fmt.Errorf(
		"daemon: the storage of the sessions does not work: all %d session databases failed. "+
			"Check the disk and the permissions of the sessions folder, then start CompozyOS again. First failure, %s: %w",
		len(failures), failures[0].SessionID, failures[0].Err,
	)
}

// checkBootSessionStorage proves that the sessions folder accepts a file after a storage failure of a
// session. A full or read-only disk must stop the start, because it looks like many damaged sessions.
func (d *Daemon) checkBootSessionStorage(state *bootState) error {
	folder := strings.TrimSpace(d.homePaths.SessionsDir)
	failed := false
	for _, failure := range state.heldSessions {
		failed = failed || store.IsStorageUnavailable(failure.Err)
	}
	if folder == "" || !failed {
		return nil
	}
	if err := writeStorageCheckFile(folder); err != nil {
		return fmt.Errorf(
			"daemon: the sessions folder %q does not accept a file. "+
				"Check the free disk space and the permissions, then start CompozyOS again: %w", folder, err,
		)
	}
	return nil
}

func writeStorageCheckFile(folder string) (err error) {
	file, err := os.CreateTemp(folder, bootStorageCheckPattern)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close(), os.Remove(file.Name()))
	}()
	if _, err := file.Write(make([]byte, bootStorageCheckSize)); err != nil {
		return err
	}
	return file.Sync()
}
