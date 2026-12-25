package browser

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/ctxlock"
)

const (
	DrainTimeout     = 250 * time.Millisecond
	AgentIdleTimeout = 5 * time.Minute
)

type TakeoverDriver interface {
	FenceTakeover(ctx context.Context, newEpoch uint64) error
	DriverGeneration() uint64
}

// SessionControl owns one tab. A queue belongs to one epoch. A takeover
// discards the queue without waiting for callbacks in the previous epoch.
type SessionControl struct {
	page        pageActivity
	admission   ctxlock.Mutex
	mu          sync.Mutex
	driver      TakeoverDriver
	refs        *RefRegistry
	state       ControlState
	owner       Actor
	queue       []*mutation
	pressed     map[streamPress]struct{}
	releaseDue  bool
	idle        *time.Timer
	idleVersion uint64
	closed      bool
	changed     chan struct{}
	invalid     bool
	ackEpoch    uint64
	pending     *fenceWait
	generation  uint64
	onTransfer  func(context.Context, uint64)
}

type streamPress struct {
	kind, name string
}

// The viewer releases buttons and keys when it stops accepting input.
// Wait for each matching release before an annotation blocks new input.
func (c *SessionControl) recordStreamPress(epoch uint64, kind string, msg *streamInput) {
	var press streamPress
	switch {
	case kind == inputMouse && (msg.Action == cdpMousePressed || msg.Action == cdpMouseReleased):
		press = streamPress{kind, msg.Button}
	case kind == fieldKey && (msg.Action == cdpRawKeyDown || msg.Action == cdpKeyDown || msg.Action == cdpKeyUp):
		press = streamPress{kind, cmp.Or(msg.Code, msg.Key)}
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Epoch != epoch {
		return
	}
	if msg.Action == cdpMouseReleased || msg.Action == cdpKeyUp {
		delete(c.pressed, press)
		return
	}
	if c.pressed == nil {
		c.pressed = make(map[streamPress]struct{})
	}
	c.pressed[press] = struct{}{}
}

type mutation struct {
	ready   chan struct{}
	cancel  context.CancelFunc
	passive *passiveInput
}

func NewSessionControl(driver TakeoverDriver) *SessionControl {
	return &SessionControl{
		driver:     driver,
		refs:       NewRefRegistry(),
		state:      ControlState{Owner: Unclaimed, Epoch: 1},
		generation: driver.DriverGeneration(),
	}
}

func (c *SessionControl) Refs() *RefRegistry { return c.refs }

func (c *SessionControl) setOnTransfer(notify func(context.Context, uint64)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onTransfer = notify
}

func (c *SessionControl) Observe() ControlState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func controlLost() error { return failure(ErrorCodeControlLost, "The browser control owner changed.") }
func denied() error {
	return failure(ErrorCodePermissionDenied, "The caller cannot perform this operation.")
}

func validActor(a Actor) bool {
	if a.ID == "" {
		return false
	}
	switch a.Kind {
	case ActorHuman, ActorSystem, ActorExtension:
		return true
	case ActorAgent:
		return a.RunID != "" && a.RunGeneration > 0
	case ActorApp:
		return a.AppAllowed
	default:
		return false
	}
}

func (c *SessionControl) sameScope(a Actor) bool {
	return c.state.Owner == Unclaimed || (a.ProfileID == c.owner.ProfileID && a.WorkspaceID == c.owner.WorkspaceID)
}

func (c *SessionControl) owns(a Actor) bool {
	return c.state.Owner == a.OwnerKey() && c.sameScope(a) &&
		(a.Kind != ActorAgent || (a.RunID == c.owner.RunID && a.RunGeneration == c.owner.RunGeneration))
}

// Fill holds admission from its final owner check through publication. Once
// we hold mu, Fill must wait for the new owner before it can read the state.
func (c *SessionControl) lockAdmission(ctx context.Context) error {
	if err := c.admission.LockContext(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	c.admission.Unlock()
	return nil
}

func (c *SessionControl) Mutate(ctx context.Context, a Actor, fn func(context.Context, uint64) error) error {
	return c.mutate(ctx, a, 0, fn)
}

func (c *SessionControl) mutate(
	ctx context.Context,
	a Actor,
	expected uint64,
	fn func(context.Context, uint64) error,
) (err error) {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	if expected != 0 && (expected != c.state.Epoch || !c.owns(a)) {
		c.mu.Unlock()
		return controlLost()
	}
	if err := c.admitLocked(ctx, a, admitMutation); err != nil {
		return err
	}
	if c.owner.Kind != ActorHuman {
		c.stopIdle()
	}
	epoch := c.state.Epoch
	work, cancel := context.WithCancel(ctx)
	m := &mutation{ready: make(chan struct{}), cancel: cancel}
	c.queue = append(c.queue, m)
	if len(c.queue) == 1 {
		close(m.ready)
	}
	c.mu.Unlock()
	return c.runMutation(work, m, epoch, func(ctx context.Context, epoch uint64) error {
		if a.Kind == ActorAgent {
			c.agentAction(a, epoch)
		}
		return fn(ctx, epoch)
	})
}

func (c *SessionControl) runMutation(
	work context.Context,
	m *mutation,
	epoch uint64,
	fn func(context.Context, uint64) error,
) (err error) {
	defer m.cancel()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.state.Epoch != epoch {
			err = controlLost()
			return
		}
		i := slices.Index(c.queue, m)
		c.queue = slices.Delete(c.queue, i, i+1)
		if len(c.queue) == 0 {
			c.signalLocked()
		} else if i == 0 {
			close(c.queue[0].ready)
		}
		if m.passive == nil || c.idle == nil {
			c.startIdle()
		}
	}()
	select {
	case <-work.Done():
	case <-m.ready:
	}
	if work.Err() != nil {
		return work.Err()
	}
	return fn(work, epoch)
}

func (c *SessionControl) Take(ctx context.Context, a Actor) error {
	return c.take(ctx, a, nil)
}

func (c *SessionControl) take(ctx context.Context, a Actor, viewer *Viewer) error {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	if a.Kind != ActorHuman || c.owns(a) {
		if err := c.admitLocked(ctx, a, admitTake); err != nil {
			return err
		}
		defer c.mu.Unlock()
		if a.Kind == ActorHuman {
			c.humanInputLocked(viewer)
		} else {
			c.startIdle()
		}
		return nil
	}
	if !validActor(a) || c.state.Draining || !c.sameScope(a) {
		c.mu.Unlock()
		return denied()
	}
	return c.transferFrom(ctx, a, viewer)
}

// Direct input can claim a free page. Only an explicit Take can interrupt its owner.
func (c *SessionControl) takeInput(ctx context.Context, a Actor, viewer *Viewer) error {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	return c.takeInputLocked(ctx, a, viewer)
}

// takeInputLocked consumes the control lock after the caller checks the input target.
func (c *SessionControl) takeInputLocked(ctx context.Context, a Actor, viewer *Viewer) error {
	if c.state.Draining || !c.sameScope(a) || c.state.Owner != Unclaimed && !c.owns(a) {
		c.mu.Unlock()
		return denied()
	}
	if c.owns(a) {
		if a.Kind == ActorHuman {
			c.humanInputLocked(viewer)
		}
		c.mu.Unlock()
		return nil
	}
	return c.transferFrom(ctx, a, viewer)
}

func (c *SessionControl) Release(ctx context.Context, a Actor) error {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	if !validActor(a) || !c.owns(a) || c.state.Draining {
		c.mu.Unlock()
		return denied()
	}
	return c.transfer(ctx, Actor{})
}

// A failed release can leave input held in the driver. Drain only the
// affected epoch. A later owner already fenced these inputs during takeover.
func (c *SessionControl) drainInput(ctx context.Context, epoch uint64) error {
	c.mu.Lock()
	if c.state.Epoch != epoch || c.state.Draining {
		c.mu.Unlock()
		return nil
	}
	return c.transfer(ctx, Actor{})
}

// transfer consumes the lock. FenceTakeover owns transport cancellation,
// held-input release and physical target invalidation on deadline or drop.
func (c *SessionControl) transfer(ctx context.Context, to Actor) error {
	return c.transferFrom(ctx, to, nil)
}

func (c *SessionControl) transferFrom(ctx context.Context, to Actor, viewer *Viewer) error {
	c.stopIdle()
	c.stopFenceLocked()
	epoch := c.state.Epoch + 1
	c.refs.takeover(epoch)
	c.state.Epoch = epoch
	c.state.Draining = true
	c.owner = to
	c.state.Owner = Unclaimed
	c.page.menu = nil
	c.page.client = ""
	c.page.departed = false
	c.page.lastInput = time.Time{}
	if to.Kind != "" {
		c.state.Owner = to.OwnerKey()
	}
	for _, m := range c.queue {
		m.cancel()
	}
	c.queue = nil
	clear(c.pressed)
	c.signalLocked()
	driver, limit := c.driver, c.drainLimitLocked()
	c.mu.Unlock()

	c.awaitAdmission()
	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	err := driver.FenceTakeover(drain, epoch)
	// CDP can prove a dialog interrupted the press during emergency release.
	if page, ok := driver.(PageDriver); err == nil && drain.Err() != nil && (!ok || page.Runtime() != RuntimeHeadless) {
		err = drain.Err()
	}
	c.mu.Lock()
	if c.state.Epoch != epoch {
		c.mu.Unlock()
		cancelFence(err)
		return controlLost()
	}
	if err != nil {
		err = &Error{Code: ErrorCodeControlLost, Message: "The browser driver failed to release control.", Err: err}
		if c.ackEpoch != epoch {
			c.failedFenceLocked(err, viewer)
			c.mu.Unlock()
			return err
		}
	}
	c.finishTransferLocked(viewer)
	notify := c.onTransfer
	c.mu.Unlock()
	if notify != nil {
		notify(ctx, epoch)
	}
	return err
}

func (c *SessionControl) finishTransferLocked(viewer *Viewer) {
	c.releaseDue = false
	c.invalid = false
	c.state.Draining = false
	if c.owner.Kind == ActorHuman {
		c.humanInputLocked(viewer)
	} else {
		c.startIdle()
	}
	c.signalLocked()
}

// awaitAdmission waits for admitted input to finish. Automatic transfers can
// start without lockAdmission, and a sent Fill must publish before the CDP
// fence starts its drain deadline.
func (c *SessionControl) awaitAdmission() {
	c.admission.Lock()
	defer c.admission.Unlock()
}

// Recover admits input only after a replacement target has a clean generation.
func (c *SessionControl) Recover(ctx context.Context, driver TakeoverDriver) error {
	c.mu.Lock()
	if !c.invalid || driver.DriverGeneration() <= c.generation {
		c.mu.Unlock()
		return controlLost()
	}
	c.invalid = false
	c.generation = driver.DriverGeneration()
	c.driver = driver
	return c.transfer(ctx, c.owner)
}

func (c *SessionControl) TurnSettled(ctx context.Context, a Actor) error {
	c.mu.Lock()
	// Prompt identities use an empty workspace for the HTTP user scope.
	if a.WorkspaceID == "" && c.owner.WorkspaceID == userWorkspace {
		a.WorkspaceID = userWorkspace
	}
	if a.Kind != ActorAgent || !c.owns(a) || c.state.Draining {
		c.mu.Unlock()
		return nil
	}
	return c.transfer(ctx, Actor{})
}

func (c *SessionControl) SessionStopped(ctx context.Context, sessionID string) error {
	c.mu.Lock()
	if c.owner.Kind != ActorAgent || c.owner.ID != sessionID || c.state.Draining {
		c.mu.Unlock()
		return nil
	}
	return c.transfer(ctx, Actor{})
}

// Snapshot published controls before fencing. A driver can block on the relay
// while unrelated tabs still need the manager lock.
func (m *Manager) tabControls() []*SessionControl {
	m.mu.Lock()
	defer m.mu.Unlock()
	controls := make([]*SessionControl, 0, len(m.tabs))
	for _, tab := range m.tabs {
		if tab.ready {
			controls = append(controls, tab.control)
		}
	}
	return controls
}

func (m *Manager) TurnSettled(ctx context.Context, actor Actor) error {
	var err error
	for _, control := range m.tabControls() {
		err = errors.Join(err, control.TurnSettled(ctx, actor))
	}
	return err
}

func (m *Manager) SessionStopped(ctx context.Context, sessionID string) error {
	var err error
	for _, control := range m.tabControls() {
		err = errors.Join(err, control.SessionStopped(ctx, sessionID))
	}
	return err
}

func (c *SessionControl) stopIdle() {
	c.idleVersion++
	if c.idle != nil {
		c.idle.Stop()
		c.idle = nil
	}
}

func (c *SessionControl) startIdle() {
	if c.owner.Kind == ActorHuman {
		if !c.page.legacy && !c.page.departed && !c.state.Draining {
			c.armHumanLocked(c.humanTimeout() - time.Since(c.page.lastInput))
		}
		return
	}
	if c.state.Owner == Unclaimed || len(c.queue) != 0 {
		return
	}
	c.stopIdle()
	var timer *time.Timer
	timer = time.AfterFunc(AgentIdleTimeout, func() {
		c.mu.Lock()
		if c.idle != timer {
			c.mu.Unlock()
			return
		}
		// A failed fence leaves the tab gated until Recover installs a clean driver.
		if err := c.transfer(context.Background(), Actor{}); err != nil {
			slog.Warn("The idle browser driver failed to release control.", "error", err)
		}
	})
	c.idle = timer
}

func (c *SessionControl) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopIdle()
	c.stopFenceLocked()
	c.state.Draining = true
	c.closed = true
	c.signalLocked()
	c.page.dependent = 0
	clear(c.page.views)
	c.invalid = false
	c.state.Epoch++
	c.refs.takeover(c.state.Epoch)
	for _, m := range c.queue {
		m.cancel()
	}
	c.queue = nil
	clear(c.pressed)
}
