package instancemove

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/oklog/ulid/v2"
)

type Computer struct{ AccountID, ID, Name, Plan string }
type Config struct {
	MaxPayloadBytes int64
	PhaseTimeout    time.Duration
}

type Cloud interface {
	ReadAgentMove(context.Context, remoteproto.AgentMoveRef) (remoteproto.AgentMoveDecision, error)
	Change(context.Context, string, remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error)
	Sign(context.Context, remoteproto.AgentMoveProof) (string, error)
}

type Transport interface {
	Capabilities(context.Context, string) ([]string, error)
	Send(context.Context, string, string, *Message, []byte) (Reply, error)
}

type Options struct {
	State   State
	Store   Store
	Cloud   Cloud
	Peer    Transport
	Local   func() Computer
	Lookup  func(context.Context, string) (remoteproto.AccountComputer, error)
	Config  func() Config
	Now     func() time.Time
	Moved   func(context.Context, *Transfer)
	Phase   func(context.Context, string)
	Resolve func(context.Context, *Transfer) error
}

type Coordinator struct {
	Options
	ctx     context.Context
	stop    context.CancelFunc
	mu      sync.Mutex
	work    map[string]context.CancelFunc
	checked map[string]time.Time
	locks   [64]sync.Mutex
	workers sync.WaitGroup
}

func New(ctx context.Context, o Options) *Coordinator {
	ctx, cancel := context.WithCancel(ctx)
	return &Coordinator{
		Options: o,
		ctx:     ctx,
		stop:    cancel,
		work:    make(map[string]context.CancelFunc),
		checked: make(map[string]time.Time),
	}
}
func (c *Coordinator) Close() {
	c.mu.Lock()
	c.stop()
	c.mu.Unlock()
	c.workers.Wait()
}

func (c *Coordinator) lock(id string) func() {
	var n uint32
	for i := range len(id) {
		n = 31*n + uint32(id[i])
	}
	l := &c.locks[n%uint32(len(c.locks))]
	l.Lock()
	return l.Unlock
}

func Supports(capabilities []string) bool {
	return slices.Contains(capabilities, remoteproto.AgentInstanceMoveProtocol)
}

func (c *Coordinator) Preflight(ctx context.Context, t *Transfer) (*Journal, error) {
	cfg := c.Config()
	ctx, cancel := context.WithTimeout(ctx, cfg.PhaseTimeout)
	defer cancel()
	c.recordPhase(ctx, preflightPhase)
	local := c.Local()
	switch {
	case local.AccountID == "" || local.ID == "":
		return nil, refuse("move_requires_linked_computer")
	case local.Plan != "pro":
		return nil, refuse(requiresPro)
	case t.Target.ComputerID == "":
		return nil, refuse("invalid_request")
	case local.ID == t.Target.ComputerID:
		return nil, refuse("move_same_computer")
	}
	target, err := c.Lookup(ctx, t.Target.ComputerID)
	if err != nil || target.AccountID != local.AccountID {
		return nil, refuse(Unavailable)
	}
	t.MoveID = "im_" + ulid.Make().String()
	t.Source.ComputerID, t.Source.ComputerName = local.ID, local.Name
	t.Target.ComputerName = target.Name
	t.MaxPayloadBytes = cfg.MaxPayloadBytes
	if c.Resolve != nil {
		if err := c.Resolve(ctx, t); err != nil {
			return nil, err
		}
	}
	caps, err := c.Peer.Capabilities(ctx, t.Target.ComputerID)
	if err != nil {
		return nil, err
	}
	if !Supports(caps) {
		return nil, refuse(Unsupported)
	}
	plan, err := c.State.Preflight(ctx, t)
	if err != nil {
		return nil, err
	}
	if !validDefinition(plan.Definition) {
		return nil, refuse(Blocked)
	}
	j := &Journal{Transfer: *t, Plan: plan, AccountID: local.AccountID, Phase: preflightPhase, Role: Source,
		Attempt: 1, Timeout: cfg.PhaseTimeout, Token: rand.Text()}
	if err := c.probeCloud(ctx, j); err != nil {
		return nil, err
	}
	reply, err := c.send(ctx, j, opAdmit, nil)
	// Only admission needs the requested names. Persist the missing names from the reply.
	j.Definition.VaultNames, j.Definition.MCPLogins = nil, nil
	if err != nil {
		return nil, err
	}
	if reply.Target.ComputerID != t.Target.ComputerID || reply.Target.ProfileID == "" || reply.MaxPayloadBytes <= 0 {
		return nil, refuse(Invalid)
	}
	j.Target = reply.Target
	j.MaxPayloadBytes = min(j.MaxPayloadBytes, reply.MaxPayloadBytes)
	j.Blockers = append(j.Blockers, reply.Plan.Blockers...)
	j.Missing = append(j.Missing, reply.Plan.Missing...)
	if len(j.Blockers) > 0 {
		j.Code = Blocked
	}
	return j, nil
}

