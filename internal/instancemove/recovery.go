package instancemove

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// rollback never treats a lost reply as a release. Before Confirm the source
// can only have a reservation. At Confirm it must first discover which write won.
func (c *Coordinator) rollback(ctx context.Context, j *Journal) error {
	ctx, cancel := context.WithTimeout(ctx, j.Timeout)
	defer cancel()
	if j.Phase == Prepare {
		// A prepared target can restore even before the first reservation.
		d, err := c.Cloud.ReadAgentMove(ctx, j.ref())
		if err == nil && d.OwnerGeneration > j.Generation {
			j.Generation = d.OwnerGeneration
			return c.supersede(ctx, j)
		}
		if err != nil && !errors.Is(err, ErrMissing) {
			return err
		}
	}
	if j.Phase == Confirm || j.Phase == Reserve || j.Reserved {
		if err := c.release(ctx, j); err != nil {
			return err
		}
	}
	if j.Phase != Canceling {
		j.CleanupPending = j.Preparation != ""
		if err := c.save(ctx, j, Canceling); err != nil {
			return err
		}
	}
	if err := c.State.Release(ctx, &j.Transfer, j.Snapshot); err != nil {
		return err
	}
	c.abortPeer(ctx, j)
	phase := Failed
	if j.Code == abortedByOperator {
		phase = Canceled
	}
	return c.save(ctx, j, phase)
}

func (c *Coordinator) release(ctx context.Context, j *Journal) error {
	d, err := c.Cloud.ReadAgentMove(ctx, j.ref())
	if errors.Is(err, ErrMissing) && j.Phase == Reserve {
		// A definite refusal needs no release. An interrupted request can still
		// be in flight, so fence it with the same idempotency key.
		if finalReserveRefusal(j.Code) {
			return nil
		}
		d, err = c.Cloud.Change(ctx, Reserve, j.request())
		if finalReserveRefusal(Code(err)) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	if decided(d) {
		if j.Phase == Reserve && d.OwnerGeneration > j.Generation {
			j.Generation = d.OwnerGeneration
			return c.supersede(ctx, j)
		}
		if err := c.committed(ctx, j, d); err != nil {
			return err
		}
		return refuse(alreadyCommitted)
	}
	if d.State == remoteproto.AgentMoveReserved {
		d, err = c.Cloud.Change(ctx, remoteproto.AgentMoveRelease, remoteproto.AgentMoveRequest{AgentMoveRef: j.ref()})
		if err != nil {
			return err
		}
	}
	if d.State != remoteproto.AgentMoveReleased {
		return refuse(Invalid)
	}
	j.Reserved = false
	if d.OwnerGeneration > j.Generation {
		j.Generation = d.OwnerGeneration
		return c.supersede(ctx, j)
	}
	j.Generation = d.OwnerGeneration
	return nil
}

func (c *Coordinator) abortPeer(ctx context.Context, j *Journal) {
	if !j.CleanupPending {
		return
	}
	_, err := c.send(ctx, j, opAbort, nil)
	j.CleanupPending = err != nil && !errors.Is(err, ErrMissing)
}

// A rollback can discover a committed move. In that case the source must finish the transfer.
func (c *Coordinator) rollbackOrResume(ctx context.Context, j *Journal) error {
	err := c.rollback(ctx, j)
	if err != nil && j.Phase == Archive && !j.Stopping {
		return c.drive(ctx, j)
	}
	return err
}

func (c *Coordinator) reconcile(ctx context.Context, j *Journal) error {
	ctx, cancel := context.WithTimeout(ctx, j.Timeout)
	defer cancel()
	j.Attempt++
	switch {
	case j.Stopping:
		return c.supersede(ctx, j)
	case j.Phase == Restoring:
		_, err := c.restore(ctx, j)
		return err
	case j.Role == Target:
		return c.reconcileTarget(ctx, j)
	case j.CanCancel() || j.Phase == Canceling:
		if j.Code == "" {
			j.Code = "move_prepare_interrupted"
		}
		return c.rollbackOrResume(ctx, j)
	case j.Phase == Archive || j.Phase == Activate || j.Phase == Complete:
		return c.drive(ctx, j)
	case j.CleanupPending:
		c.abortPeer(ctx, j)
		return c.Store.SaveMove(ctx, j)
	}
	return nil
}

func (c *Coordinator) reconcileTarget(ctx context.Context, j *Journal) error {
	if j.Phase == Arriving {
		if c.Now().After(j.Deadline) {
			return c.remove(ctx, j, Canceled)
		}
		return nil
	}
	if j.Phase != Prepared && j.Phase != Activate {
		return nil
	}
	d, err := c.Cloud.ReadAgentMove(ctx, j.ref())
	if err != nil {
		return err
	}
	if d.State == remoteproto.AgentMoveReleased || d.Generation < d.OwnerGeneration {
		return c.discardClaim(ctx, j, d.OwnerGeneration)
	}
	if decided(d) {
		return c.activate(ctx, j, d)
	}
	return nil
}

// Recover compares the generation at boot and on reconnection. A prepared
// target can recover from Cloud without a connection to its source.
func (c *Coordinator) Recover(ctx context.Context) error {
	if err := c.CompareGenerations(ctx); err != nil {
		return err
	}
	return c.resume(ctx)
}

func (c *Coordinator) resume(ctx context.Context) error {
	ids, err := c.Store.OpenMoves(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		c.schedule(id, false)
	}
	return nil
}

// CompareGenerations fences old copies without starting work during daemon boot.
func (c *Coordinator) CompareGenerations(ctx context.Context) error {
	ids, err := c.Store.OwnedMoves(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := c.BeforeTurn(ctx, id); err != nil && Code(err) != Lost {
			return err
		}
	}
	return nil
}

func (c *Coordinator) Run(reconnected <-chan struct{}) {
	c.workers.Go(func() {
		timer := time.NewTicker(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-reconnected:
			case <-timer.C:
				// Unlinked computers can only use the public decision endpoint.
			}
			// Retry transient failures on the next tick or reconnection.
			if err := c.Recover(c.ctx); err != nil && c.ctx.Err() != nil {
				return
			}
		}
	})
}

