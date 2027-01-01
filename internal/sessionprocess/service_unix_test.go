//go:build darwin || linux

package sessionprocess_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: exact lineage identity survives reparenting and database reopen, then remains killable.
// Owning layer: sessionprocess; this is the first integration suite for the new domain.
func TestDurableLineage(t *testing.T) {
	t.Run(
		"Should retain an escaped protected process through restart and prune it after termination",
		func(t *testing.T) {
			ctx := t.Context()
			shell := exec.CommandContext(
				context.WithoutCancel(ctx),
				"/bin/sh",
				"-c",
				"sleep 9999 & echo $!; read release",
			)
			// Explicitly remove the marker so this invariant exercises lineage on both OSes.
			for _, entry := range os.Environ() {
				if !strings.HasPrefix(entry, "COMPOZY_SESSION_ID=") {
					shell.Env = append(shell.Env, entry)
				}
			}
			procutil.ConfigureCommandSession(shell)
			input, err := shell.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			output, err := shell.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := shell.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := input.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
					t.Errorf("close shell input: %v", err)
				}
				if shell.ProcessState == nil {
					if err := shell.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
						t.Errorf("kill shell: %v", err)
					}
					if err := shell.Wait(); err != nil {
						if _, expected := errors.AsType[*exec.ExitError](err); !expected {
							t.Errorf("wait for shell: %v", err)
						}
					}
				}
			})
			line, err := bufio.NewReader(output).ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil {
				t.Fatal(err)
			}
			child, err := procutil.InspectProcess(pid)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				p := child
				p.SessionID = "lineage-test"
				result := procutil.TerminateScannedProcesses(
					context.Background(),
					[]procutil.ScannedTermination{{Process: p, Lineage: true}},
					100*time.Millisecond,
				)[0]
				if result.Outcome != "terminated" && result.Outcome != "already_exited" {
					t.Errorf("clean up child: %+v", result)
				}
			})
			leader, err := procutil.InspectProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			source := &processSource{
				owner: sessionprocess.Owner{
					SessionID:       "sess-lineage",
					ProfileID:       store.DefaultProfileID,
					WorkspaceID:     "ws-lineage",
					Name:            "Lineage",
					LeaderPID:       os.Getpid(),
					LeaderStartedAt: leader.StartedAt,
					Live:            true,
				},
			}
			path := filepath.Join(t.TempDir(), "global.db")
			db, err := globaldb.OpenGlobalDB(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			service, err := sessionprocess.New(ctx, source, db, nil, 0)
			if err != nil {
				if closeErr := db.Close(ctx); closeErr != nil {
					t.Errorf("close database after initialization failure: %v", closeErr)
				}
				t.Fatal(err)
			}
			closed := false
			t.Cleanup(func() {
				if !closed {
					service.Shutdown()
					if err := db.Close(context.Background()); err != nil {
						t.Errorf("close database: %v", err)
					}
				}
			})
			snapshot, err := service.Refresh(ctx)
			if err != nil {
				t.Fatal(err)
			}
			process := findProcess(t, snapshot, pid)
			if process.Attribution != "lineage" || process.Kind != "tool" {
				t.Fatalf("attached process = %+v", process)
			}
			if _, err := io.WriteString(input, "release\n"); err != nil {
				t.Fatal(err)
			}
			if err := shell.Wait(); err != nil {
				t.Fatal(err)
			}
			source.mu.Lock()
			source.owner.Live = false
			source.owner.LeaderPID = 0
			source.mu.Unlock()
			snapshot, err = service.Refresh(ctx)
			if err != nil {
				t.Fatal(err)
			}
			process = findProcess(t, snapshot, pid)
			if process.Kind != "background" {
				t.Fatalf("reparented kind=%q", process.Kind)
			}
			service.Shutdown()
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			closed = true
			db, err = globaldb.OpenGlobalDB(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			service, err = sessionprocess.New(ctx, source, db, nil, 0)
			if err != nil {
				if closeErr := db.Close(ctx); closeErr != nil {
					t.Errorf("close database after initialization failure: %v", closeErr)
				}
				t.Fatal(err)
			}
			closed = false
			snapshot, err = service.Refresh(ctx)
			if err != nil {
				t.Fatal(err)
			}
			restored := findProcess(t, snapshot, pid)
			if restored.Attribution != "lineage" || !restored.StartedAt.Equal(child.StartedAt) {
				t.Fatalf("reloaded=%+v", restored)
			}
			results, err := service.Terminate(
				ctx,
				source.owner.SessionID,
				[]sessionprocess.Identity{{PID: pid, StartedAt: child.StartedAt}},
				sessionprocess.Targets,
				func(sessionprocess.Owner) bool { return true },
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].Outcome != "terminated" {
				t.Fatalf("results=%+v", results)
			}
			rows, err := db.LoadProcessObservations(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.PID == pid {
					t.Fatalf("dead identity retained: %+v", row)
				}
			}
		},
	)
}

