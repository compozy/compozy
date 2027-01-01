package sessionprocess

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

// Invariant: group inference requires a surviving exact identity in the same group.
// Owning layer/canonical suite: sessionprocess attribution; OS signal safety remains in procutil.
func TestGroupContinuity(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	owner := Owner{SessionID: "sess-test", ProfileID: "profile-test", WorkspaceID: "ws-test"}
	anchor := Observation{
		PID: 501, StartedAt: start,
		Owner:           owner,
		PGID:            500,
		FirstSeen:       start,
		GroupObservedAt: start,
		Attribution:     "lineage",
	}
	cases := []struct {
		name string
		rows []procutil.ScannedProcess
		want int
	}{
		{
			"Should retain an observed member and discover its later group member",
			[]procutil.ScannedProcess{
				{PID: 501, PPID: 1, PGID: 500, StartedAt: start},
				{PID: 502, PPID: 1, PGID: 500, StartedAt: start.Add(time.Second)},
			},
			2,
		},
		{
			"Should refuse a recycled PID and PGID without continuity",
			[]procutil.ScannedProcess{
				{PID: 501, PPID: 1, PGID: 500, StartedAt: start.Add(time.Hour)},
				{PID: 502, PPID: 1, PGID: 500, StartedAt: start.Add(time.Hour)},
			},
			0,
		},
		{
			"Should retain a moved identity without adopting its new group peers",
			[]procutil.ScannedProcess{
				{PID: 501, PPID: 1, PGID: 700, StartedAt: start},
				{PID: 502, PPID: 1, PGID: 700, StartedAt: start.Add(time.Second)},
			},
			1,
		},
		{
			"Should refuse a group member born before the observation anchor",
			[]procutil.ScannedProcess{
				{PID: 501, PPID: 1, PGID: 500, StartedAt: start},
				{PID: 502, PPID: 1, PGID: 500, StartedAt: start.Add(-time.Second)},
			},
			1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			service := &Service{
				source:       attributionSource{},
				observations: map[Identity]Observation{anchor.Identity: anchor},
			}
			_, rows, err := service.reconcile(
				t.Context(),
				procutil.ProcessSnapshot{Supported: true, ScannedAt: start.Add(time.Hour), Processes: tc.rows},
				[]Owner{owner},
				nil,
				true,
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != tc.want {
				t.Fatalf("rows=%+v, want %d", rows, tc.want)
			}
		})
	}
}

// Invariant: startup cannot expose an agent as a killable session descendant.
// Owning layer/canonical suite: sessionprocess attribution, including recovery of retained identities.
func TestAgentStartupProtection(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t.Run("Should verify each parent age before reusing its ancestry without modifying the scan", func(t *testing.T) {
		t.Parallel()
		pid := os.Getpid() + 100
		live := Owner{SessionID: "agent", LeaderPID: pid, LeaderStartedAt: start, Live: true}
		input := []procutil.ScannedProcess{
			{PID: pid, PPID: 1, PGID: pid, StartedAt: start},
			{PID: pid + 1, PPID: pid, PGID: pid + 1, StartedAt: start.Add(time.Second)},
			{PID: pid + 2, PPID: pid + 1, PGID: pid + 2, StartedAt: start.Add(2 * time.Second)},
			{PID: pid + 3, PPID: pid + 1, PGID: pid + 3, StartedAt: start},
		}
		service := &Service{source: attributionSource{}}
		raw := procutil.ProcessSnapshot{Supported: true, ScannedAt: start.Add(time.Minute), Processes: input}
		_, rows, err := service.reconcile(t.Context(), raw, []Owner{live}, nil, true)
		if err != nil || len(rows) != 2 {
			t.Fatalf("rows = %+v, error = %v", rows, err)
		}
		for i, row := range rows {
			if row.PID != pid+i+1 || row.Kind != kindTool || row.Owner.SessionID != live.SessionID {
				t.Fatalf("unexpected ownership: %+v", row)
			}
			if input[i+1].SessionID != "" {
				t.Fatal("projected ownership changed the source snapshot")
			}
		}
	})
	process := procutil.ScannedProcess{PID: 501, PPID: 1, PGID: 501, StartedAt: start, SessionID: "sess-starting"}
	owner := Owner{SessionID: process.SessionID, ProfileID: "profile-test", Live: true, Starting: true}
	for _, retained := range []bool{false, true} {
		name := "Should hide a newly marked agent until its leader identity is published"
		if retained {
			name = "Should hide a retained identity during agent recovery"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service := &Service{source: attributionSource{}, observations: make(map[Identity]Observation)}
			if retained {
				service.observations[identity(process)] = Observation{
					Identity: identity(process),
					Owner:    owner,
					PGID:     process.PGID,
				}
			}
			snapshot := procutil.ProcessSnapshot{
				Supported: true,
				ScannedAt: start,
				Processes: []procutil.ScannedProcess{process},
			}
			_, rows, err := service.reconcile(t.Context(), snapshot, []Owner{owner}, nil, true)
			if err != nil || len(rows) != 0 {
				t.Fatalf("starting agent exposed: rows=%+v err=%v", rows, err)
			}
			published := owner
			published.Starting, published.LeaderPID, published.LeaderStartedAt = false, process.PID, start
			_, rows, err = service.reconcile(t.Context(), snapshot, []Owner{published}, nil, true)
			if err != nil || len(rows) != 0 {
				t.Fatalf("published agent exposed: rows=%+v err=%v", rows, err)
			}
		})
	}
	// A kernel identity grants lineage across clock corrections; an uncertain
	// published PID stays protected without granting lineage to a reused process.
	for _, tc := range []struct {
		name, token string
		want        int
	}{
		{"Should protect the leader and retain lineage after a clock correction", "boot:123", 1},
		{"Should protect an uncertain leader PID without adopting reused ancestry", "boot:456", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			leader := process
			leader.KernelToken = "boot:123"
			published := owner
			published.Starting = false
			published.LeaderPID = leader.PID
			published.LeaderStartedAt = start.Add(time.Hour)
			published.LeaderKernelToken = tc.token
			child := procutil.ScannedProcess{PID: 502, PPID: leader.PID, PGID: 502, StartedAt: start.Add(time.Second)}
			service := &Service{source: attributionSource{}, observations: make(map[Identity]Observation)}
			_, rows, err := service.reconcile(t.Context(), procutil.ProcessSnapshot{
				Supported: true, ScannedAt: start.Add(time.Hour), Processes: []procutil.ScannedProcess{leader, child},
			}, []Owner{published}, nil, true)
			if err != nil || len(rows) != tc.want {
				t.Fatalf("rows=%+v error=%v", rows, err)
			}
			if len(rows) != 0 && (rows[0].PID != child.PID || rows[0].Kind != "tool") {
				t.Fatalf("wrong lineage: %+v", rows)
			}
		})
	}
}

type attributionSource struct{}

func (attributionSource) ProcessActivity() (bool, Activity) { return false, ActivityIdle }

func (attributionSource) Owners(context.Context) ([]Owner, error) { return nil, nil }
func (attributionSource) Owner(context.Context, string) (Owner, bool, error) {
	return Owner{}, false, nil
}
func (attributionSource) OrphanOwner(context.Context, procutil.ScannedProcess) (Owner, bool, error) {
	return Owner{}, false, nil
}
func (attributionSource) Terminals(context.Context) ([]Terminal, error)            { return nil, nil }
func (attributionSource) CloseTerminal(context.Context, Process) error             { return nil }
func (attributionSource) ProcessesChanged(context.Context, string)                 {}
func (attributionSource) RecordTermination(context.Context, Process, Result) error { return nil }

