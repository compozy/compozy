package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

// Snapshot the admissions first. A concurrent turn gets a different ID and
// cannot be closed by this sweep, even if it reuses the same session and root.
func (m *Manager) reconcileCheckoutWriters(ctx context.Context, blocked *CheckpointResumeFilter) error {
	c := m.checkpoints
	if c.history == nil || c.liveProcesses == nil {
		return nil
	}
	writers, err := c.history.OpenCheckoutWriters(ctx)
	if err != nil {
		return errors.Join(errCheckpointEnumeration, err)
	}
	if len(writers) == 0 {
		return nil
	}
	owners, incomplete, err := m.checkoutOwners(ctx)
	if err != nil {
		for _, writer := range writers {
			blocked.blockCheckout(writer.CheckoutRoot, writer.SessionID)
		}
		return err
	}
	var stopped []store.CheckoutWriter
	for _, writer := range writers {
		owner, known := owners[writer.SessionID]
		if (!known && incomplete) || (known && !owner.writerExited()) || !m.checkoutWriterStopped(writer.SessionID) {
			continue
		}
		stopped = append(stopped, writer)
	}
	if len(stopped) == 0 {
		return nil
	}
	return m.closeExitedCheckoutWriters(ctx, stopped, blocked)
}

// An archived or deleted session can still have processes after the turn settles.
func (m *Manager) closeExitedCheckoutWriters(
	ctx context.Context, stopped []store.CheckoutWriter, blocked *CheckpointResumeFilter,
) error {
	c := m.checkpoints
	snapshot, err := c.liveProcesses(ctx)
	if err != nil || !snapshot.Supported || snapshot.Incomplete {
		for _, writer := range stopped {
			blocked.blockCheckout(writer.CheckoutRoot, writer.SessionID)
		}
		return err
	}
	var failures []error
	for _, writer := range stopped {
		if writerHasProcess(writer, snapshot.Processes) || !m.checkoutWriterStopped(writer.SessionID) {
			continue
		}
		// The last possible write is bounded by verification, never by admission.
		if err := c.history.CloseCheckoutWriter(ctx, writer, m.now().UTC()); err != nil {
			blocked.blockCheckout(writer.CheckoutRoot, writer.SessionID)
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// The runtime can disappear from memory before its ACP process exits.
func (o checkoutOwner) writerExited() bool {
	if !o.idle() {
		return false
	}
	live := o.info.Liveness
	if live == nil || live.SubprocessPID == 0 {
		return o.info.State == StateStopped || o.info.RuntimeStatus == RuntimeStatusUnbound
	}
	if live.SubprocessStartedAt == nil {
		return false
	}
	exited, err := procutil.VerifyProcessExit(live.SubprocessPID, *live.SubprocessStartedAt)
	return err == nil && exited
}

func (m *Manager) checkoutWriterStopped(id string) bool {
	if _, live := m.Get(id); live || m.isPending(id) || m.hasPendingStopSettlement(id) {
		return false
	}
	m.checkpoints.captureMu.Lock()
	defer m.checkpoints.captureMu.Unlock()
	return m.checkpoints.capturing[id] == 0
}

func writerHasProcess(writer store.CheckoutWriter, processes []sessionprocess.Process) bool {
	for i := range processes {
		p := &processes[i]
		if p.Zombie {
			continue
		}
		if p.Owner.SessionID == writer.SessionID {
			return true
		}
		if p.Owner.SessionID == "" {
			cwd, err := checkoutPath(p.CWD)
			if p.CWD == "" || err != nil || CheckoutPathsOverlap(writer.CheckoutRoot, cwd) {
				return true
			}
		}
	}
	return false
}
