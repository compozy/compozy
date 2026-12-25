package session

import "context"

// settleTurnCheckpoint ends the work of a turn in its checkout and records its files. Only the
// first caller has an effect. The record runs after this call, so the caller frees the prompt
// slot, reports the end of the turn and closes the output without a wait for Git.
//
// Ordering: the turn is on the settling list before this call returns, and each caller frees the
// slot only afterwards. Thus work that sees the turn as ended also finds its record there.
// awaitTurnRecord holds the next dispatch, a preview, a rewind and the end of the session until
// that record is complete.
func (m *Manager) settleTurnCheckpoint(c *turnCheckpoint) {
	if c == nil {
		return
	}
	c.once.Do(func() {
		s := c.session
		s.mu.Lock()
		if s.currentCheckpoint == c {
			s.currentCheckpoint = nil
		}
		s.mu.Unlock()
		if c.row.FileState != checkpointFileReady {
			c.release()
			return
		}
		recorded := m.checkpoints.trackRecord(c)
		m.startTrackedPromptTask(func() {
			defer recorded()
			defer c.release()
			m.recordTurnFiles(c)
		})
	})
}

// trackRecord lists the end of a turn until its files are on record.
func (c *checkpointServices) trackRecord(turn *turnCheckpoint) func() {
	done := make(chan struct{})
	c.captureMu.Lock()
	defer c.captureMu.Unlock()
	if c.settling == nil {
		c.settling = make(map[*turnCheckpoint]chan struct{})
	}
	c.settling[turn] = done
	return func() {
		c.captureMu.Lock()
		defer c.captureMu.Unlock()
		delete(c.settling, turn)
		close(done)
	}
}

// awaitRecords waits for the matching turns that ended before this call. The capture limit bounds
// each record, so this wait needs no limit of its own.
func (c *checkpointServices) awaitRecords(ctx context.Context, match func(*turnCheckpoint) bool) error {
	c.captureMu.Lock()
	var pending []chan struct{}
	for turn, done := range c.settling {
		if match(turn) {
			pending = append(pending, done)
		}
	}
	c.captureMu.Unlock()
	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// awaitTurnRecord waits until the files of the last ended turn of this session are on record.
func (m *Manager) awaitTurnRecord(ctx context.Context, id string) error {
	if m.checkpoints == nil {
		return nil
	}
	return m.checkpoints.awaitRecords(ctx, func(turn *turnCheckpoint) bool { return turn.session.ID == id })
}

// awaitCheckoutRecords waits for the turns of other sessions that ended in the same checkout. Their
// writers close with the record. A baseline that is older than such a close would see that session
// as a concurrent writer and refuse each file restore.
func (m *Manager) awaitCheckoutRecords(ctx context.Context, root string) error {
	return m.checkpoints.awaitRecords(ctx, func(turn *turnCheckpoint) bool {
		return CheckoutPathsOverlap(turn.root, root)
	})
}