// Invariant: open process lists refresh on identity or displayed-data changes, not just counts.
// Owning layer/canonical suite: sessionprocess observed-process attribution and catalog changes.
func TestProcessCatalogChanges(t *testing.T) {
	t.Parallel()
	original := Process{
		PID: 501, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Owner: Owner{SessionID: "sess-test"}, Kind: "background", Attribution: "env",
		Command: "node server.js", CWD: "/project", Ports: []int{3000},
	}
	t.Run("Should retain details only for identical processes and report removed owners", func(t *testing.T) {
		t.Parallel()
		removed := Process{PID: 502, Owner: Owner{SessionID: "removed"}}
		reused := Process{PID: 503, Owner: Owner{SessionID: "replacement"}, Ports: []int{8000}}
		previous := indexProcesses([]Process{original, removed, reused})
		next := []Process{original, reused}
		next[0].CWD, next[0].Command, next[0].Ports = "", "", nil
		next[1].StartedAt, next[1].Ports = original.StartedAt, nil
		service := &Service{}
		service.enrich(t.Context(), next, false, previous)
		if !sameProcessView(&original, &next[0]) || len(next[1].Ports) != 0 {
			t.Fatalf("unexpected process details: %+v", next)
		}
		if got := changedProcessSessions(previous, next); !slices.Equal(got, []string{"removed", "replacement"}) {
			t.Fatalf("changed sessions = %v", got)
		}
	})
	cases := []struct {
		name   string
		change func(*Process)
		want   []string
	}{
		{
			"Should refresh when a process is replaced without changing counts or ports",
			func(p *Process) { p.PID++ },
			[]string{"sess-test"},
		},
		{
			"Should refresh when a PID is reused",
			func(p *Process) { p.StartedAt = p.StartedAt.Add(time.Second) },
			[]string{"sess-test"},
		},
		{
			"Should refresh when command arguments change",
			func(p *Process) { p.Command = "node worker.js" },
			[]string{"sess-test"},
		},
		{
			"Should refresh when the working directory changes",
			func(p *Process) { p.CWD = "/other" },
			[]string{"sess-test"},
		},
		{
			"Should refresh both owners when attribution moves",
			func(p *Process) { p.Owner.SessionID = "sess-other" },
			[]string{"sess-other", "sess-test"},
		},
		{
			"Should avoid a notification for unchanged displayed data",
			func(*Process) {},
			nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			next := original
			tc.change(&next)
			got := changedProcessSessions(indexProcesses([]Process{original}), []Process{next})
			if !slices.Equal(got, tc.want) {
				t.Fatalf("changed sessions = %v, want %v", got, tc.want)
			}
		})
	}
}

// Invariant: a failed audit write never skips later authorized terminations, and the failure remains visible.
// Owning layer/canonical suite: sessionprocess orchestration, with terminal/audit I/O boundaries stubbed.
func TestTerminationAuditFailure(t *testing.T) {
	t.Parallel()
	t.Run("Should attempt every selected terminal despite an audit failure", func(t *testing.T) {
		t.Parallel()
		source := &failingAuditSource{failure: errors.New("audit storage unavailable")}
		service := &Service{source: source}
		ids := []Identity{{PID: 900001}, {PID: 900002}}
		indexed := map[Identity]Process{}
		for _, id := range ids {
			indexed[id] = Process{PID: id.PID, TerminalID: "terminal", Owner: Owner{SessionID: "sess-test"}}
		}
		results, err := service.terminateTargets(t.Context(), ids, indexed)
		if !errors.Is(err, source.failure) || len(results) != 2 || source.closes.Load() != 2 || source.audits != 2 {
			t.Fatalf("results=%v closes=%d audits=%d error=%v", results, source.closes.Load(), source.audits, err)
		}
	})
}

type failingAuditSource struct {
	attributionSource
	failure error
	closes  atomic.Int32
	audits  int
}

func (s *failingAuditSource) CloseTerminal(context.Context, Process) error {
	s.closes.Add(1)
	return nil
}
func (s *failingAuditSource) RecordTermination(context.Context, Process, Result) error {
	s.audits++
	return s.failure
}

// Invariant: summary ports describe the same background/terminal population as its count.
// Owning layer/canonical suite: sessionprocess summary projection.
func TestProcessSummaryPorts(t *testing.T) {
	t.Parallel()
	t.Run("Should count only non-tool roots and merge the ports of their session", func(t *testing.T) {
		t.Parallel()
		a, b := Owner{SessionID: "a"}, Owner{SessionID: "b"}
		rows := []Process{
			{PID: 10, Owner: a, Kind: kindTool, Ports: []int{80}},
			{PID: 11, Owner: a, PPID: 10, Kind: kindBackground, Ports: []int{8000}},
			{PID: 12, Owner: a, Kind: kindTerminal, Ports: []int{8000, 4000}},
			{PID: 13, Owner: b, Kind: kindBackground, Ports: []int{5000}},
		}
		assignTrees(rows)
		got := summarize(Snapshot{Supported: true, Processes: rows})
		if got["a"].Trees != 1 || got["b"].Trees != 1 ||
			!slices.Equal(got["a"].Ports, []int{4000, 8000}) || !slices.Equal(got["b"].Ports, []int{5000}) {
			t.Fatalf("summaries = %+v", got)
		}
		if rows[3].TreeRole != TreeRoleLead || rows[3].Tree != identity(rows[3].ScannedProcess) ||
			!slices.Equal(rows[2].Ports, []int{8000, 4000}) {
			t.Fatalf("unexpected process details: %+v", rows)
		}
	})
	t.Run("Should leave foreground tool ports in the detailed list only", func(t *testing.T) {
		t.Parallel()
		owner := Owner{SessionID: "sess-test"}
		summaries := summarize(Snapshot{Supported: true, Processes: []Process{
			{Owner: owner, Kind: "background", Ports: []int{3000}},
			{Owner: owner, Kind: "tool", Ports: []int{4000}},
			{Owner: owner, Kind: "terminal", Ports: []int{5000}},
		}})
		got := summaries[owner.SessionID]
		if got.Background != 1 || got.Terminals != 1 || !slices.Equal(got.Ports, []int{3000, 5000}) {
			t.Fatalf("summary=%+v", got)
		}
	})
}

// Invariant: persisted kernel identity survives clock steps but never PID reuse or reboot.
// Owner/canonical suite: sessionprocess attribution.
func TestRetainedKernelIdentity(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, token string
		want        bool
	}{
		{"Should retain after a wall clock step", "boot:123", true},
		{"Should reject PID reuse", "boot:456", false},
		{"Should reject another boot", "other:123", false},
		{"Should reject missing kernel evidence", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			old := Observation{PID: 501, StartedAt: start, KernelToken: "boot:123",
				Owner: Owner{SessionID: "retained", ProfileID: "default"}, PGID: 500,
				FirstSeen: start, GroupObservedAt: start, Attribution: "lineage"}
			current := procutil.ScannedProcess{PID: 501, PPID: 1, PGID: 500,
				StartedAt: start.Add(time.Hour), KernelToken: tc.token}
			service := &Service{source: attributionSource{}, observations: map[Identity]Observation{old.Identity: old}}
			next, rows, err := service.reconcile(t.Context(), procutil.ProcessSnapshot{
				Supported: true, ScannedAt: start.Add(2 * time.Hour), Processes: []procutil.ScannedProcess{current},
			}, nil, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			if (len(rows) == 1) != tc.want {
				t.Fatalf("rows=%+v, want retained=%t", rows, tc.want)
			}
			if tc.want {
				retained := next[identity(current)]
				if retained.KernelToken != old.KernelToken || !retained.FirstSeen.Equal(old.FirstSeen) ||
					!retained.GroupObservedAt.Equal(current.StartedAt) {
					t.Fatalf("retained=%+v", retained)
				}
			}
		})
	}
}

// Invariant: a busy refresh retains an independently parented identity until the process exits.
// Owning layer and canonical suite: sessionprocess observed-process attribution, using a real process.
func TestBusyRefreshRetainsObservedProcess(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a detached observation and remove it after exit", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" {
			t.Skip("scoped process scans require Linux")
		}
		child := exec.CommandContext(t.Context(), "/bin/sh", "-c", "read release")
		procutil.ConfigureCommandSession(child)
		input, err := child.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if child.ProcessState != nil {
				return
			}
			if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill child: %v", err)
			}
			if err := child.Wait(); err != nil {
				if _, expected := errors.AsType[*exec.ExitError](err); !expected {
					t.Errorf("reap child: %v", err)
				}
			}
		})
		p, err := procutil.InspectProcess(child.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		owner := Owner{SessionID: "sess-retained", ProfileID: "default", Live: true, ToolBusy: true}
		id := identity(p)
		service := &Service{
			source: &resumedProcessSource{owner: owner}, store: discardObservations{},
			observations: map[Identity]Observation{
				id: {Identity: id, KernelToken: p.KernelToken, Owner: owner, PGID: p.PGID, Attribution: "lineage"},
			},
		}
		snap, err := service.refresh(t.Context(), false)
		if err != nil || len(snap.Processes) != 1 || identity(snap.Processes[0].ScannedProcess) != id ||
			snap.Processes[0].Kind != kindBackground {
			t.Fatalf("detached process not retained: snapshot=%+v err=%v", snap, err)
		}
		if _, err := io.WriteString(input, "release\n"); err != nil {
			t.Fatal(err)
		}
		if err := child.Wait(); err != nil {
			t.Fatal(err)
		}
		snap, err = service.refresh(t.Context(), false)
		if err != nil || len(snap.Processes) != 0 || len(service.observations) != 0 {
			t.Fatalf("exited process retained: snapshot=%+v observations=%+v err=%v", snap, service.observations, err)
		}
	})
}

