package sessionprocess

import "context"

// sharedScan is one full scan and the callers that wait for it.
type sharedScan struct {
	done     chan struct{}
	snapshot Snapshot
	err      error
	// settled is false when the leader left before the scan had an answer.
	settled bool
}

// Refresh runs a full scan and returns its snapshot. Callers that arrive before a scan starts share it,
// so each snapshot describes the machine at or after the call.
func (s *Service) Refresh(ctx context.Context) (Snapshot, error) {
	for {
		scan, leads := s.joinNextScan()
		if leads {
			for _, id := range s.runSharedScan(ctx, scan) {
				s.source.ProcessesChanged(ctx, id)
			}
			return scan.snapshot, scan.err
		}
		select {
		case <-ctx.Done():
			return Snapshot{}, ctx.Err()
		case <-scan.done:
		}
		if scan.settled {
			return scan.snapshot, scan.err
		}
	}
}

func (s *Service) joinNextScan() (scan *sharedScan, leads bool) {
	s.nextMu.Lock()
	defer s.nextMu.Unlock()
	if s.nextScan != nil {
		return s.nextScan, false
	}
	s.nextScan = &sharedScan{done: make(chan struct{})}
	return s.nextScan, true
}

// runSharedScan fills the scan and returns the sessions whose processes changed.
func (s *Service) runSharedScan(ctx context.Context, scan *sharedScan) []string {
	defer close(scan.done)
	err := s.lockScan(ctx)
	// The scan starts now, or never. A later caller needs a later scan.
	s.nextMu.Lock()
	s.nextScan = nil
	s.nextMu.Unlock()
	if err != nil {
		scan.err = err
		return nil
	}
	defer s.scanGate.Release(1)
	// Read the owners after the last caller joined, so that the scan knows the sessions of all of them.
	owners, err := s.source.Owners(ctx)
	if err != nil {
		scan.err, scan.settled = err, ctx.Err() == nil
		return nil
	}
	snapshot, changed, err := s.scan(ctx, owners, true)
	scan.snapshot, scan.err, scan.settled = snapshot, err, err == nil || ctx.Err() == nil
	return changed
}
