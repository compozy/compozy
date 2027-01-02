package terminal

import (
	"context"
	"net"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/sessionprocess"
)

func (m *Service) awaitReadiness(ctx context.Context, item *session) {
	if item == nil || item.record == nil {
		return
	}
	record := item.record
	r := &Record{RunRef: record.RunRef, SessionID: record.SessionID, Ready: record.Ready, PID: record.PID,
		ProcessStartedAt: record.ProcessStartedAt, KernelToken: record.KernelToken}
	limit := 60 * time.Second
	if r.Ready == nil {
		limit = 5 * time.Second
	}
	wait, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var pattern *regexp.Regexp
	if r.Ready != nil && r.Ready.Pattern != "" {
		pattern = regexp.MustCompile(r.Ready.Pattern)
	}
	var lastScan time.Time
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-item.done:
			return
		case <-wait.Done():
			if ctx.Err() != nil {
				return
			}
			state := RelaunchUnconfirmed
			if r.Ready == nil {
				state = RelaunchReady
			}
			item.finishReadiness(ctx, state)
			return
		case <-ticker.C:
			if !item.relaunchStarting() {
				return
			}
			if r.Ready == nil {
				continue
			}
			if pattern != nil {
				output, _ := item.ring.Snapshot()
				if !pattern.Match(output) {
					continue
				}
			} else if !m.listenerReady(wait, r, &lastScan) {
				continue
			}
			if wait.Err() == nil {
				item.finishReadiness(ctx, RelaunchReady)
				return
			}
		}
	}
}

func (s *session) relaunchStarting() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.info.Relaunch != nil && s.info.Relaunch.State == RelaunchStarting
}

func (s *session) finishReadiness(ctx context.Context, state string) {
	if s.setReadiness(ctx, state) || s.Info().State != terminalStateExited {
		return
	}
	// Wait for the exit path to persist the failed attempt before the worker reads it.
	select {
	case <-ctx.Done():
	case <-s.done:
	}
}

func (s *session) setReadiness(ctx context.Context, state string) bool {
	s.mu.Lock()
	if s.info.State != terminalStateRunning || !s.info.Restartable || s.manager.stopping.Load() {
		s.mu.Unlock()
		return false
	}
	result := RelaunchInfo{State: state, Port: s.record.port()}
	if err := s.manager.records.UpdateTerminalRelaunch(ctx, s.record.RunRef, result); err != nil {
		s.mu.Unlock()
		return false
	}
	s.info.Relaunch = &result
	info := s.infoSnapshotLocked()
	s.mu.Unlock()
	s.manager.notifyRelaunch(ctx, info)
	return true
}

func (m *Service) listenerReady(ctx context.Context, r *Record, lastScan *time.Time) bool {
	dial := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := dial.DialContext(ctx, "tcp", net.JoinHostPort("localhost", strconv.Itoa(r.port())))
	if err != nil {
		return false
	}
	_ = conn.Close()
	// An accepting proxy can keep the port open for the entire readiness window.
	if time.Since(*lastScan) < 2*time.Second {
		return false
	}
	*lastScan = time.Now()
	snapshot, err := procutil.ScanProcesses(ctx)
	if err != nil || !snapshot.Supported {
		return false
	}
	procutil.EnrichProcesses(ctx, snapshot.Processes)
	observed, ok := m.observedRun(ctx, *r)
	if !ok {
		return false
	}
	var listeners []sessionprocess.Observation
	for _, p := range snapshot.Processes {
		if !slices.Contains(p.Ports, r.port()) {
			continue
		}
		if p.KernelToken == "" || p.StartedAt.IsZero() || !listenerOfRun(p, *r, observed, snapshot.Processes) {
			return false
		}
		listeners = append(listeners, sessionprocess.Observation{TerminalID: string(r.ID), TerminalRun: r.Run,
			PID: p.PID, StartedAt: p.StartedAt, KernelToken: p.KernelToken,
			PGID: p.PGID, FirstSeen: m.now(), Attribution: "lineage", Owner: sessionprocess.Owner{
				SessionID: r.SessionID, WorkspaceID: r.WorkspaceID, ProfileID: r.ProfileID,
			}})
	}
	if len(listeners) == 0 {
		return false
	}
	if r.SessionID == "" {
		return true
	}
	store, ok := m.records.(sessionprocess.Store)
	return ok && store.SaveProcessObservations(ctx, listeners, nil) == nil
}

func listenerOfRun(
	p procutil.ScannedProcess,
	r Record,
	observed []sessionprocess.Observation,
	rows []procutil.ScannedProcess,
) bool {
	if p.TerminalRun != "" && p.TerminalRun != r.runMarker() {
		return false
	}
	if belongsToRun(p, r, observed) {
		return true
	}
	// A marker is not evidence of parentage. Follow the live parent chain to a recorded process.
	parents := make(map[int]*procutil.ScannedProcess, len(rows))
	for i := range rows {
		parents[rows[i].PID] = &rows[i]
	}
	for p.PPID > 1 {
		parent := parents[p.PPID]
		if parent == nil || parent.Zombie || parent.StartedAt.After(p.StartedAt) {
			return false
		}
		delete(parents, p.PPID)
		if belongsToRun(*parent, r, observed) {
			return true
		}
		p = *parent
	}
	return false
}