// Invariant: a configured long stop gets its own wait budget and cleanup starts with a fresh bounded context.
// Owner/canonical suite: sessionprocess orchestration, observed at the source I/O boundary.
func TestAfterStopBudget(t *testing.T) {
	t.Parallel()
	t.Run("Should retain cleanup after the initial stop wait deadline", func(t *testing.T) {
		source := &cleanupDeadlineSource{seen: make(chan context.Context, 1)}
		service := &Service{runCtx: t.Context(), source: source, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		attempts := 0
		service.AfterStop("sess-test", func(context.Context) error {
			attempts++
			if attempts == 1 {
				return context.DeadlineExceeded
			}
			return nil
		})
		service.work.Wait()
		if attempts != 2 {
			t.Fatalf("await attempts = %d", attempts)
		}
		select {
		case <-source.seen:
		default:
			t.Fatal("cleanup did not run after retry")
		}
	})
	t.Run("Should preserve the configured wait budget and start a fresh cleanup deadline", func(t *testing.T) {
		source := &cleanupDeadlineSource{seen: make(chan context.Context, 1)}
		service := &Service{runCtx: t.Context(), source: source, stopBudget: 5 * time.Minute,
			logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		var waitCtx context.Context
		service.AfterStop("sess-test", func(ctx context.Context) error {
			waitCtx = ctx
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) < 4*time.Minute {
				t.Errorf("wait deadline=%v", deadline)
			}
			return nil
		})
		service.work.Wait()
		select {
		case cleanupCtx := <-source.seen:
			if cleanupCtx == waitCtx {
				t.Fatal("cleanup reused the wait context")
			}
		case <-time.After(time.Second):
			t.Fatal("cleanup did not start")
		}
		if !errors.Is(waitCtx.Err(), context.Canceled) {
			t.Fatalf("wait context not released: %v", waitCtx.Err())
		}
	})
}

// Invariant: the cleanup of a stopped session reports a captured process only while that exact process runs.
// Owner/canonical suite: sessionprocess orchestration with real OS identity checks.
func TestAfterStopReportsOnlyLiveProcesses(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("process inspection unsupported")
	}
	live, err := procutil.InspectProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	reused := live
	reused.StartedAt = live.StartedAt.Add(-time.Hour)
	child := exec.CommandContext(t.Context(), "/bin/sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	gone, inspectErr := procutil.InspectProcess(child.Process.Pid)
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("killed child reported success")
	}
	if inspectErr != nil {
		t.Fatal(inspectErr)
	}
	for _, tc := range []struct {
		name    string
		process procutil.ScannedProcess
		warns   bool
	}{
		{"Should accept a process that already exited", gone, false},
		{"Should accept a PID that a new process owns", reused, false},
		{"Should report a live process that lost its ownership evidence", live, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			service := &Service{
				runCtx: t.Context(), source: attributionSource{}, store: discardObservations{},
				observations: make(map[Identity]Observation), logger: slog.New(slog.NewTextHandler(&logs, nil)),
				snapshot: Snapshot{Supported: true, Processes: []Process{
					{ScannedProcess: tc.process, Owner: Owner{SessionID: "sess-stopped"}},
				}},
			}
			service.AfterStop("sess-stopped", func(context.Context) error { return nil })
			service.work.Wait()
			output := logs.String()
			if warned := strings.Contains(output, "Session process termination unverified"); warned != tc.warns {
				t.Fatalf("termination warning = %t, want %t:\n%s", warned, tc.warns, output)
			}
			if tc.warns && !strings.Contains(output, "process ownership could not be verified") {
				t.Fatalf("termination warning has no cause:\n%s", output)
			}
		})
	}
}

type cleanupDeadlineSource struct {
	attributionSource
	seen chan context.Context
}

func (s *cleanupDeadlineSource) Owners(ctx context.Context) ([]Owner, error) {
	deadline, ok := ctx.Deadline()
	if ctx.Err() != nil || !ok || time.Until(deadline) < time.Minute || time.Until(deadline) > 2*time.Minute {
		return nil, errors.New("cleanup context is not fresh and bounded")
	}
	s.seen <- ctx
	return nil, errors.New("stop at the inspection I/O boundary")
}

// Invariant: targets outside the authorized set reveal no host process state.
// Owning layer/canonical suite: sessionprocess termination authorization.
func TestUnauthorizedTerminationTargets(t *testing.T) {
	t.Run("Should return neutral outcomes for unauthorized targets", func(t *testing.T) {
		t.Parallel()
		service := &Service{}
		targets := []Identity{
			{PID: os.Getpid(), StartedAt: time.Unix(1, 0)},
			{PID: -1, StartedAt: time.Unix(1, 0)},
		}
		results, err := service.terminateTargets(t.Context(), targets, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != len(targets) {
			t.Fatalf("results=%v", results)
		}
		for i, result := range results {
			if result.Identity != targets[i] || result.Outcome != "unproven" ||
				result.Error != "process ownership could not be verified" {
				t.Fatalf("unauthorized target revealed state: %+v", result)
			}
		}
	})
	for _, tc := range []struct{ name, owner, outcome string }{
		{"Should report the exit of a process that the caller already saw", "sess-caller", "already_exited"},
		{"Should not report the exit of a process of another session", "sess-other", "unproven"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" {
				t.Skip("process inspection unsupported")
			}
			exitedProcess, err := procutil.InspectProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			exitedProcess.StartedAt = exitedProcess.StartedAt.Add(-time.Hour)
			service := &Service{
				runCtx: t.Context(), source: attributionSource{}, store: discardObservations{},
				observations: make(map[Identity]Observation), logger: slog.New(slog.DiscardHandler),
				snapshot: Snapshot{Supported: true, Processes: []Process{
					{ScannedProcess: exitedProcess, Owner: Owner{SessionID: tc.owner}},
				}},
			}
			results, err := service.Terminate(
				t.Context(), "sess-caller", []Identity{identity(exitedProcess)}, Targets,
				func(o Owner) bool { return o.SessionID == "sess-caller" },
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].Outcome != tc.outcome {
				t.Fatalf("Terminate() = %+v, want outcome %q", results, tc.outcome)
			}
		})
	}
}

// Invariant: cleanup registered before a resume cannot signal the new run's processes.
// Owning layer/canonical suite: sessionprocess orchestration with real OS identity checks.
func TestAfterStopPreservesResumedProcesses(t *testing.T) {
	t.Run("Should preserve new process identities after resume", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("process inspection unsupported")
		}
		leader, err := procutil.InspectProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		source := &resumedProcessSource{owner: Owner{SessionID: "sess-resumed", Live: true,
			LeaderPID: leader.PID, LeaderStartedAt: leader.StartedAt}}
		service := &Service{runCtx: t.Context(), source: source, store: discardObservations{},
			observations: make(map[Identity]Observation), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		release := make(chan struct{})
		service.AfterStop(source.owner.SessionID, func(ctx context.Context) error {
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		t.Cleanup(func() { service.work.Wait() })
		defer close(release)
		child := exec.CommandContext(t.Context(), "/bin/sleep", "60")
		procutil.ConfigureCommandSession(child)
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
			if err := child.Wait(); err != nil {
				if _, expectedExit := errors.AsType[*exec.ExitError](err); !expectedExit {
					t.Errorf("wait for resumed process cleanup: %v", err)
				}
			}
		}()
		snapshot, err := service.Refresh(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(snapshot.Processes, func(p Process) bool { return p.PID == child.Process.Pid }) {
			t.Fatal("new process was not attributed to the resumed session")
		}
		release <- struct{}{}
		service.work.Wait()
		if _, err := procutil.InspectProcess(child.Process.Pid); err != nil {
			t.Fatalf("old cleanup ended resumed work: %v", err)
		}
	})

	// Review regression: delayed cleanup stops the identities it captured, not the trees they head.
	t.Run("Should stop only a captured root when its tree gains a member before cleanup", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("process inspection unsupported")
		}
		leader, err := procutil.InspectProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		source := &resumedProcessSource{owner: Owner{SessionID: "sess-captured", Live: true,
			LeaderPID: leader.PID, LeaderStartedAt: leader.StartedAt}}
		service := &Service{runCtx: t.Context(), source: source, store: discardObservations{},
			observations: make(map[Identity]Observation), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		root := exec.CommandContext(t.Context(), "/bin/sh", "-c", "read start; sleep 60 & echo $!; wait")
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "COMPOZY_SESSION_ID=") {
				root.Env = append(root.Env, entry)
			}
		}
		procutil.ConfigureCommandSession(root)
		input, err := root.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := root.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := root.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := root.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
			if err := root.Wait(); err != nil {
				if _, expectedExit := errors.AsType[*exec.ExitError](err); !expectedExit {
					t.Errorf("wait for captured root: %v", err)
				}
			}
		}()
		captured, err := service.Refresh(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(captured.Processes) != 1 || captured.Processes[0].PID != root.Process.Pid {
			t.Fatalf("cleanup would capture more than the root: %+v", captured.Processes)
		}
		release := make(chan struct{})
		service.AfterStop(source.owner.SessionID, func(ctx context.Context) error {
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		t.Cleanup(func() { service.work.Wait() })
		defer close(release)
		if _, err := io.WriteString(input, "\n"); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(output).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		memberPID, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			member, err := os.FindProcess(memberPID)
			if err == nil {
				err = member.Kill()
			}
			if err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
		}()
		snapshot, err := service.Refresh(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		rootIdx := slices.IndexFunc(snapshot.Processes, func(p Process) bool { return p.PID == root.Process.Pid })
		memberIdx := slices.IndexFunc(snapshot.Processes, func(p Process) bool { return p.PID == memberPID })
		if rootIdx < 0 || memberIdx < 0 {
			t.Fatalf("captured tree not attributed: %+v", snapshot.Processes)
		}
		rootID := identity(snapshot.Processes[rootIdx].ScannedProcess)
		if snapshot.Processes[memberIdx].Tree != rootID {
			t.Fatalf("new member did not join the captured tree: %+v", snapshot.Processes[memberIdx])
		}
		release <- struct{}{}
		service.work.Wait()
		if !slices.Equal(source.terminated, []Identity{rootID}) {
			t.Fatalf("cleanup terminated=%v, want only captured root %v", source.terminated, rootID)
		}
		if _, err := procutil.InspectProcess(memberPID); err != nil {
			t.Fatalf("cleanup ended a member its tree gained after capture: %v", err)
		}
	})
}

