package worktree

import (
	"context"
	"fmt"
	"sync"

	"github.com/compozy/compozy/internal/diagnostics"
)

// discoveryScan is one read of the checkouts that Git lists for a workspace. It belongs to the
// service, so a reader that leaves cannot give its own cancellation to the next readers.
type discoveryScan struct {
	epoch      uint64
	done       chan struct{}
	entries    []GitWorktree
	diagnostic string
}

// discoveryScans holds the newest running scan of each workspace. The cacheMu of the service
// guards latest and closed.
type discoveryScans struct {
	ctx    context.Context
	cancel context.CancelFunc
	latest map[string]*discoveryScan
	closed bool
	wg     sync.WaitGroup
}

func newDiscoveryScans() *discoveryScans {
	ctx, cancel := context.WithCancel(context.Background())
	return &discoveryScans{ctx: ctx, cancel: cancel, latest: make(map[string]*discoveryScan)}
}

// closeDiscoveryScans stops the running scans and waits for their Git processes.
func (s *Service) closeDiscoveryScans() {
	s.cacheMu.Lock()
	s.scans.closed = true
	s.cacheMu.Unlock()
	s.scans.cancel()
	s.scans.wg.Wait()
}

// discoveryEntries answers from the cache, from the running scan, or from a new one. A refresh always
// starts a new scan, because a running one can miss a checkout that the caller just made. The
// entries are shared: do not change them.
func (s *Service) discoveryEntries(
	ctx context.Context,
	workspaceID string,
	workspace Workspace,
	refresh bool,
) ([]GitWorktree, string, error) {
	s.cacheMu.Lock()
	if cached, ok := s.discovery[workspaceID]; ok && !refresh && s.now().UTC().Before(cached.expiresAt) {
		s.cacheMu.Unlock()
		return cached.entries, cached.diagnostic, nil
	}
	scan, running := s.scans.latest[workspaceID]
	if !running || refresh || scan.epoch != s.cacheEpoch {
		scan = s.startDiscoveryScanLocked(workspaceID, workspace)
	}
	s.cacheMu.Unlock()
	select {
	case <-scan.done:
		return scan.entries, scan.diagnostic, nil
	case <-ctx.Done():
		return nil, "", fmt.Errorf("worktree: discover checkouts: %w", ctx.Err())
	}
}

func (s *Service) startDiscoveryScanLocked(workspaceID string, workspace Workspace) *discoveryScan {
	scan := &discoveryScan{epoch: s.cacheEpoch, done: make(chan struct{})}
	if s.scans.closed {
		scan.diagnostic = "worktree: discovery is closed"
		close(scan.done)
		return scan
	}
	s.scans.latest[workspaceID] = scan
	s.scans.wg.Go(func() { s.runDiscoveryScan(workspaceID, workspace, scan) })
	return scan
}

func (s *Service) runDiscoveryScan(workspaceID string, workspace Workspace, scan *discoveryScan) {
	answered := false
	defer func() {
		s.cacheMu.Lock()
		defer s.cacheMu.Unlock()
		if s.scans.latest[workspaceID] == scan {
			delete(s.scans.latest, workspaceID)
			if answered && s.cacheEpoch == scan.epoch {
				settings, _ := s.worktreeSettings(workspace)
				s.discovery[workspaceID] = discoveryCacheEntry{
					entries: scan.entries, diagnostic: scan.diagnostic,
					expiresAt: s.now().UTC().Add(settings.DiscoveryCacheTTL),
				}
			}
		}
		close(scan.done)
	}()
	commonDir, err := s.commonDir(s.scans.ctx, workspace.Root)
	if err == nil {
		scan.entries, err = s.readWorktreeList(s.scans.ctx, workspace.Root, commonDir)
		// A failed list is an answer for the cache window, also after the time limit of Git. Otherwise
		// each reader of a slow repository starts one more long scan. A scan that the service stopped
		// is not an answer.
		answered = s.scans.ctx.Err() == nil
	}
	if err != nil {
		scan.diagnostic = diagnostics.RedactAndBound(err.Error(), 2048)
	}
}