func findProcess(t *testing.T, snapshot sessionprocess.Snapshot, pid int) sessionprocess.Process {
	t.Helper()
	for _, p := range snapshot.Processes {
		if p.PID == pid {
			return p
		}
	}
	t.Fatalf("pid %d absent from %+v", pid, snapshot.Processes)
	return sessionprocess.Process{}
}

type processSource struct {
	mu        sync.Mutex
	owner     sessionprocess.Owner
	ownersErr error
}

func (s *processSource) ProcessActivity() (bool, sessionprocess.Activity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner.Live && s.owner.ToolBusy {
		return true, sessionprocess.ActivityTool
	}
	return s.owner.Live, sessionprocess.ActivityIdle
}

func (s *processSource) Owners(context.Context) ([]sessionprocess.Owner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return []sessionprocess.Owner{s.owner}, s.ownersErr
}
func (s *processSource) Owner(_ context.Context, id string) (sessionprocess.Owner, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owner, id == s.owner.SessionID, nil
}
func (*processSource) Terminals(context.Context) ([]sessionprocess.Terminal, error) { return nil, nil }
func (*processSource) CloseTerminal(context.Context, sessionprocess.Process) error {
	return fmt.Errorf("unexpected terminal")
}
func (*processSource) ProcessesChanged(context.Context, string) {}
func (*processSource) RecordTermination(context.Context, sessionprocess.Process, sessionprocess.Result) error {
	return nil
}

func (*processSource) OrphanOwner(context.Context, procutil.ScannedProcess) (sessionprocess.Owner, bool, error) {
	return sessionprocess.Owner{}, false, nil
}

type observedProcessStore struct {
	sessionprocess.Store
	saving chan struct{}
}

func (s *observedProcessStore) SaveProcessObservations(
	ctx context.Context, updates []sessionprocess.Observation, deletes []sessionprocess.Identity,
) error {
	close(s.saving)
	return s.Store.SaveProcessObservations(ctx, updates, deletes)
}