type resumedProcessSource struct {
	attributionSource
	owner      Owner
	terminated []Identity
}

func (s *resumedProcessSource) RecordTermination(_ context.Context, p Process, _ Result) error {
	s.terminated = append(s.terminated, identity(p.ScannedProcess))
	return nil
}

func (s *resumedProcessSource) ProcessActivity() (bool, Activity) {
	if s.owner.Live && s.owner.ToolBusy {
		return true, ActivityTool
	}
	return s.owner.Live, ActivityIdle
}

func (s *resumedProcessSource) Owners(context.Context) ([]Owner, error) { return []Owner{s.owner}, nil }

// Owner resolves only this source's session, so host processes marked for other sessions stay
// unattributed and out of reach of the cleanup under test.
func (s *resumedProcessSource) Owner(_ context.Context, sessionID string) (Owner, bool, error) {
	return s.owner, sessionID == s.owner.SessionID, nil
}

type discardObservations struct{}

func (discardObservations) LoadProcessObservations(context.Context) ([]Observation, error) {
	return nil, nil
}
func (discardObservations) SaveProcessObservations(context.Context, []Observation, []Identity) error {
	return nil
}

// Invariant: a queued process capture obeys cancellation while another scan holds exclusivity.
// Owning layer/canonical suite: sessionprocess attribution and capture.
func TestProcessCaptureCancellation(t *testing.T) {
	t.Run("Should cancel a queued scan without waiting for its predecessor", func(t *testing.T) {
		t.Parallel()
		service := &Service{source: attributionSource{}}
		if err := service.lockPublication(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer service.publicationGate.Release(1)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := service.Refresh(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("queued refresh error = %v", err)
		}
	})
}

type gatedOwnersSource struct {
	attributionSource
	reads   atomic.Int32
	release chan struct{}
}

var errOwnersRead = errors.New("stop at the owner I/O boundary")

func (s *gatedOwnersSource) Owners(ctx context.Context) ([]Owner, error) {
	s.reads.Add(1)
	select {
	case <-s.release:
		return nil, errOwnersRead
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Invariant: callers of a full scan share one that starts after their call, and no caller inherits
// the cancellation of another.
// Owning layer/canonical suite: sessionprocess capture scheduling, stopped at the owner I/O boundary.
func TestSharedRefresh(t *testing.T) {
	t.Parallel()
	refresh := func(ctx context.Context, service *Service, result chan<- error) {
		_, err := service.Refresh(ctx)
		result <- err
	}
	t.Run("Should scan a checkout while an observation waits and commit refreshes in order", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			service, probe, store := newGatedRefresh(root)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			results := make(chan error, 2)
			go func() {
				_, err := service.refresh(ctx, false)
				results <- err
			}()
			synctest.Wait()
			if !slices.Equal(store.attempts, []int{101}) {
				t.Fatalf("initial writes = %v", store.attempts)
			}
			probe.row.SessionID = ""
			probe.row.PGID = 102
			go refresh(ctx, service, results)
			synctest.Wait()
			checkoutCtx, stop := context.WithTimeout(ctx, 10*time.Second)
			defer stop()
			snapshot, err := service.CheckoutSnapshot(checkoutCtx)
			if err != nil || !snapshot.Supported || snapshot.Incomplete || len(snapshot.Processes) != 1 ||
				snapshot.Processes[0].Owner.SessionID != "waiting" || snapshot.Processes[0].CWD != root {
				t.Fatalf("checkout during write admission = %+v, error = %v", snapshot, err)
			}
			if !slices.Equal(store.attempts, []int{101}) || len(store.committed) != 0 ||
				service.Summary("waiting").Supported {
				t.Fatalf("premature write or publication: attempts = %v, commits = %v", store.attempts, store.committed)
			}
			close(store.admit)
			for range 2 {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
			}
			if !slices.Equal(store.committed, []int{101, 102}) ||
				service.observations[identity(probe.row)].PGID != 102 ||
				len(service.snapshot.Processes) != 1 ||
				service.snapshot.Processes[0].PGID != 102 {
				t.Fatalf("commits = %v, snapshot = %+v", store.committed, service.snapshot)
			}
		})
	})

	t.Run("Should discard pending attribution after a canceled write and retry the observation", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			service, probe, store := newGatedRefresh(root)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go refresh(ctx, service, result)
			synctest.Wait()
			cancel()
			if err := <-result; !errors.Is(err, context.Canceled) || service.Summary("waiting").Supported {
				t.Fatalf("refresh after cancellation = %v", err)
			}
			probe.row.SessionID = ""
			snapshot, err := service.CheckoutSnapshot(t.Context())
			if err != nil || len(snapshot.Processes) != 1 || snapshot.Processes[0].Owner.SessionID != "" {
				t.Fatalf("checkout after cancellation = %+v, error = %v", snapshot, err)
			}
			probe.row.SessionID = "waiting"
			close(store.admit)
			if _, err := service.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(store.attempts, []int{101, 101}) || !slices.Equal(store.committed, []int{101}) {
				t.Fatalf("attempts = %v, commits = %v", store.attempts, store.committed)
			}
		})
	})

	t.Run("Should give the callers that arrive during a scan one later scan", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			source := &gatedOwnersSource{release: make(chan struct{})}
			service := &Service{source: source}
			results := make(chan error, 4)
			go refresh(t.Context(), service, results)
			synctest.Wait()
			for range 3 {
				go refresh(t.Context(), service, results)
			}
			synctest.Wait()
			if reads := source.reads.Load(); reads != 1 {
				t.Fatalf("scans during the first scan = %d, want 1", reads)
			}
			source.release <- struct{}{}
			source.release <- struct{}{}
			for range 4 {
				if err := <-results; !errors.Is(err, errOwnersRead) {
					t.Fatalf("refresh error = %v, want the shared scan error", err)
				}
			}
			if reads := source.reads.Load(); reads != 2 {
				t.Fatalf("scans for four callers = %d, want 2", reads)
			}
		})
	})

	t.Run("Should scan for the remaining callers after the first caller leaves", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			source := &gatedOwnersSource{release: make(chan struct{})}
			service := &Service{source: source}
			if err := service.lockPublication(t.Context()); err != nil {
				t.Fatal(err)
			}
			first, second := make(chan error, 1), make(chan error, 1)
			firstCtx, leave := context.WithCancel(t.Context())
			defer leave()
			go refresh(firstCtx, service, first)
			synctest.Wait()
			go refresh(t.Context(), service, second)
			synctest.Wait()
			leave()
			if err := <-first; !errors.Is(err, context.Canceled) {
				t.Fatalf("first refresh error = %v, want canceled", err)
			}
			service.publicationGate.Release(1)
			source.release <- struct{}{}
			if err := <-second; !errors.Is(err, errOwnersRead) {
				t.Fatalf("second refresh error = %v, want its own scan result", err)
			}
		})
	})
}

