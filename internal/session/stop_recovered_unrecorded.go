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

// unrecordedLaunchScans bounds the retries on a host where processes exit during each scan.
const unrecordedLaunchScans = 30

var errUnrecordedLaunchScan = errors.New("session: process scan cannot prove that an unrecorded agent process exited")

// verifyUnrecordedLaunchExit proves absence through the session marker that every launch puts in the
// environment. The session ID alone is enough to keep a process pending: a missing or changed secondary
// marker must not hide a survivor.
//
// A process that dies during a scan can leave a child that the scan did not list. The proof therefore needs
// two consecutive scans in which no process disappeared and no new zombie appeared.
//
// A survivor is reported and never signaled. Terminal and background work carries the same marker, so
// without a recorded identity it cannot be told apart from the launcher.
func verifyUnrecordedLaunchExit(ctx context.Context, sessionID string, scan processScanner) (bool, error) {
	clean := 0
	zombies := map[int]string{}
	for range unrecordedLaunchScans {
		snapshot, err := scan(ctx)
		if err != nil {
			return false, fmt.Errorf("session: scan for an unrecorded agent process: %w", err)
		}
		if !snapshot.Supported {
			return false, errUnrecordedLaunchScan
		}
		if pids := unrecordedLaunchSurvivors(sessionID, snapshot.Processes); len(pids) > 0 {
			return false, fmt.Errorf("session: processes %v still carry the marker of the interrupted session", pids)
		}
		current, known := map[int]string{}, true
		for i := range snapshot.Processes {
			if p := &snapshot.Processes[i]; p.Zombie {
				identity := p.KernelToken + p.StartedAt.String()
				current[p.PID] = identity
				known = known && zombies[p.PID] == identity
			}
		}
		zombies = current
		clean++
		if !snapshot.Complete || !known {
			clean = 0
		}
		if clean == 2 {
			return true, nil
		}
	}
	return false, errUnrecordedLaunchScan
}

func unrecordedLaunchSurvivors(sessionID string, processes []procutil.ScannedProcess) []int {
	var pids []int
	for i := range processes {
		if p := &processes[i]; p.SessionID == sessionID && !p.Zombie && p.PID != os.Getpid() {
			pids = append(pids, p.PID)
		}
	}
	slices.Sort(pids)
	return pids
}
