package browser

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const defaultHumanTimeout = 30 * time.Second

func (c *SessionControl) humanTimeout() time.Duration {
	if t := c.page.tab; t != nil && t.manager != nil {
		if d := t.manager.liveConfig().HumanControlTimeout; d > 0 {
			return d
		}
	}
	return defaultHumanTimeout
}

func (c *SessionControl) changedLocked() <-chan struct{} {
	if c.changed == nil {
		c.changed = make(chan struct{})
	}
	return c.changed
}

func (c *SessionControl) signalLocked() {
	if c.changed != nil {
		close(c.changed)
		c.changed = nil
	}
}

func (c *SessionControl) humanInputLocked(viewer *Viewer) {
	c.page.lastInput = time.Now()
	c.page.departed = false
	c.page.client = c.owner.ID
	switch {
	case viewer != nil:
		if view, ok := c.page.views[viewer]; ok {
			c.page.client = view.id
		}
	case c.page.desktopClient != "" && c.owner.ID == operatorGroup:
		c.page.client = c.page.desktopClient
	default:
		for v, view := range c.page.views {
			if v.mode == AttachOperate && c.owns(v.actor) {
				c.page.client = view.id
				break
			}
		}
	}
	if c.page.legacy {
		c.page.typed = true
	}
	c.startIdle()
}

func (c *SessionControl) armHumanLocked(after time.Duration) {
	c.stopIdle()
	version := c.idleVersion
	c.idle = time.AfterFunc(after, func() {
		if err := c.expireHuman(context.Background(), version); err != nil {
			slog.Warn("Cannot release browser control.", "error", err)
		}
	})
}

// The tab lock precedes the control lock, as it does for snapshots.
func (c *SessionControl) lockHolds() string {
	c.mu.Lock()
	t := c.page.tab
	if t != nil {
		c.mu.Unlock()
		t.mu.Lock()
		defer t.mu.Unlock()
		c.mu.Lock()
	}
	switch {
	case c.state.LoginReqID != "":
		return "login"
	case t != nil && t.info.PendingDialog != nil:
		return actionDialog
	case t != nil && len(t.info.PendingFileChoosers) != 0:
		return "file_chooser"
	case c.state.DevTools:
		return "devtools"
	case c.state.Annotating:
		return "annotation"
	default:
		return ""
	}
}

func (c *SessionControl) expireHuman(ctx context.Context, version uint64) error {
	hold := c.lockHolds()
	if c.owner.Kind != ActorHuman || c.state.Draining || version != 0 && version != c.idleVersion {
		c.mu.Unlock()
		return nil
	}
	if !c.page.departed {
		remaining := c.humanTimeout() - time.Since(c.page.lastInput)
		if c.page.legacy || remaining > 0 {
			if !c.page.legacy {
				c.armHumanLocked(remaining)
			}
			c.mu.Unlock()
			return nil
		}
	}
	if hold != "" {
		c.armHumanLocked(250 * time.Millisecond)
		c.mu.Unlock()
		return nil
	}
	id := ""
	if t := c.page.tab; t != nil {
		id = t.id
	}
	if err := c.transfer(ctx, Actor{}); err != nil {
		return err
	}
	slog.DebugContext(ctx, "browser.control.expired", fieldTabID, id)
	return nil
}

func (c *SessionControl) conflict(ctx context.Context, owner Actor, err error) error {
	if owner.Kind == ActorHuman {
		hold := c.lockHolds()
		timeout := c.humanTimeout()
		c.mu.Unlock()
		release := fmt.Sprintf("Control ends after %s without input.", timeout)
		if hold != "" {
			release = "The inactivity timer cannot release control while the operator has an action open."
		}
		result := failure(ErrorCodeControlHuman, "The operator has control of this tab. "+release+
			" Call browser_wait with control_available, then take a new snapshot.")
		result.HeldBy = hold
		if hold == "" {
			result.ReleaseAfterSeconds = int(timeout.Seconds())
		}
		return result
	}
	if owner.Kind != ActorAgent {
		return err
	}
	c.mu.Lock()
	t := c.page.tab
	c.mu.Unlock()
	name := owner.ID
	if t != nil && t.manager != nil && t.manager.cfg.Sessions != nil {
		scope := SessionScope{ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID}
		facts, lookupErr := t.manager.cfg.Sessions.Describe(ctx, scope, []string{owner.ID})
		if lookupErr == nil && facts[owner.ID].Name != "" {
			name = facts[owner.ID].Name
		}
	}
	return failure(ErrorCodeControlAgentConflict, fmt.Sprintf(
		"Session %q has control of this tab. Call browser_wait with control_available, or open your own tab.", name))
}

func (r WaitRequest) hasPageCondition() bool {
	return r.NetworkIdle || r.Selector != "" || r.Text != "" || r.Ref != "" || r.URLIncludes != ""
}

// WaitControl observes a release. It never reserves the next epoch.
func (m *Manager) WaitControl(ctx context.Context, a Actor, id string, r WaitRequest) (result WaitResult, err error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return WaitResult{}, err
	}
	// A committed close cancels this wait before viewer cleanup can release control.
	// Both signals can be ready, so check the original page even after a match.
	work, finish := m.pageCallContext(ctx, t)
	defer func() {
		if closed := finish(); closed != nil {
			result, err = WaitResult{}, closed
		}
	}()
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 10000
	}
	start := time.Now()
	deadline := time.NewTimer(time.Duration(min(r.TimeoutMS, 120000)) * time.Millisecond)
	defer deadline.Stop()
	c := t.control
	result = WaitResult{Condition: "control_available", TabID: id}
	for {
		c.mu.Lock()
		ready := !c.state.Draining && !c.state.DevTools && !c.state.Annotating &&
			(c.state.Owner == Unclaimed || c.owns(a))
		closed := c.closed
		changed := c.changedLocked()
		c.mu.Unlock()
		if closed {
			m.mu.Lock()
			err = m.missingLocked(a, id)
			m.mu.Unlock()
			return WaitResult{}, err
		}
		if ready {
			result.Matched = true
			break
		}
		select {
		case <-work.Done():
			return WaitResult{}, work.Err()
		case <-changed:
			continue
		case <-deadline.C:
		}
		break
	}
	result.ElapsedMS = time.Since(start).Milliseconds()
	result.URL = t.snapshot().URL
	return result, nil
}