// A preview checks the source without changing ownership. Bind a verified new link
// before the target can receive a signed preparation for that link.
func (c *Coordinator) probeCloud(ctx context.Context, j *Journal) error {
	r := j.request()
	r.BindSource = j.Phase == Export
	d, err := c.Cloud.Change(ctx, remoteproto.AgentMovePreflight, r)
	if err != nil {
		return err
	}
	if d.State != remoteproto.AgentMoveEligible || d.OwnerGeneration != j.Generation {
		return refuse(Invalid)
	}
	return nil
}

func (c *Coordinator) Start(ctx context.Context, t *Transfer) (*Journal, error) {
	pending, err := c.Store.PendingMove(ctx, t.InstanceID)
	if err == nil {
		if pending.CanRetry() && pending.Target.ComputerID == t.Target.ComputerID {
			c.schedule(pending.MoveID, false)
			return pending, nil
		}
		return nil, refuse(InProgress)
	}
	if !errors.Is(err, ErrMissing) {
		return nil, err
	}
	j, err := c.Preflight(ctx, t)
	if err != nil {
		return nil, err
	}
	if j.Code != "" {
		return j, refuse(j.Code)
	}
	j.Phase = Freeze
	j.Deadline = c.Now().Add(j.Timeout)
	if err := c.Store.InsertMove(ctx, j); err != nil {
		return nil, err
	}
	c.recordPhase(ctx, Freeze)
	c.schedule(j.MoveID, true)
	return j, nil
}