// BeforeTurn is a generation comparison, not a lease. A Cloud outage alone
// cannot suspend a healthy copy. Serialize comparisons with the same receipt.
func (c *Coordinator) BeforeTurn(ctx context.Context, instance string) error {
	j, err := c.Store.OwnedMove(ctx, instance)
	if errors.Is(err, ErrMissing) {
		return nil
	}
	if err != nil {
		return err
	}
	defer c.lock(j.MoveID)()
	current, err := c.Store.OwnedMove(ctx, instance)
	if errors.Is(err, ErrMissing) || err == nil && current.MoveID != j.MoveID {
		return refuse(Lost)
	}
	if err != nil {
		return err
	}
	// The first read identified the lock. Only the second read is current.
	j = current
	if j.Stopping {
		return c.supersede(ctx, j)
	}
	c.mu.Lock()
	last := c.checked[j.MoveID]
	c.mu.Unlock()
	if !last.IsZero() && c.Now().Sub(last) < time.Minute {
		return nil
	}
	read, cancel := context.WithTimeout(ctx, min(j.Timeout, 5*time.Second))
	defer cancel()
	d, err := c.Cloud.ReadAgentMove(read, j.ref())
	if err == nil && d.OwnerGeneration > j.Generation {
		j.Generation = d.OwnerGeneration
		return c.supersede(ctx, j)
	}
	c.mu.Lock()
	c.checked[j.MoveID] = c.Now()
	c.mu.Unlock()
	return nil
}