// Invariant: transient startup inspection failures do not abort the daemon or publish unverified ownership.
// Owning layer/canonical suite: sessionprocess initialization and real persistence recovery.
func TestInitialProcessScanRecovery(t *testing.T) {
	t.Run("Should scan the checkout while SQLite delays the removal of a stale observation", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		stale := sessionprocess.Observation{
			PID: 1234, StartedAt: time.Unix(1, 0), FirstSeen: time.Unix(2, 0), Attribution: "lineage",
			Owner: sessionprocess.Owner{SessionID: "expired", ProfileID: store.DefaultProfileID},
		}
		if err := db.SaveProcessObservations(t.Context(), []sessionprocess.Observation{stale}, nil); err != nil {
			t.Fatal(err)
		}
		source := &processSource{ownersErr: errors.New("defer the first scan")}
		persistence := &observedProcessStore{Store: db, saving: make(chan struct{})}
		service, err := sessionprocess.New(t.Context(), source, persistence, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(service.Shutdown)
		source.mu.Lock()
		source.ownersErr = nil
		source.mu.Unlock()

		var refresh sync.WaitGroup
		defer refresh.Wait()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		refreshed := make(chan error, 1)
		var snapshot sessionprocess.Snapshot
		err = store.ExecuteWrite(ctx, db.DB(), func(context.Context, *store.WriteTx) error {
			refresh.Go(func() {
				_, err := service.Refresh(ctx)
				refreshed <- err
			})
			select {
			case <-persistence.saving:
			case err := <-refreshed:
				return fmt.Errorf("refresh ended before observation removal: %v", err)
			case <-ctx.Done():
				return ctx.Err()
			}
			var scanErr error
			snapshot, scanErr = service.CheckoutSnapshot(ctx)
			return scanErr
		})
		if err != nil || !snapshot.Supported {
			t.Fatalf("checkout scan during SQLite write: supported = %t, error = %v", snapshot.Supported, err)
		}
		if err := <-refreshed; err != nil {
			t.Fatal(err)
		}
		rows, err := db.LoadProcessObservations(ctx)
		if err != nil || len(rows) != 0 {
			t.Fatalf("observations after admission = %v, error = %v", rows, err)
		}
	})

	t.Run("Should recover inspection after an initial failure without failing initialization", func(t *testing.T) {
		source := &processSource{ownersErr: errors.New("process owners temporarily unavailable")}
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service, err := sessionprocess.New(t.Context(), source, db, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(service.Shutdown)
		if service.Summary("sess-test").Supported {
			t.Fatal("failed initial scan published a supported snapshot")
		}
		source.mu.Lock()
		source.ownersErr = nil
		source.mu.Unlock()
		snapshot, err := service.Refresh(t.Context())
		if err != nil || !snapshot.Supported {
			t.Fatalf("recovered snapshot=%+v error=%v", snapshot, err)
		}
	})
}

const terminationHelperEnv = "COMPOZY_SESSION_TERMINATION_HELPER"

// Invariant: a stop of several sessions is one operation. Every process gets SIGTERM before a grace period ends,
// each of them gets an audit row, and an unselected session keeps its process.
// Owning layer/canonical suite: sessionprocess termination with real processes.
func TestTerminateSessions(t *testing.T) {
	if os.Getenv(terminationHelperEnv) == "1" {
		exitAfterInputCloses()
		return
	}
	t.Run("Should stop the processes of the selected sessions together", func(t *testing.T) {
		source := &sessionTreeSource{}
		helpers := make(map[string]*terminationHelper)
		for _, id := range []string{"sess-tree-root", "sess-tree-child", "sess-tree-other"} {
			source.owners = append(source.owners, sessionprocess.Owner{
				SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-tree", Name: id,
			})
			helpers[id] = startTerminationHelper(t, id)
		}
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service, err := sessionprocess.New(t.Context(), source, db, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(service.Shutdown)
		selected := []string{"sess-tree-root", "sess-tree-child"}
		signaled := make(chan error, 1)
		go func() {
			// Each process waits for the signal of the other one. A stop in sequence would kill the first process.
			var failures []error
			for _, id := range selected {
				if line, err := helpers[id].output.ReadString('\n'); err != nil || line != "stopping\n" {
					failures = append(failures, fmt.Errorf("%s reported %q: %v", id, line, err))
				}
			}
			for _, id := range selected {
				failures = append(failures, helpers[id].input.Close())
			}
			signaled <- errors.Join(failures...)
		}()
		scans := source.scans.Load()
		results, err := service.TerminateSessions(t.Context(), selected, func(owner sessionprocess.Owner) bool {
			return owner.WorkspaceID == "ws-tree"
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != len(selected) {
			t.Fatalf("results = %+v, want one for each selected session", results)
		}
		if err := <-signaled; err != nil {
			t.Fatal(err)
		}
		for _, id := range selected {
			helper := helpers[id]
			if !slices.ContainsFunc(results, func(result sessionprocess.Result) bool {
				return result.PID == helper.pid && result.Outcome == "terminated"
			}) {
				t.Fatalf("results = %+v, want %s terminated", results, id)
			}
			if err := helper.wait(); err != nil {
				t.Fatalf("%s did not get time to exit: %v", id, err)
			}
		}
		if got := source.audited(); !slices.Equal(got, slices.Sorted(slices.Values(selected))) {
			t.Fatalf("audited sessions = %v, want %v", got, selected)
		}
		if got := source.scans.Load() - scans; got != 2 {
			t.Fatalf("session scans = %d, want one before and one after the stop", got)
		}
		if !procutil.Alive(helpers["sess-tree-other"].pid) {
			t.Fatal("the stop reached a session that was not selected")
		}
	})
}

type sessionTreeSource struct {
	processSource
	owners       []sessionprocess.Owner
	scans        atomic.Int32
	terminations []string
}

func (s *sessionTreeSource) Owners(context.Context) ([]sessionprocess.Owner, error) {
	s.scans.Add(1)
	return s.owners, nil
}

func (s *sessionTreeSource) Owner(context.Context, string) (sessionprocess.Owner, bool, error) {
	return sessionprocess.Owner{}, false, nil
}

func (s *sessionTreeSource) RecordTermination(
	_ context.Context,
	p sessionprocess.Process,
	_ sessionprocess.Result,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminations = append(s.terminations, p.Owner.SessionID)
	return nil
}

func (s *sessionTreeSource) audited() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(slices.Values(s.terminations))
}

// exitAfterInputCloses reports SIGTERM and then waits for its input to close.
func exitAfterInputCloses() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_, _ = io.Copy(io.Discard, os.Stdin)
	}()
	fmt.Print("ready\n")
	select {
	case <-signals:
		fmt.Print("stopping\n")
	case <-closed:
	}
	<-closed
}

type terminationHelper struct {
	pid    int
	input  io.Closer
	output *bufio.Reader
	wait   func() error
}

func startTerminationHelper(t *testing.T, sessionID string) *terminationHelper {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), executable, "-test.run=^TestTerminateSessions$")
	command.Env = append(
		os.Environ(),
		terminationHelperEnv+"=1",
		"COMPOZY_SESSION_ID="+sessionID,
		"COMPOZY_HOME="+t.TempDir(),
	)
	procutil.ConfigureCommandSession(command)
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	helper := &terminationHelper{
		pid: command.Process.Pid, input: input, output: bufio.NewReader(output), wait: sync.OnceValue(command.Wait),
	}
	t.Cleanup(func() {
		if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill %s: %v", sessionID, err)
		}
		if err := helper.wait(); err != nil {
			if _, expected := errors.AsType[*exec.ExitError](err); !expected && !errors.Is(err, context.Canceled) {
				t.Errorf("wait for %s: %v", sessionID, err)
			}
		}
	})
	if line, err := helper.output.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("%s start = %q, %v", sessionID, line, err)
	}
	return helper
}

func TestRestartSurvivorIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a reused PID or another terminal run (UT-023)", func(t *testing.T) {
		t.Parallel()
		at := time.Unix(1_800_000_000, 0)
		ref := sessionprocess.Survivor{PID: 4356, StartedAt: at, KernelToken: "token", TerminalRun: "term-a:1"}
		p := sessionprocess.Process{ScannedProcess: procutil.ScannedProcess{
			PID: ref.PID, StartedAt: at, KernelToken: ref.KernelToken, TerminalRun: ref.TerminalRun,
		}}
		if !ref.Matches(&p) {
			t.Fatal("the original process did not match")
		}
		p.StartedAt = at.Add(time.Second)
		if ref.Matches(&p) {
			t.Fatal("a reused PID matched")
		}
		p.StartedAt, p.TerminalRun = at, "term-a:2"
		if ref.Matches(&p) {
			t.Fatal("another run matched")
		}
		p.TerminalRun, p.KernelToken = ref.TerminalRun, "new-token"
		if ref.Matches(&p) {
			t.Fatal("another kernel token matched")
		}
	})
}
