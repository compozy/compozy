package terminal

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/sessionprocess"
)

const (
	previousUncertain = "previous_process_uncertain"
	portBusy          = "port_in_use"
)

func (m *Service) completeRunScan(ctx context.Context, port int) ([]procutil.ScannedProcess, bool) {
	for range 3 {
		if ctx.Err() != nil {
			break
		}
		snapshot, err := m.scan(ctx)
		if err != nil || !snapshot.Supported || !snapshot.Complete {
			continue
		}
		if port != 0 {
			procutil.EnrichProcesses(ctx, snapshot.Processes)
		}
		return snapshot.Processes, ctx.Err() == nil
	}
	return nil, false
}

func (m *Service) observedRun(ctx context.Context, r Record) ([]sessionprocess.Observation, bool) {
	source, ok := m.records.(observationReader)
	if !ok {
		return nil, false
	}
	rows, err := source.LoadProcessObservations(ctx)
	if err != nil {
		return nil, false
	}
	var result []sessionprocess.Observation
	for _, row := range rows {
		if row.TerminalID == string(r.ID) && row.TerminalRun == r.Run {
			result = append(result, row)
		}
	}
	return result, true
}

func sameProcess(p procutil.ScannedProcess, pid int, started time.Time, token string) bool {
	return pid > 1 && p.PID == pid && token != "" && token == p.KernelToken && !started.IsZero() &&
		started.Equal(p.StartedAt)
}

func (r Record) runMarker() string { return fmt.Sprintf("%s:%d", r.ID, r.Run) }

func belongsToRun(p procutil.ScannedProcess, r Record, observed []sessionprocess.Observation) bool {
	if p.TerminalRun != "" && p.TerminalRun != r.runMarker() {
		return false
	}
	if sameProcess(p, r.PID, r.ProcessStartedAt, r.KernelToken) {
		return true
	}
	return slices.ContainsFunc(observed, func(o sessionprocess.Observation) bool {
		return sameProcess(p, o.PID, o.StartedAt, o.KernelToken)
	})
}

func (r Record) port() int {
	if r.Ready == nil {
		return 0
	}
	return r.Ready.Port
}

func terminalPortOccupied(ctx context.Context, port int) bool {
	if port == 0 {
		return false
	}
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return true
	}
	return listener.Close() != nil
}

func listenerName(p procutil.ScannedProcess) string {
	if p.KernelName == "" || redact.String(p.KernelName) != p.KernelName || strings.ContainsAny(p.KernelName, "\r\n:") {
		return ""
	}
	return p.KernelName
}

// A marker alone can veto the start. Only an observed identity can authorize a signal.
func previousListener(
	r Record,
	observed []sessionprocess.Observation,
	rows []procutil.ScannedProcess,
) (*procutil.ScannedProcess, RelaunchInfo) {
	blocked := RelaunchInfo{State: RelaunchStopped, Reason: previousUncertain, Port: r.port()}
	var old *procutil.ScannedProcess
	var foreign *procutil.ScannedProcess
	for i := range rows {
		p := &rows[i]
		if p.Zombie || p.KernelThread {
			continue
		}
		listener := r.port() != 0 && slices.Contains(p.Ports, r.port())
		if belongsToRun(*p, r, observed) {
			if !listener || old != nil {
				return nil, blocked
			}
			old = p
			continue
		}
		if !runAbsent(r, observed, rows[i:i+1]) {
			return nil, blocked
		}
		if listener {
			foreign = p
		}
	}
	if foreign != nil {
		blocked.Process = listenerName(*foreign)
		blocked.Reason = portBusy
		return nil, blocked
	}
	return old, RelaunchInfo{}
}

func (m *Service) checkPreviousRun(ctx context.Context, r Record) RelaunchInfo {
	blocked := RelaunchInfo{State: RelaunchStopped, Reason: previousUncertain, Port: r.port()}
	if runtime.GOOS != "windows" {
		observed, ok := m.observedRun(ctx, r)
		if !ok {
			return blocked
		}
		rows, ok := m.completeRunScan(ctx, r.port())
		if !ok {
			return blocked
		}
		old, stop := previousListener(r, observed, rows)
		if stop.Reason != "" {
			return stop
		}
		if old != nil {
			current, err := m.lookupRecord(ctx, r.RunRef, true)
			if err != nil || current.Run != r.Run || current.State != EndedState || !current.Restartable ||
				current.Relaunch == nil ||
				current.Relaunch.State != RelaunchPending {
				return blocked
			}
			if !m.endPreviousListener(ctx, r, observed, *old) {
				return blocked
			}
		}
	}
	if terminalPortOccupied(ctx, r.port()) {
		blocked.Reason = portBusy
		return blocked
	}
	return RelaunchInfo{}
}

func (m *Service) endPreviousListener(
	ctx context.Context,
	r Record,
	observed []sessionprocess.Observation,
	old procutil.ScannedProcess,
) bool {
	// Check the port again. The signal helper checks the kernel token and start time at the signal.
	rows, ok := m.completeRunScan(ctx, r.port())
	if !ok {
		return false
	}
	target, stop := previousListener(r, observed, rows)
	if stop.Reason != "" || target == nil || !sameProcess(*target, old.PID, old.StartedAt, old.KernelToken) {
		return false
	}
	if err := procutil.SignalScannedGroupMembers(ctx, []procutil.ScannedProcess{*target}, syscall.SIGTERM); err != nil {
		return false
	}
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-wait.Done():
			return false
		case <-ticker.C:
			rows, ok = m.completeRunScan(wait, 0)
			if !ok {
				return false
			}
			if runAbsent(r, observed, rows) {
				return true
			}
		}
	}
}

func differentProcess(p procutil.ScannedProcess, token string, started time.Time) bool {
	return p.KernelToken != "" && token != "" && p.KernelToken != token ||
		!p.StartedAt.IsZero() && !started.IsZero() && !p.StartedAt.Equal(started)
}