func (c *Coordinator) supersede(ctx context.Context, j *Journal) error {
	if !j.Stopping {
		j.Stopping = true
		if err := c.save(ctx, j, Archive); err != nil {
			return err
		}
	}
	t := j.Transfer
	t.Source = j.Local()
	// An unlinked device can read the generation only. Do not guess the owner.
	t.Target = Endpoint{ComputerID: "unknown"}
	if err := c.State.Archive(ctx, &t); err != nil {
		return err
	}
	if err := c.State.Complete(ctx, &t); err != nil {
		return err
	}
	j.Code = Lost
	j.Stopping = false
	if err := c.save(ctx, j, Superseded); err != nil {
		return err
	}
	return refuse(Lost)
}

func (j *Journal) restoreCandidate() bool {
	if j.Restored {
		return false
	}
	if j.Role == Target {
		return j.Phase == Prepared
	}
	return j.Phase == Activate || j.Phase == Complete || j.Phase == Completed
}

func (c *Coordinator) CanRestore(ctx context.Context, j *Journal) bool {
	if !j.restoreCandidate() || c.Local().ID != j.Local().ComputerID || c.Local().AccountID != j.AccountID {
		return false
	}
	other := j.Target
	if j.Role == Target {
		other = j.Source
	}
	if j.OwnerID != "" && j.OwnerID != other.ComputerID {
		if _, err := c.Lookup(ctx, j.OwnerID); !errors.Is(err, ErrMissing) {
			return false
		}
	}
	_, err := c.Lookup(ctx, other.ComputerID)
	return errors.Is(err, ErrMissing)
}

func (c *Coordinator) Restore(ctx context.Context, id string) (*Journal, error) {
	defer c.lock(id)()
	j, err := c.Store.ReadMove(ctx, id)
	if err != nil {
		return nil, err
	}
	local := c.Local()
	if local.ID != j.Local().ComputerID || local.AccountID != j.AccountID {
		return nil, refuse(Lost)
	}
	if j.Restored && j.Phase == Completed {
		// Replaying a restore in Cloud returns the linked owner on a later move.
		d, err := c.requestRestore(ctx, j)
		if err != nil {
			return nil, err
		}
		if d.Generation != j.Generation || d.OwnerGeneration != j.Generation {
			return nil, refuse(Lost)
		}
		return j, nil
	}
	if j.Phase != Restoring {
		if !j.restoreCandidate() {
			return nil, refuse(Lost)
		}
		j.RestoreFrom = j.Phase
		if err := c.save(ctx, j, Restoring); err != nil {
			return nil, err
		}
	}
	return c.restore(ctx, j)
}

func (c *Coordinator) requestRestore(ctx context.Context, j *Journal) (remoteproto.AgentMoveDecision, error) {
	return c.Cloud.Change(ctx, remoteproto.AgentMoveRestore, remoteproto.AgentMoveRequest{
		AgentMoveRef: j.ref(), SourceComputerID: remoteproto.ComputerID(j.Source.ComputerID), Proof: j.Preparation,
	})
}

func (c *Coordinator) restore(ctx context.Context, j *Journal) (*Journal, error) {
	d, err := c.requestRestore(ctx, j)
	if err != nil {
		if Code(err) == Lost || Code(err) == InProgress || Code(err) == Invalid {
			if failure, ok := errors.AsType[*Refusal](err); ok && failure.ComputerID != "" {
				j.OwnerID, j.OwnerName = failure.ComputerID, failure.ComputerName
			}
			if saveErr := c.save(ctx, j, j.RestoreFrom); saveErr != nil {
				return nil, saveErr
			}
		}
		return nil, err
	}
	if d.Generation != d.OwnerGeneration || d.State != remoteproto.AgentMoveActive {
		return nil, refuse(Invalid)
	}
	if j.Generation != d.Generation {
		j.Generation = d.Generation
		if err := c.save(ctx, j, Restoring); err != nil {
			return nil, err
		}
	}
	t := j.Transfer
	t.Target = j.Local()
	if err := c.State.Activate(ctx, &t, j.Snapshot); err != nil {
		return nil, err
	}
	j.Restored = true
	j.OwnerID, j.OwnerName = "", ""
	j.Code = ""
	return j, c.save(ctx, j, Completed)
}

func finalReserveRefusal(code string) bool {
	return code == Blocked || code == InProgress || code == requiresPro
}