// Invariant: a session's rows group into one tree per logical thing it started. A row joins its
// nearest attributed ancestor, then its process-group leader; detached helpers of the same app
// bundle fold into the earlier tree; wrapper chains name the tree by the process they start.
// Owning layer/canonical suite: sessionprocess attribution, which labels trees for every surface.
func TestProcessTrees(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	owner := Owner{SessionID: "sess-trees", ProfileID: "profile-test", WorkspaceID: "ws-test"}
	const chrome = "/Applications/Google Chrome.app/Contents"
	const helpers = chrome + "/Frameworks/Google Chrome Framework.framework/Helpers"
	row := func(pid, ppid, pgid int, after time.Duration, kind, argv0, command string, ports ...int) Process {
		return Process{
			PID: pid, PPID: ppid, PGID: pgid, StartedAt: start.Add(after),
			Argv0: argv0, Command: command, Ports: ports,
			Owner: owner, Kind: kind,
		}
	}
	browser := []Process{
		row(100, 1, 100, 0, "background", "/opt/homebrew/bin/node", "node /Users/dev/.agent-browser/daemon.js"),
		row(110, 100, 110, time.Second, "background", chrome+"/MacOS/Google Chrome", "Google Chrome --headless", 9222),
		row(111, 1, 111, 2*time.Second, "background", helpers+"/chrome_crashpad_handler", "chrome_crashpad_handler"),
		row(113, 1, 113, 2*time.Second, "background", helpers+"/chrome_crashpad_handler", "chrome_crashpad_handler"),
		row(120, 110, 110, 3*time.Second, "background", helpers+"/Google Chrome Helper (GPU)", "helper --type=gpu"),
		row(121, 110, 110, 3*time.Second, "background", helpers+"/Google Chrome Helper (Renderer)", "renderer"),
		row(122, 1, 110, 4*time.Second, "background", helpers+"/Google Chrome Helper (Renderer)", "renderer"),
	}
	wrapped := []Process{
		row(200, 1, 200, 0, "background", "/opt/homebrew/bin/bun", "bun run proto dev"),
		row(201, 200, 200, time.Second, "background", "/opt/homebrew/bin/bun", "bun run --cwd web proto dev"),
		row(202, 201, 200, 2*time.Second, "background", "/opt/homebrew/bin/node", "node proto dev", 4400, 4401),
	}
	tool := []Process{
		row(300, 50, 300, 0, "tool", "/usr/local/go/bin/go", "go test ./..."),
		row(301, 300, 300, time.Second, "tool", "/usr/local/go/pkg/tool/compile", "compile"),
	}
	// A daemonized node beside the browser's node shares only a bin directory, never a bundle.
	unrelated := row(400, 1, 400, 5*time.Second, "background", "/opt/homebrew/bin/node", "node server.js", 3000)
	id := func(p Process) Identity { return identity(p.ScannedProcess) }
	cases := []struct {
		name     string
		rows     []Process
		root     Process
		lead     Process
		wrappers []Process
		members  int
		ports    []int
	}{
		{"Should fold a browser, its group, and its detached crash handlers into one tree",
			browser, browser[0], browser[0], nil, len(browser), []int{9222}},
		{"Should name a wrapper chain by the process it starts, outermost wrapper first",
			wrapped, wrapped[0], wrapped[2], wrapped[:2], len(wrapped), []int{4400, 4401}},
		{"Should keep a tool call and its children as one tool tree",
			tool, tool[0], tool[0], nil, len(tool), []int{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rows := append(slices.Clone(tc.rows), unrelated)
			assignTrees(rows)
			trees := Trees(rows)
			if len(trees) != 2 {
				t.Fatalf("trees=%+v, want the case tree and the unrelated server", trees)
			}
			tree := trees[0]
			if tree.Root != id(tc.root) || tree.Lead != id(tc.lead) || len(tree.Members) != tc.members ||
				tree.Kind != tc.root.Kind || !slices.Equal(tree.Ports, tc.ports) {
				t.Fatalf("tree=%+v", tree)
			}
			wrappers := make([]Identity, len(tc.wrappers))
			for i, w := range tc.wrappers {
				wrappers[i] = id(w)
			}
			if !slices.Equal(tree.Wrappers, wrappers) {
				t.Fatalf("wrappers=%v, want %v", tree.Wrappers, wrappers)
			}
			if trees[1].Root != id(unrelated) || len(trees[1].Members) != 1 {
				t.Fatalf("unrelated=%+v", trees[1])
			}
		})
	}

	// Lab regression: two daemonized browsers of one app are two trees, each with its own handler.
	t.Run("Should keep each instance of an app apart with the crash handler it started", func(t *testing.T) {
		t.Parallel()
		rows := slices.Clone(browser[:3])
		second := []Process{
			row(500, 1, 500, 10*time.Second, "background", "/opt/homebrew/bin/node", "node daemon.js --session b"),
			row(510, 500, 510, 11*time.Second, "background", chrome+"/MacOS/Google Chrome", "Google Chrome --headless"),
			row(
				511,
				1,
				511,
				12*time.Second,
				"background",
				helpers+"/chrome_crashpad_handler",
				"chrome_crashpad_handler",
			),
		}
		rows = append(rows, second...)
		assignTrees(rows)
		trees := Trees(rows)
		if len(trees) != 2 ||
			!slices.Equal(trees[0].Members, []Identity{id(browser[0]), id(browser[1]), id(browser[2])}) ||
			!slices.Equal(trees[1].Members, []Identity{id(second[0]), id(second[1]), id(second[2])}) {
			t.Fatalf("trees=%+v", trees)
		}
	})

	// Review regression: one install's daemonized server started twice is two trees, not helpers.
	t.Run("Should keep two daemonized copies of one program apart", func(t *testing.T) {
		t.Parallel()
		// Two daemonized browsers: the second never folds into the first through its crash handler.
		browsers := []Process{
			row(700, 1, 700, 0, "background", chrome+"/MacOS/Google Chrome", "Google Chrome --headless"),
			row(701, 1, 701, time.Second, "background", helpers+"/chrome_crashpad_handler", "chrome_crashpad_handler"),
			row(710, 1, 710, 2*time.Second, "background", chrome+"/MacOS/Google Chrome", "Google Chrome --headless"),
		}
		assignTrees(browsers)
		if trees := Trees(browsers); len(trees) != 2 || len(trees[1].Members) != 1 {
			t.Fatalf("browser trees=%+v", trees)
		}
		rows := []Process{
			row(600, 1, 600, 0, "background", "/opt/redis/redis-server", "redis-server --port 6379", 6379),
			row(601, 1, 601, time.Second, "background", "/opt/redis/redis-server", "redis-server --port 6380", 6380),
			// A different program of that install started much later is not a helper either.
			row(602, 1, 602, time.Hour, "background", "/opt/redis/redis-sentinel", "redis-sentinel", 26379),
		}
		assignTrees(rows)
		if trees := Trees(rows); len(trees) != 3 {
			t.Fatalf("trees=%+v", trees)
		}
	})

	// Review regression: background work re-parented out of a tool call stays left running.
	t.Run("Should keep a re-parented background process out of a tool call's group", func(t *testing.T) {
		t.Parallel()
		orphan := row(302, 1, 300, 2*time.Second, "background", "/opt/homebrew/bin/node", "node watcher.js")
		rows := append(slices.Clone(tool), orphan)
		assignTrees(rows)
		trees := Trees(rows)
		if len(trees) != 2 || trees[1].Root != id(orphan) || trees[1].Kind != "background" {
			t.Fatalf("trees=%+v", trees)
		}
		indexed := map[Identity]Process{}
		for _, p := range rows {
			indexed[id(p)] = p
		}
		if got := expandTrees(rows, indexed, nil, AllLeftRunning); !slices.Equal(got, []Identity{id(orphan)}) {
			t.Fatalf("all left running=%v", got)
		}
	})

	t.Run("Should count trees, not processes, and leave tool calls out of the badge", func(t *testing.T) {
		t.Parallel()
		rows := slices.Concat(browser, wrapped, tool)
		assignTrees(rows)
		summary := summarize(Snapshot{Supported: true, Processes: rows})[owner.SessionID]
		if summary.Trees != 2 || summary.Background != len(browser)+len(wrapped) {
			t.Fatalf("summary=%+v", summary)
		}
	})

	t.Run("Should stop whole trees, and leave tool calls out of all unless included", func(t *testing.T) {
		t.Parallel()
		rows := slices.Concat(browser, wrapped, tool)
		assignTrees(rows)
		indexed := make(map[Identity]Process)
		for _, p := range rows {
			indexed[id(p)] = p
		}
		// Stopping a renderer stops its browser: the daemon first, then every helper.
		got := expandTrees(rows, indexed, []Identity{id(browser[5])}, Targets)
		if len(got) != len(browser) || got[0] != id(browser[0]) {
			t.Fatalf("targets=%v", got)
		}
		if got := expandTrees(rows, indexed, nil, AllLeftRunning); len(got) != len(browser)+len(wrapped) {
			t.Fatalf("all left running=%v", got)
		}
		if got := expandTrees(rows, indexed, nil, AllIncludingTools); len(got) != len(rows) {
			t.Fatalf("all including tools=%v", got)
		}
		// Delayed cleanup stops what it captured, never members its trees gained since.
		if got := expandTrees(rows, indexed, []Identity{id(browser[0])}, Captured); !slices.Equal(
			got, []Identity{id(browser[0])},
		) {
			t.Fatalf("captured=%v", got)
		}
		// A member outside the caller's authority is never added; an unknown target stays to report.
		delete(indexed, id(wrapped[2]))
		unknown := Identity{PID: 999, StartedAt: start}
		got = expandTrees(rows, indexed, []Identity{id(wrapped[0]), unknown}, Targets)
		if !slices.Equal(got, []Identity{id(wrapped[0]), id(wrapped[1]), unknown}) {
			t.Fatalf("targets=%v", got)
		}
	})
}

