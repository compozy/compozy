package sessionprocess

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sync/semaphore"
)

// CaptureTimeout bounds best-effort ownership capture before keeping descendants.
const CaptureTimeout = 2 * time.Second

const idleInterval = 30 * time.Second
const normalInterval = 5 * time.Second
const toolInterval = 250 * time.Millisecond

type processProbe interface {
	scanTable(context.Context, []Owner, []Terminal, bool) (procutil.ProcessSnapshot, error)
	checkoutDirectories(context.Context, []procutil.ScannedProcess) ([]procutil.ScannedProcess, bool, error)
	enrich(context.Context, []Process, bool, map[Identity]*Process)
}

var _ processProbe = (*Service)(nil)

type Service struct {
	runCtx     context.Context
	stopBudget time.Duration
	workMu     sync.Mutex
	closing    bool
	work       sync.WaitGroup

	source          Source
	store           Store
	logger          *slog.Logger
	scanOnce        sync.Once
	scanGate        *semaphore.Weighted
	publicationGate *semaphore.Weighted
	nextMu          sync.Mutex
	nextScan        *sharedScan // guarded by nextMu
	observations    map[Identity]Observation
	pending         map[Identity]Observation
	attributing     bool
	mu              sync.RWMutex
	snapshot        Snapshot
	summaries       map[string]Summary
	clients         atomic.Int64
	cancel          context.CancelFunc
	done            chan struct{}
	probe           processProbe
}

