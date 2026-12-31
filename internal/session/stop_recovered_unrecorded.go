package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
)

type processScanner func(context.Context) (procutil.ProcessSnapshot, error)

// unrecordedLaunch identifies a runtime bind that a daemon crash interrupted before the launched
// process identity became durable. A process may or may not have started.
func unrecordedLaunch(meta *store.SessionMeta) bool {
	return meta.ID != "" && meta.RuntimeStatus == store.SessionRuntimeBinding &&
		(meta.Liveness == nil || (meta.Liveness.SubprocessPID == 0 && meta.Liveness.SubprocessStartedAt == nil))
}

// verifyUnrecordedLaunchExit proves absence through the session marker that every launch puts in the
// environment. The session ID alone is enough to keep a process pending: a missing or changed secondary
// marker must not hide a survivor. Two complete scans cover a fork during the first enumeration.
//
// A survivor is reported and never signaled. Terminal and background work carries the same marker, so
// without a recorded identity it cannot be told apart from the launcher.
func verifyUnrecordedLaunchExit(ctx context.Context, sessionID string, scan processScanner) (bool, error) {
	for range 2 {
		snapshot, err := scan(ctx)
		if err != nil {
			return false, fmt.Errorf("session: scan for an unrecorded agent process: %w", err)
		}
		if !snapshot.Supported || !snapshot.Complete {
			return false, errors.New("session: process scan cannot prove that an unrecorded agent process exited")
		}
		var pids []int
		for i := range snapshot.Processes {
			p := &snapshot.Processes[i]
			if p.SessionID == sessionID && !p.Zombie && p.PID != os.Getpid() {
				pids = append(pids, p.PID)
			}
		}
		if len(pids) > 0 {
			slices.Sort(pids)
			return false, fmt.Errorf("session: processes %v still carry the marker of the interrupted session", pids)
		}
	}
	return true, nil
}