// Invariant: demand polling hydrates owners only when a scan is due, while busy tools stay prompt.
// Owning layer: process scanner demand loop; canonical suite: observed-process attribution.
func TestProcessScanDemand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		live, busy bool
		wantReads  int64
	}{
		{name: "Should leave inactive owners unhydrated"},
		{name: "Should leave idle owners unhydrated between normal scans", live: true},
		{name: "Should immediately hydrate owners for busy tool scans", live: true, busy: true, wantReads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			source := &processDemandSource{live: tc.live, busy: tc.busy, observed: make(chan struct{}), cancel: cancel}
			service := &Service{
				source: source,
				logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
				done:   make(chan struct{}),
			}
			go service.run(ctx)
			select {
			case <-source.observed:
			case <-time.After(3 * time.Second):
				t.Fatal("process demand was not observed")
			}
			cancel()
			select {
			case <-service.done:
			case <-time.After(time.Second):
				t.Fatal("process demand loop did not stop")
			}
			if got := source.reads.Load(); got != tc.wantReads {
				t.Fatalf("owner reads = %d, want %d", got, tc.wantReads)
			}
		})
	}
}

type processDemandSource struct {
	attributionSource
	live, busy bool
	reads      atomic.Int64
	polls      int
	observed   chan struct{}
	cancel     context.CancelFunc
}

func (s *processDemandSource) ProcessActivity() (bool, Activity) {
	s.polls++
	if s.polls == 2 {
		s.cancel()
		close(s.observed)
		return false, ActivityIdle
	}
	if s.busy {
		return s.live, ActivityTool
	}
	return s.live, ActivityIdle
}
func (s *processDemandSource) Owners(context.Context) ([]Owner, error) {
	s.reads.Add(1)
	return nil, errors.New("stop before OS scan")
}

func newGatedRefresh(root string) (*Service, *checkoutProbe, *gatedObservationStore) {
	store := &gatedObservationStore{admit: make(chan struct{})}
	probe := &checkoutProbe{row: procutil.ScannedProcess{
		PID: os.Getpid() + 1, PGID: 101, StartedAt: time.Now(), SessionID: "waiting", CWD: root,
	}}
	return &Service{source: probe, probe: probe, store: store}, probe, store
}

type gatedObservationStore struct {
	discardObservations
	admit               chan struct{}
	attempts, committed []int
}