func New(
	ctx context.Context,
	source Source,
	persistence Store,
	logger *slog.Logger,
	stopBudget time.Duration,
) (*Service, error) {
	if source == nil || persistence == nil {
		return nil, errors.New("session processes: source and store are required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	saved, err := persistence.LoadProcessObservations(ctx)
	if err != nil {
		return nil, fmt.Errorf("load process observations: %w", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	s := &Service{
		runCtx:       runCtx,
		stopBudget:   max(2*time.Minute, stopBudget),
		source:       source,
		store:        persistence,
		logger:       logger,
		observations: make(map[Identity]Observation),
		summaries:    make(map[string]Summary),
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	for _, o := range saved {
		s.observations[o.Identity] = o
	}
	// The initial scan re-verifies every saved identity before making it visible.
	if _, err := s.Refresh(runCtx); err != nil {
		if runCtx.Err() != nil {
			cancel()
			return nil, err
		}
		// Inspection is optional at boot. Keep the empty unsupported snapshot until
		// a demand-driven retry succeeds; never publish unverified persisted rows.
		logger.Warn("Initial session process scan unavailable; will retry", "error", err)
	}
	go s.run(runCtx)
	return s, nil
}

func (s *Service) Shutdown() {
	s.workMu.Lock()
	s.closing = true
	s.cancel()
	s.workMu.Unlock()
	<-s.done
	s.work.Wait()
}
func (s *Service) Acquire() func() {
	s.clients.Add(1)
	return sync.OnceFunc(func() { s.clients.Add(-1) })
}
func (s *Service) Summary(sessionID string) Summary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	summary := s.summaries[sessionID]
	summary.Supported = s.snapshot.Supported
	summary.Ports = slices.Clone(summary.Ports)
	if summary.Ports == nil {
		summary.Ports = []int{}
	}
	return summary
}

func (s *Service) run(ctx context.Context) {
	defer close(s.done)
	lastFull := time.Now()
	ticker := time.NewTicker(toolInterval)
	defer ticker.Stop()
	previous := ActivityIdle
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			live, level := s.source.ProcessActivity()
			if !live && s.clients.Load() == 0 {
				previous = ActivityIdle
				continue
			}
			interval := normalInterval
			if level == ActivityIdle {
				interval = idleInterval
			}
			full := level > previous || now.Sub(lastFull) >= interval
			previous = level
			if !full && level != ActivityTool {
				continue
			}
			// Keep the cadence when the owner store or process table is unavailable.
			if full {
				lastFull = now
			}
			if _, err := s.refresh(ctx, full); err != nil && ctx.Err() == nil {
				s.logger.Warn("Scan session processes", "error", err)
			}
		}
	}
}

func (s *Service) initGates() {
	s.scanGate = semaphore.NewWeighted(1)
	s.publicationGate = semaphore.NewWeighted(1)
}

// Only OS inspection can delay another scan at this gate.
func (s *Service) lockScan(ctx context.Context) error {
	s.scanOnce.Do(s.initGates)
	return s.scanGate.Acquire(ctx, 1)
}

// Serialize publishers from the owner read through persistence and publication.
func (s *Service) lockPublication(ctx context.Context) error {
	s.scanOnce.Do(s.initGates)
	return s.publicationGate.Acquire(ctx, 1)
}

// refresh runs the periodic scan, which reads only the known trees between two full scans.
func (s *Service) refresh(ctx context.Context, full bool) (Snapshot, error) {
	if err := s.lockPublication(ctx); err != nil {
		return Snapshot{}, err
	}
	snap, changed, err := s.scan(ctx, full)
	s.publicationGate.Release(1)
	if err != nil {
		return Snapshot{}, err
	}
	for _, id := range changed {
		s.source.ProcessesChanged(ctx, id)
	}
	return snap, nil
}

func (s *Service) processProbe() processProbe {
	if s.probe != nil {
		return s.probe
	}
	return s
}

func (s *Service) scan(ctx context.Context, full bool) (Snapshot, []string, error) {
	owners, err := s.source.Owners(ctx)
	if err != nil {
		return Snapshot{}, nil, err
	}
	var terminals []Terminal
	if !full {
		terminals, err = s.source.Terminals(ctx)
		if err != nil {
			return Snapshot{}, nil, err
		}
	}
	if err := s.lockScan(ctx); err != nil {
		return Snapshot{}, nil, err
	}
	probe := s.processProbe()
	raw, err := probe.scanTable(ctx, owners, terminals, full)
	if err == nil && raw.Supported {
		s.mu.Lock()
		s.attributing = true
		s.mu.Unlock()
	}
	s.scanGate.Release(1)
	if err != nil {
		return Snapshot{}, nil, err
	}
	if !raw.Supported {
		snapshot := Snapshot{Supported: false, ScannedAt: raw.ScannedAt, Processes: []Process{}}
		s.mu.Lock()
		s.snapshot = snapshot
		s.mu.Unlock()
		return snapshot, nil, nil
	}
	next, rows, err := s.reconcileTable(ctx, raw, owners, terminals, full)
	// Checkout scans need the new identities before enrichment and persistence.
	s.mu.Lock()
	s.attributing, s.pending = false, next
	before := s.snapshot.Processes
	s.mu.Unlock()
	if err != nil {
		return Snapshot{}, nil, err
	}
	previous := indexProcesses(before)
	probe.enrich(ctx, rows, full, previous)
	assignTrees(rows)
	updates, deletes := observationChanges(s.observations, next)
	if len(updates)+len(deletes) > 0 {
		if err := s.store.SaveProcessObservations(ctx, updates, deletes); err != nil {
			s.mu.Lock()
			s.pending = nil
			s.mu.Unlock()
			return Snapshot{}, nil, fmt.Errorf("persist process observations: %w", err)
		}
	}
	snapshot := Snapshot{
		Supported: raw.Supported,
		ScannedAt: raw.ScannedAt,
		Duration:  time.Since(raw.ScannedAt),
		Processes: rows,
	}
	summaries := summarize(snapshot)
	changed := changedProcessSessions(previous, rows)
	s.mu.Lock()
	s.observations, s.pending = next, nil
	s.snapshot = snapshot
	s.summaries = summaries
	s.mu.Unlock()
	return snapshot, changed, nil
}

func (s *Service) reconcileTable(
	ctx context.Context, raw procutil.ProcessSnapshot, owners []Owner, terminals []Terminal, full bool,
) (map[Identity]Observation, []Process, error) {
	if full {
		var err error
		terminals, err = s.source.Terminals(ctx)
		if err != nil {
			return nil, nil, err
		}
	}
	return s.reconcile(ctx, raw, owners, terminals, full)
}

func (s *Service) scanTable(
	ctx context.Context, owners []Owner, terminals []Terminal, full bool,
) (procutil.ProcessSnapshot, error) {
	if full {
		return procutil.ScanProcesses(ctx)
	}
	if (runtime.GOOS == "linux" || runtime.GOOS == "darwin") && !s.hasGroupContinuity() {
		roots := make([]int, 0, len(owners))
		for _, owner := range owners {
			if owner.LeaderPID > 1 {
				roots = append(roots, owner.LeaderPID)
			}
		}
		watched := make([]int, 0, 1+len(s.observations)+len(terminals))
		watched = append(watched, os.Getpid())
		for id := range s.observations {
			watched = append(watched, id.PID)
		}
		for _, terminal := range terminals {
			watched = append(watched, terminal.PID)
		}
		return procutil.ScanProcessDescendants(ctx, roots, watched)
	}
	return procutil.ScanProcessTree(ctx)
}

func (s *Service) hasGroupContinuity() bool {
	// An unobserved group member may already have been reparented outside every known tree.
	for _, o := range s.observations {
		if !o.GroupObservedAt.IsZero() {
			return true
		}
	}
	return false
}

func (s *Service) enrich(ctx context.Context, rows []Process, full bool, previous map[Identity]*Process) {
	if full {
		if len(rows) > 0 {
			enriched := make([]procutil.ScannedProcess, len(rows))
			for i := range rows {
				enriched[i] = rows[i].ScannedProcess
			}
			procutil.EnrichProcesses(ctx, enriched)
			for i := range rows {
				rows[i].ScannedProcess = enriched[i]
			}
		}
	} else if len(rows) > 0 {
		for i := range rows {
			if old, ok := previous[identity(rows[i].ScannedProcess)]; ok {
				rows[i].Ports = old.Ports
				rows[i].CWD = old.CWD
				rows[i].Argv0 = old.Argv0
				rows[i].Command = old.Command
				rows[i].Home = old.Home
			}
		}
	}
}

func summarize(s Snapshot) map[string]Summary {
	out := make(map[string]Summary)
	for i := range s.Processes {
		p := &s.Processes[i]
		summary := out[p.Owner.SessionID]
		summary.Supported = s.Supported
		switch p.Kind {
		case kindBackground:
			summary.Background++
		case kindTerminal:
			summary.Terminals++
		default:
			continue
		}
		// Only the root determines whether the tree contributes to the badge.
		if p.Tree.PID == 0 || p.Tree == identity(p.ScannedProcess) {
			summary.Trees++
		}
		summary.Ports = append(summary.Ports, p.Ports...)
		out[p.Owner.SessionID] = summary
	}
	for id, summary := range out {
		if len(summary.Ports) > 1 {
			slices.Sort(summary.Ports)
			summary.Ports = slices.Compact(summary.Ports)
			out[id] = summary
		}
	}
	return out
}

func indexProcesses(rows []Process) map[Identity]*Process {
	index := make(map[Identity]*Process, len(rows))
	for i := range rows {
		index[identity(rows[i].ScannedProcess)] = &rows[i]
	}
	return index
}

// Consume the index to detect removals as well as changes to displayed process data.
func changedProcessSessions(previous map[Identity]*Process, after []Process) []string {
	changed := make(map[string]bool)
	for i := range after {
		p := &after[i]
		id := identity(p.ScannedProcess)
		old, exists := previous[id]
		if !exists || !sameProcessView(old, p) {
			changed[p.Owner.SessionID] = true
			if exists {
				changed[old.Owner.SessionID] = true
			}
		}
		delete(previous, id)
	}
	for _, p := range previous {
		changed[p.Owner.SessionID] = true
	}
	return slices.Sorted(maps.Keys(changed))
}

func sameProcessView(a, b *Process) bool {
	return a.Owner.SessionID == b.Owner.SessionID && a.Kind == b.Kind && a.Attribution == b.Attribution &&
		a.TerminalID == b.TerminalID && a.PGID == b.PGID && a.Argv0 == b.Argv0 &&
		a.Command == b.Command && a.CWD == b.CWD && slices.Equal(a.Ports, b.Ports) &&
		a.Tree == b.Tree && a.TreeRole == b.TreeRole
}