func (c *Coordinator) schedule(id string, fresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil || c.work[id] != nil {
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.work[id] = cancel
	c.workers.Go(func() {
		defer func() {
			cancel()
			c.mu.Lock()
			delete(c.work, id)
			c.mu.Unlock()
		}()
		defer c.lock(id)()
		j, err := c.Store.ReadMove(ctx, id)
		if err != nil {
			return
		}
		if fresh && j.Phase == Freeze {
			err = c.drive(ctx, j)
		} else {
			err = c.reconcile(ctx, j)
		}
		if err != nil {
			// Recovery retries open moves from the last durable phase.
			return
		}
	})
}

func (c *Coordinator) save(ctx context.Context, j *Journal, phase string) error {
	prev := j.Phase
	j.Phase = phase
	j.Deadline = c.Now().Add(j.Timeout)
	if err := c.Store.SaveMove(ctx, j); err != nil {
		j.Phase = prev
		return err
	}
	if phase != prev {
		c.recordPhase(ctx, phase)
	}
	return nil
}

func (c *Coordinator) recordPhase(ctx context.Context, phase string) {
	if c.Phase != nil {
		c.Phase(ctx, phase)
	}
}

func (c *Coordinator) Cancel(ctx context.Context, id string) (*Journal, error) {
	current, err := c.Store.ReadMove(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Phase == Canceled {
		return current, nil
	}
	if !current.CanCancel() && current.Phase != Canceling {
		return nil, refuse(alreadyCommitted)
	}
	c.mu.Lock()
	if cancel := c.work[id]; cancel != nil {
		cancel()
	}
	c.mu.Unlock()
	defer c.lock(id)()
	j, err := c.Store.ReadMove(ctx, id)
	if err != nil {
		return nil, err
	}
	if j.Phase == Canceled {
		return j, nil
	}
	if !j.CanCancel() && j.Phase != Canceling {
		return nil, refuse(alreadyCommitted)
	}
	j.Code = abortedByOperator
	if err := c.rollback(ctx, j); err != nil {
		return nil, err
	}
	return j, nil
}

func (c *Coordinator) drive(ctx context.Context, j *Journal) error {
	for ctx.Err() == nil && j.Phase != Completed {
		step, cancel := context.WithTimeout(ctx, j.Timeout)
		err := c.advance(step, j)
		cancel()
		if err != nil {
			return c.afterFailure(ctx, j.MoveID, err)
		}
	}
	return ctx.Err()
}

func (c *Coordinator) afterFailure(ctx context.Context, id string, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	j, err := c.Store.ReadMove(ctx, id)
	if err != nil {
		return err
	}
	j.Code = Code(cause)
	if j.CanCancel() {
		return c.rollbackOrResume(ctx, j)
	}
	if j.Phase == Activate {
		j.Code = Unavailable
	}
	return c.Store.SaveMove(ctx, j)
}

func (c *Coordinator) advance(ctx context.Context, j *Journal) error {
	switch j.Phase {
	case Freeze:
		snapshot, err := c.State.Freeze(ctx, &j.Transfer)
		if err != nil {
			return err
		}
		j.Snapshot = snapshot
		j.CopyAt = c.Now().UTC()
		return c.save(ctx, j, Export)
	case Export:
		return c.prepare(ctx, j)
	case Reserve:
		return c.reserve(ctx, j)
	case Confirm:
		d, err := c.Cloud.Change(
			ctx,
			Confirm,
			remoteproto.AgentMoveRequest{AgentMoveRef: j.ref(), Proof: j.Confirmation},
		)
		if err != nil {
			return err
		}
		return c.committed(ctx, j, d)
	case Archive:
		if err := c.State.Archive(ctx, &j.Transfer); err != nil {
			return err
		}
		if err := c.save(ctx, j, Activate); err != nil {
			return err
		}
		if c.Moved != nil {
			c.Moved(ctx, &j.Transfer)
		}
		return nil
	case Activate:
		return c.deliver(ctx, j)
	case Complete:
		if err := c.State.Complete(ctx, &j.Transfer); err != nil {
			return err
		}
		j.Code = ""
		return c.save(ctx, j, Completed)
	default:
		return refuse(Invalid)
	}
}

func (c *Coordinator) prepare(ctx context.Context, j *Journal) error {
	payload, err := c.State.Export(ctx, &j.Transfer, j.Snapshot)
	if err != nil {
		return err
	}
	if !validPayload(payload, j.MaxPayloadBytes) {
		return refuse(Blocked)
	}
	if err := c.probeCloud(ctx, j); err != nil {
		return err
	}
	j.Digest = payload.Digest
	j.Preparation, err = c.sign(ctx, j, Prepare, j.Generation+1)
	if err != nil {
		return err
	}
	if err := c.save(ctx, j, Prepare); err != nil {
		return err
	}
	if _, err := c.send(ctx, j, Prepare, nil); err != nil {
		return err
	}
	reply, err := c.send(ctx, j, opPayload, payload.Data)
	if err != nil {
		return err
	}
	if reply.Phase != Prepared || reply.Digest != j.Digest {
		return refuse(Invalid)
	}
	return c.save(ctx, j, Reserve)
}

func (c *Coordinator) reserve(ctx context.Context, j *Journal) error {
	d, err := c.Cloud.Change(ctx, Reserve, j.request())
	if err != nil {
		return err
	}
	if d.State != remoteproto.AgentMoveReserved || d.Generation <= j.Generation {
		return refuse(Invalid)
	}
	j.Generation = d.Generation
	j.Reserved = true
	j.Confirmation, err = c.sign(ctx, j, Confirm, d.Generation)
	if err != nil {
		return err
	}
	return c.save(ctx, j, Confirm)
}

func (j *Journal) request() remoteproto.AgentMoveRequest {
	return remoteproto.AgentMoveRequest{AgentMoveRef: j.ref(), OwnerGeneration: j.Generation,
		SourceComputerID: remoteproto.ComputerID(j.Source.ComputerID),
		TargetComputerID: remoteproto.ComputerID(j.Target.ComputerID)}
}

func (c *Coordinator) committed(ctx context.Context, j *Journal, d remoteproto.AgentMoveDecision) error {
	if !decided(d) || d.Generation != j.Generation ||
		d.ConfirmationDigest != remoteproto.AgentMoveDigest(j.Confirmation) {
		return refuse(Invalid)
	}
	if d.OwnerGeneration > d.Generation {
		j.Generation = d.OwnerGeneration
		return c.supersede(ctx, j)
	}
	j.Code = ""
	return c.save(ctx, j, Archive)
}

func decided(d remoteproto.AgentMoveDecision) bool {
	return d.State == remoteproto.AgentMoveConfirmed || d.State == remoteproto.AgentMoveActive
}

func (c *Coordinator) deliver(ctx context.Context, j *Journal) error {
	if _, err := c.send(ctx, j, opDecide, nil); err != nil {
		// The Cloud claim precedes local installation. Only a newer owner ends this delivery without a receipt.
		d, readErr := c.Cloud.ReadAgentMove(ctx, j.ref())
		if readErr == nil && d.OwnerGeneration > j.Generation {
			j.Generation = d.OwnerGeneration
			return c.supersede(ctx, j)
		}
		return err
	}
	reply, err := c.send(ctx, j, Activate, nil)
	if err != nil {
		return err
	}
	if reply.Phase != Completed {
		return refuse(cmp.Or(reply.Code, Invalid))
	}
	if _, err := c.send(ctx, j, Complete, nil); err != nil {
		return err
	}
	j.Code = ""
	return c.save(ctx, j, Complete)
}