func (s *gatedObservationStore) SaveProcessObservations(
	ctx context.Context,
	updates []Observation,
	deletes []Identity,
) error {
	if len(updates) != 1 || len(deletes) != 0 {
		return errors.New("expected one observation update")
	}
	group := updates[0].PGID
	s.attempts = append(s.attempts, group)
	select {
	case <-s.admit:
		s.committed = append(s.committed, group)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type checkoutProbe struct {
	timedProcessSource
	row                   procutil.ScannedProcess
	block                 string
	tableIncomplete       bool
	directoriesIncomplete bool
}

func (p *checkoutProbe) Owners(ctx context.Context) ([]Owner, error) {
	if p.block == "owners" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return p.timedProcessSource.Owners(ctx)
}

func (p *checkoutProbe) Owner(ctx context.Context, id string) (Owner, bool, error) {
	if p.block == "attribution" {
		<-ctx.Done()
		return Owner{}, false, ctx.Err()
	}
	return p.attributionSource.Owner(ctx, id)
}

func (p *checkoutProbe) Terminals(ctx context.Context) ([]Terminal, error) {
	if p.block == "terminal owners" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, nil
}

func (p *checkoutProbe) scanTable(
	ctx context.Context,
	_ []Owner,
	_ []Terminal,
	_ bool,
) (procutil.ProcessSnapshot, error) {
	if p.block == "process table" {
		<-ctx.Done()
		return procutil.ProcessSnapshot{}, ctx.Err()
	}
	return procutil.ProcessSnapshot{
		Supported: true,
		Complete:  !p.tableIncomplete,
		ScannedAt: time.Now(),
		Processes: []procutil.ScannedProcess{p.row},
	}, nil
}

func (p *checkoutProbe) checkoutDirectories(
	ctx context.Context,
	rows []procutil.ScannedProcess,
) ([]procutil.ScannedProcess, bool, error) {
	if p.block == "working directories" {
		<-ctx.Done()
	}
	return rows, p.directoriesIncomplete, ctx.Err()
}

func TestCheckoutSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("Should retain a verified detached writer omitted by a pending refresh", func(t *testing.T) {
		t.Parallel()
		service, probe, _ := newGatedRefresh(t.TempDir())
		probe.row.SessionID, probe.row.KernelToken = "", "original"
		id := identity(probe.row)
		committed := Observation{Identity: id, KernelToken: "original", Owner: Owner{SessionID: "waiting"}}
		service.observations = map[Identity]Observation{id: committed}
		other := Identity{PID: id.PID + 1, StartedAt: id.StartedAt}
		service.pending = map[Identity]Observation{other: {Identity: other, Owner: Owner{SessionID: "other"}}}

		checkOwner := func(want string) {
			t.Helper()
			snapshot, err := service.CheckoutSnapshot(t.Context())
			if err != nil || snapshot.Incomplete || len(snapshot.Processes) != 1 ||
				snapshot.Processes[0].Owner.SessionID != want {
				t.Fatalf("checkout = %+v, error = %v, want session %q", snapshot, err, want)
			}
		}
		checkOwner("waiting")
		probe.row.KernelToken = "reused"
		checkOwner("")
		probe.row.KernelToken = "original"
		service.pending[id] = Observation{Identity: id, KernelToken: "original", Owner: Owner{SessionID: "new"}}
		checkOwner("new")
		if len(service.observations) != 1 || service.observations[id] != committed {
			t.Fatal("checkout modified the committed observations")
		}
	})

	for _, step := range []string{"owners", "lockScan", "process table", "working directories", "terminal owners", "attribution"} {
		t.Run("Should identify the deadline and cancellation during "+step, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				probe := &checkoutProbe{block: step, row: procutil.ScannedProcess{
					PID: os.Getpid() + 1, StartedAt: time.Now(), SessionID: "unknown",
				}}
				service := &Service{source: probe, probe: probe}
				if step == "lockScan" {
					if err := service.lockScan(t.Context()); err != nil {
						t.Fatal(err)
					}
					defer service.scanGate.Release(1)
				}
				for _, cause := range []error{context.DeadlineExceeded, context.Canceled} {
					ctx, cancel := context.WithTimeout(t.Context(), time.Second)
					done := make(chan error, 1)
					go func() {
						_, err := service.CheckoutSnapshot(ctx)
						done <- err
					}()
					if errors.Is(cause, context.Canceled) {
						synctest.Wait()
						cancel()
					}
					err := <-done
					cancel()
					if !errors.Is(err, cause) || !strings.Contains(err.Error(), step) {
						t.Fatalf("checkout error = %v, want %s and %v", err, step, cause)
					}
				}
			})
		})
	}

	for _, tc := range []struct {
		name               string
		table, directories bool
	}{
		{name: "Should block restore for an incomplete process table", table: true},
		{name: "Should block restore for an unverified working directory", directories: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			probe := &checkoutProbe{tableIncomplete: tc.table, directoriesIncomplete: tc.directories}
			service := &Service{source: probe, probe: probe}
			snapshot, err := service.CheckoutSnapshot(t.Context())
			if err != nil || !snapshot.Supported || !snapshot.Incomplete {
				t.Fatalf("incomplete checkout = %+v, error = %v", snapshot, err)
			}
		})
	}

	t.Run("Should refuse a safety decision until the earlier scan resolves ownership", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			service, probe, _ := newGatedRefresh(root)
			probe.block, probe.row.SessionID = "attribution", "unknown"
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := service.Refresh(ctx)
				done <- err
			}()
			synctest.Wait()
			probe.row.SessionID = ""
			checkoutCtx, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			snapshot, err := service.CheckoutSnapshot(checkoutCtx)
			if err != nil || !snapshot.Supported || !snapshot.Incomplete {
				t.Fatalf("unresolved attribution = %+v, error = %v", snapshot, err)
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("refresh error = %v", err)
			}
			snapshot, err = service.CheckoutSnapshot(t.Context())
			if err != nil || !snapshot.Supported || snapshot.Incomplete {
				t.Fatalf("scan after cancellation = %+v, error = %v", snapshot, err)
			}
		})
	})

	t.Run("Should include only the working directory of an external process in checkout scans", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
			t.Skip("process inspection unsupported")
		}
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		// The scan must keep each byte of the path.
		root = root + string(filepath.Separator) + "work tree\nsecond line"
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		child := exec.CommandContext(t.Context(), "/bin/sh", "-c", "read release || exit 0")
		child.Dir = root
		child.Env = []string{"PATH=/usr/bin:/bin"}
		input, err := child.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := input.Close(); err != nil {
				t.Errorf("close watcher input: %v", err)
			}
			if err := child.Wait(); err != nil {
				t.Errorf("wait for watcher: %v", err)
			}
		}()
		service := &Service{source: attributionSource{}, store: discardObservations{}}
		snapshot, err := service.CheckoutSnapshot(t.Context())
		if err != nil || !snapshot.Supported {
			t.Fatalf("checkout scan supported = %t, error = %v", snapshot.Supported, err)
		}
		if !slices.ContainsFunc(snapshot.Processes, func(p Process) bool {
			return p.CWD == root && p.Owner.SessionID == "" && p.PID == 0 && p.Command == "" && p.Argv0 == ""
		}) {
			t.Fatal("the checkout scan did not isolate the external working directory")
		}
		if len(service.snapshot.Processes) != 0 || len(service.observations) != 0 {
			t.Fatal("the checkout scan published an external process")
		}
		public, err := service.Refresh(t.Context())
		if err != nil || slices.ContainsFunc(public.Processes, func(p Process) bool {
			return p.PID == child.Process.Pid || p.CWD == root
		}) {
			t.Fatalf("the process list did not exclude the external watcher: %v", err)
		}
	})

	t.Run("Should identify the verified leader and attached tools in a protected group", func(t *testing.T) {
		t.Parallel()
		start := time.Unix(123, 0)
		pid := os.Getpid() + 1
		owner := Owner{SessionID: "session", LeaderPID: pid, LeaderStartedAt: start, Live: true}
		root := t.TempDir()
		raw := procutil.ProcessSnapshot{Supported: true, ScannedAt: start, Processes: []procutil.ScannedProcess{
			{PID: pid, PGID: pid, StartedAt: start, CWD: root},
			{PID: pid + 1, PGID: pid, PPID: pid, StartedAt: start, CWD: root},
			{PID: pid + 2, PGID: pid, PPID: 1, StartedAt: start, CWD: root, Zombie: true},
		}}
		service := &Service{source: attributionSource{}}
		scan, groups, err := service.attribute(t.Context(), raw, []Owner{owner}, nil, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := scan.checkoutSnapshot(groups, raw.ScannedAt, false)
		rows := snapshot.Processes
		if snapshot.Incomplete || len(rows) != 2 || !slices.ContainsFunc(rows, func(p Process) bool {
			return p.PID == pid && p.Owner == owner
		}) || !slices.ContainsFunc(rows, func(p Process) bool {
			return p.PID == pid+1 && p.Owner == owner && p.Kind == kindTool
		}) {
			t.Fatalf("runtime checkout rows = %+v", rows)
		}
		if len(scan.processes(groups)) != 0 {
			t.Fatal("the protected group reached the public inventory")
		}
	})

	t.Run("Should reject a session marker as proof of a reused leader PID", func(t *testing.T) {
		t.Parallel()
		start := time.Unix(123, 0)
		pid := os.Getpid() + 1
		owner := Owner{SessionID: "session", LeaderPID: pid, LeaderKernelToken: "original", Live: true}
		raw := procutil.ProcessSnapshot{Supported: true, ScannedAt: start, Processes: []procutil.ScannedProcess{{
			PID: pid, PGID: pid, StartedAt: start, SessionID: owner.SessionID, KernelToken: "reused", CWD: t.TempDir(),
		}}}
		service := &Service{source: attributionSource{}}
		scan, groups, err := service.attribute(t.Context(), raw, []Owner{owner}, nil, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := scan.checkoutSnapshot(groups, raw.ScannedAt, false)
		rows := snapshot.Processes
		if snapshot.Incomplete || len(rows) != 1 || rows[0].Owner.SessionID != owner.SessionID ||
			rows[0].Owner.LeaderPID != 0 {
			t.Fatalf("unverified runtime = %+v", rows)
		}
	})

	t.Run("Should exempt an unreadable opaque process only outside sessions and terminals", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		start := time.Unix(123, 0)
		pid := os.Getpid() + 1
		parent := procutil.ScannedProcess{PID: pid, PGID: pid, StartedAt: start, CWD: t.TempDir()}
		child := procutil.ScannedProcess{PID: pid + 1, PGID: pid, PPID: pid, StartedAt: start.Add(time.Second)}
		owner := Owner{SessionID: "session", ProfileID: "profile", LeaderPID: pid, LeaderStartedAt: start, Live: true}
		terminal := Terminal{ID: "terminal", PID: pid, StartedAt: start, Owner: owner}
		service := &Service{source: attributionSource{}}
		// A sandboxed browser renderer of the daemon user denies its directory like another user's process.
		for _, kind := range []struct {
			name      string
			otherUser bool
		}{{name: "another user", otherUser: true}, {name: "denied same user"}} {
			verified, incomplete, err := collectCheckoutDirectories(ctx, []procutil.ScannedProcess{child},
				func(int) (string, error) { return "", os.ErrPermission },
				func(int) (procutil.ScannedProcess, error) { return child, nil },
				func(int) bool { return kind.otherUser })
			if err != nil || incomplete || len(verified) != 1 {
				t.Fatalf(
					"%s before attribution = %+v, incomplete = %t, error = %v",
					kind.name,
					verified,
					incomplete,
					err,
				)
			}
			raw := procutil.ProcessSnapshot{
				Supported: true,
				ScannedAt: child.StartedAt,
				Processes: append(verified, parent),
			}
			for _, tc := range []struct {
				name      string
				owners    []Owner
				terminals []Terminal
				blocked   bool
			}{
				{name: "system service"},
				{name: "session descendant", owners: []Owner{owner}, blocked: true},
				{name: "terminal group member", terminals: []Terminal{terminal}, blocked: true},
			} {
				scan, groups, err := service.attribute(ctx, raw, tc.owners, tc.terminals, true, nil)
				if err != nil {
					t.Fatal(err)
				}
				snapshot := scan.checkoutSnapshot(groups, raw.ScannedAt, incomplete)
				found := slices.ContainsFunc(snapshot.Processes, func(p Process) bool {
					return p.PID == child.PID && p.CWD == "" && p.Owner.SessionID == owner.SessionID
				})
				if snapshot.Incomplete != tc.blocked || found != tc.blocked {
					t.Fatalf("%s %s snapshot = %+v", kind.name, tc.name, snapshot)
				}
			}
		}
	})

	t.Run("Should include an external PID 1 without disclosing its identity", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		scan := &attributionScan{
			selfPID: 2,
			byPID: map[int]*procutil.ScannedProcess{
				1: {PID: 1, CWD: root, Command: "external"},
				2: {PID: 2, CWD: t.TempDir()},
			},
		}
		snapshot := scan.checkoutSnapshot(nil, time.Now(), false)
		rows := snapshot.Processes
		if snapshot.Incomplete || len(rows) != 1 || rows[0].CWD != root || rows[0].PID != 0 || rows[0].Command != "" {
			t.Fatalf("external checkout rows = %+v", rows)
		}
	})
}

func TestCheckoutDirectoryIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should exclude kernel threads before reading the working directory", func(t *testing.T) {
		t.Parallel()
		kernel := procutil.ScannedProcess{PID: os.Getpid() + 1, KernelThread: true, StartedAt: time.Unix(11, 0)}
		verified, incomplete, err := collectCheckoutDirectories(t.Context(), []procutil.ScannedProcess{kernel},
			func(int) (string, error) {
				t.Error("read the working directory of a kernel thread")
				return "", os.ErrNotExist
			},
			func(int) (procutil.ScannedProcess, error) { return kernel, nil }, func(int) bool { return false })
		if err != nil || incomplete || len(verified) != 0 {
			t.Fatalf("verified = %v, incomplete = %t, error = %v", verified, incomplete, err)
		}
	})
	t.Run("Should refuse a live process with a missing cwd when foreign ownership is unproven", func(t *testing.T) {
		t.Parallel()
		p := procutil.ScannedProcess{PID: os.Getpid() + 1, StartedAt: time.Unix(11, 0)}
		for _, readErr := range []error{nil, os.ErrNotExist} {
			verified, incomplete, err := collectCheckoutDirectories(t.Context(), []procutil.ScannedProcess{p},
				func(int) (string, error) { return "", readErr },
				func(int) (procutil.ScannedProcess, error) { return p, nil }, func(int) bool { return false })
			scan := newAttributionScan(procutil.ProcessSnapshot{Processes: verified}, nil, 0)
			snapshot := scan.checkoutSnapshot(nil, time.Now(), incomplete)
			if err != nil || !snapshot.Incomplete || len(verified) != 0 {
				t.Fatalf("cwd error %v, snapshot = %+v, verified = %v, err = %v", readErr, snapshot, verified, err)
			}
		}
	})
	root := t.TempDir()
	for _, tc := range []struct {
		name                    string
		path                    string
		readErr, inspectErr     error
		reused, marked, foreign bool
		want                    error
	}{
		{name: "Should accept a verified directory", path: root},
		{name: "Should ignore an exited process", inspectErr: os.ErrNotExist, want: procutil.ErrProcessIdentityGone},
		{name: "Should ignore an exit during the read", inspectErr: procutil.ErrProcessIdentityGone, want: procutil.ErrProcessIdentityGone},
		{name: "Should retain a non-dumpable process of the same user for attribution", readErr: os.ErrPermission},
		{
			name:    "Should refuse a non-dumpable process with a session marker",
			readErr: os.ErrPermission, marked: true, want: errCheckoutScanIncomplete,
		},
		{name: "Should retain an unreadable system service for attribution", readErr: os.ErrPermission, foreign: true},
		{name: "Should retain an absent directory for another user", foreign: true},
		{name: "Should retain a readable directory for another user", path: root, foreign: true},
		{
			name:   "Should refuse a session marker without a directory after a change of user",
			marked: true, foreign: true, want: errCheckoutScanIncomplete,
		},
		{name: "Should refuse a reused PID across users", foreign: true, reused: true, want: errCheckoutScanIncomplete},
		{name: "Should refuse an absent directory for a live process", want: errCheckoutScanIncomplete},
		{name: "Should refuse an unverified process", path: root, inspectErr: os.ErrPermission, want: errCheckoutScanIncomplete},
		{name: "Should refuse a reused PID", path: root, reused: true, want: errCheckoutScanIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := procutil.ScannedProcess{PID: 1, StartedAt: time.Unix(11, 0), KernelToken: "original"}
			if tc.marked {
				p.SessionID = "session-with-changed-uid"
			}
			inspect := func(pid int) (procutil.ScannedProcess, error) {
				current := p
				current.PID = pid
				if tc.reused {
					current.KernelToken = "replacement"
				}
				return current, tc.inspectErr
			}
			err := verifyCheckoutDirectory(&p, tc.path, tc.readErr, inspect, func(int) bool { return tc.foreign })
			if !errors.Is(err, tc.want) || (err == nil && p.CWD != tc.path) || (err != nil && p.CWD != "") {
				t.Fatalf("directory = %q, error = %v, want %v", p.CWD, err, tc.want)
			}
		})
	}
}

type timedProcessSource struct {
	attributionSource
	started     time.Time
	level       atomic.Uint32
	appOnly     bool
	full, trees []time.Duration
}

func (s *timedProcessSource) ProcessActivity() (bool, Activity) {
	return !s.appOnly, Activity(s.level.Load())
}

func (s *timedProcessSource) Owners(context.Context) ([]Owner, error) {
	return []Owner{{SessionID: "waiting", Live: true}}, nil
}

func (s *timedProcessSource) scanTable(
	_ context.Context,
	_ []Owner,
	_ []Terminal,
	full bool,
) (procutil.ProcessSnapshot, error) {
	elapsed := time.Since(s.started)
	if full {
		s.full = append(s.full, elapsed)
	} else {
		s.trees = append(s.trees, elapsed)
	}
	return procutil.ProcessSnapshot{Supported: true, ScannedAt: time.Now(), Processes: []procutil.ScannedProcess{{
		PID: os.Getpid() + 1, PGID: 100, StartedAt: s.started, SessionID: "waiting",
	}}}, nil
}

func (*timedProcessSource) checkoutDirectories(
	_ context.Context,
	rows []procutil.ScannedProcess,
) ([]procutil.ScannedProcess, bool, error) {
	return rows, false, nil
}

func (s *timedProcessSource) enrich(_ context.Context, rows []Process, full bool, _ map[Identity]*Process) {
	if full && time.Since(s.started) > 0 && len(rows) > 0 {
		rows[0].Ports = []int{8080}
	}
}

func TestBackgroundScanLevels(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		appOnly, prompt bool
	}{
		{"Should scan an idle session once each thirty seconds with the app connected", false, false},
		{"Should scan once each thirty seconds with only the app connected", true, false},
		{"Should scan at each escalation and return to idle after the turn", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				source := &timedProcessSource{started: time.Now(), appOnly: tc.appOnly}
				service := &Service{
					source: source,
					probe:  source,
					store:  discardObservations{},
					done:   make(chan struct{}),
					logger: slog.Default(),
				}
				release := service.Acquire()
				defer release()
				if _, err := service.Refresh(ctx); err != nil {
					t.Fatal(err)
				}
				if len(service.Summary("waiting").Ports) != 0 {
					t.Fatal("new port appeared before the first idle scan")
				}
				go service.run(ctx)
				defer func() { cancel(); <-service.done }()
				advance := func(d time.Duration) { t.Helper(); time.Sleep(d); synctest.Wait() }
				advance(30 * time.Second)
				if !slices.Equal(service.Summary("waiting").Ports, []int{8080}) {
					t.Fatal("new port did not appear in the idle summary")
				}
				want := []time.Duration{0, 30 * time.Second}
				if tc.prompt {
					advance(750 * time.Millisecond)
					source.level.Store(uint32(ActivityTurn))
					advance(5250 * time.Millisecond)
					want = append(want, 31*time.Second, 36*time.Second)
					advance(750 * time.Millisecond)
					source.level.Store(uint32(ActivityTool))
					advance(5250 * time.Millisecond)
					want = append(want, 37*time.Second, 42*time.Second)
					source.level.Store(uint32(ActivityIdle))
					advance(30 * time.Second)
					want = append(want, 72*time.Second)
				} else {
					advance(30 * time.Second)
					want = append(want, 60*time.Second)
				}
				if !slices.Equal(source.full, want) {
					t.Fatalf("full scans = %v, want %v", source.full, want)
				}
				var trees []time.Duration
				if tc.prompt {
					for tick := 1; tick < 20; tick++ {
						trees = append(trees, 37*time.Second+time.Duration(tick)*250*time.Millisecond)
					}
				}
				if !slices.Equal(source.trees, trees) {
					t.Fatalf("tree scans = %v, want %v", source.trees, trees)
				}
			})
		})
	}
}

func TestRecordedTerminalDescendant(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the run after the leader exits and a child detaches [IT-011]", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
		owner := Owner{SessionID: "session", ProfileID: "profile", WorkspaceID: "project"}
		leader := procutil.ScannedProcess{PID: 701, PGID: 701, StartedAt: start, KernelToken: "leader"}
		child := procutil.ScannedProcess{
			PID:         702,
			PPID:        701,
			PGID:        702,
			StartedAt:   start.Add(time.Second),
			KernelToken: "child",
		}
		term := Terminal{
			ID:          "term-000000000abc",
			Run:         2,
			Owner:       owner,
			PID:         leader.PID,
			StartedAt:   start,
			KernelToken: leader.KernelToken,
		}
		service := &Service{source: attributionSource{}}
		snapshot := procutil.ProcessSnapshot{
			Supported: true,
			Complete:  true,
			ScannedAt: start.Add(time.Minute),
			Processes: []procutil.ScannedProcess{leader, child},
		}
		observations, _, err := service.reconcile(t.Context(), snapshot, []Owner{owner}, []Terminal{term}, true)
		if err != nil {
			t.Fatal(err)
		}
		service.observations = observations
		child.PPID = 1
		snapshot.Processes = []procutil.ScannedProcess{child}
		observations, _, err = service.reconcile(t.Context(), snapshot, []Owner{owner}, nil, true)
		got := observations[identity(child)]
		if err != nil || got.TerminalID != term.ID || got.TerminalRun != term.Run || got.KernelToken != "child" {
			t.Fatalf("detached child = %+v, %v", got, err)
		}
	})
}
