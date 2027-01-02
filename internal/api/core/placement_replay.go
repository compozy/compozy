package core

import (
	"context"
	"maps"
	"reflect"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/worktree"
)

// SessionCreateRegistry shares Auto decisions and their results across a daemon's HTTP and UDS handlers.
type SessionCreateRegistry struct {
	placements     placementBindings
	sessionCreates sessionCreateReplays
}

// A repeat must contact the original computer even if the first reply never arrived.
type placementBinding struct {
	request       contract.CreateSessionRequest
	input         computers.PlacementRequest
	decision      computers.PlacementDecision
	reservationID string
	// expires tracks caller activity. Only a confirmed send can extend targetUntil.
	targetUntil time.Time
	expires     time.Time
	busy        chan struct{}
}

const sessionCreateUnconfirmed = "session_create_unconfirmed"

type placementReplayExpired struct{ computer string }

func (*placementReplayExpired) Error() string {
	return "the target may have expired the session create key"
}

type placementBindings struct {
	mu      sync.Mutex
	entries map[sessionCreateKey]*placementBinding
}

func (r *SessionCreateRegistry) claimPlacement(
	ctx context.Context,
	key sessionCreateKey,
	req contract.CreateSessionRequest,
	now func() time.Time,
) (*placementBinding, func(), error) {
	if key.id == "" {
		return &placementBinding{}, func() {}, nil
	}
	b := &r.placements
	for {
		b.mu.Lock()
		maps.DeleteFunc(
			b.entries,
			func(_ sessionCreateKey, e *placementBinding) bool { return e.busy == nil && !now().Before(e.expires) },
		)
		entry := b.entries[key]
		if entry == nil {
			entry = &placementBinding{request: req}
			if b.entries == nil {
				b.entries = make(map[sessionCreateKey]*placementBinding)
			}
			b.entries[key] = entry
		} else if !reflect.DeepEqual(entry.request, req) {
			b.mu.Unlock()
			return nil, nil, errSessionCreateKeyReused
		}
		if busy := entry.busy; busy != nil {
			b.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-busy:
				continue
			}
		}
		if entry.decision.Chosen.ComputerID == computers.LocalID {
			// Another create can prune expired records while this replay resolves its caller.
			r.sessionCreates.mu.Lock()
			record := r.sessionCreates.entries[key]
			if record != nil {
				record.heldByPlacement = true
			}
			r.sessionCreates.mu.Unlock()
			if record == nil {
				err := &placementReplayExpired{computer: entry.decision.Chosen.Name}
				b.mu.Unlock()
				return nil, nil, err
			}
		}
		entry.busy = make(chan struct{})
		b.mu.Unlock()
		return entry, func() { r.finishPlacement(key, entry, now()) }, nil
	}
}

func (r *SessionCreateRegistry) finishPlacement(key sessionCreateKey, entry *placementBinding, now time.Time) {
	r.placements.mu.Lock()
	defer r.placements.mu.Unlock()
	r.sessionCreates.mu.Lock()
	defer r.sessionCreates.mu.Unlock()
	record := r.sessionCreates.entries[key]
	if record != nil {
		record.heldByPlacement = false
	}
	switch entry.decision.Chosen.ComputerID {
	case "":
		delete(r.placements.entries, key)
	case computers.LocalID:
		// Settlement and a successful replay set the actual local deadline.
		if record == nil {
			delete(r.placements.entries, key)
		} else {
			entry.targetUntil, entry.expires = record.expiresAt, record.expiresAt
		}
	default:
		entry.expires = now.Add(sessionCreateReplayTTL)
	}
	close(entry.busy)
	entry.busy = nil
}

type placementOutcome uint8

const (
	placementUnbound placementOutcome = iota
	placementAccepted
	placementUnconfirmed
	placementStale
)

type placementAttempt struct {
	outcome placementOutcome
	refusal computers.CandidateState
}

type autoSessionRequest struct {
	request contract.CreateSessionRequest
	reach   func(remoteproto.ComputerID) bool
}

// The sender writes the final answer on its own transport. A refusal or stale grant leaves it unwritten.
type placementSender func(
	context.Context, computers.PlacementDecision, *contract.CreateSessionRequest, bool,
) placementAttempt

// placeAutoSession owns the key and grants. It returns failures that precede a final send.
func (h *BaseHandlers) placeAutoSession(
	ctx context.Context,
	key sessionCreateKey,
	in autoSessionRequest,
	profile string,
	send placementSender,
) error {
	binding, finish, err := h.claimPlacement(ctx, key, in.request, h.nowUTC)
	if err != nil {
		return err
	}
	defer finish()
	service := h.PlacementService()
	d := binding.decision
	grant := computers.Reservation{ID: binding.reservationID}
	replay := d.Chosen.ComputerID != ""
	if replay && in.reach != nil && !in.reach(d.Chosen.ComputerID) {
		return computers.NoEligibleComputer(map[string]string{string(d.Chosen.ComputerID): hostNotPermitted})
	}
	for {
		if d.Chosen.ComputerID == "" {
			d, grant, err = h.reserveAutoSession(ctx, service, binding, &in, profile)
			if err != nil {
				return err
			}
		}
		binding.decision, binding.reservationID = d, grant.ID
		result, err := h.sendPlacedSession(ctx, send, binding, in.request, grant, replay)
		if err != nil {
			return err
		}
		if result.outcome == placementAccepted || result.outcome == placementUnconfirmed {
			return nil
		}
		binding.decision = computers.PlacementDecision{}
		binding.reservationID = ""
		if replay && result.outcome == placementStale {
			// The target checked the key before the grant. Nothing started, so take a fresh sample once.
			replay = false
			d = computers.PlacementDecision{}
			continue
		}
		if result.refusal == "" {
			return nil
		}
		d, grant, err = binding.retryAutoSession(ctx, service, d, result.refusal, replay, in.reach)
		replay = false
		if err != nil {
			return err
		}
	}
}

func (h *BaseHandlers) reserveAutoSession(
	ctx context.Context,
	service computers.PlacementService,
	binding *placementBinding,
	in *autoSessionRequest,
	profile string,
) (computers.PlacementDecision, computers.Reservation, error) {
	project := in.request.ProjectComputerID
	if project != "" && project != computers.LocalID && in.reach != nil && !in.reach(project) {
		err := computers.NoEligibleComputer(map[string]string{string(project): hostNotPermitted})
		return computers.PlacementDecision{}, computers.Reservation{}, err
	}
	r, err := h.SessionPlacementRequest(ctx, &in.request, profile)
	if err != nil {
		return computers.PlacementDecision{}, computers.Reservation{}, err
	}
	binding.input = r
	r.Reach = in.reach
	return service.Reserve(ctx, r)
}

func (b *placementBinding) retryAutoSession(
	ctx context.Context,
	service computers.PlacementService,
	d computers.PlacementDecision,
	refusal computers.CandidateState,
	replay bool,
	reach func(remoteproto.ComputerID) bool,
) (computers.PlacementDecision, computers.Reservation, error) {
	if replay && reach != nil {
		// A replay can have narrower access than the original sample.
		for i := range d.Candidates {
			if !reach(d.Candidates[i].ComputerID) {
				d.Candidates[i].State = hostNotPermitted
			}
		}
	}
	if d.Chosen.State != computers.Available && refusal == computers.AutomaticLimitReached {
		err := computers.NoEligibleComputer(map[string]string{string(d.Chosen.ComputerID): string(refusal)})
		return computers.PlacementDecision{}, computers.Reservation{}, err
	}
	return service.Retry(ctx, b.input, d, refusal)
}

func remoteCreateTimeout(req *contract.CreateSessionRequest) time.Duration {
	if req.NewWorktree != nil {
		return worktree.MoveProjectTimeout
	}
	return 30 * time.Second
}

func (h *BaseHandlers) sendPlacedSession(
	ctx context.Context,
	send placementSender,
	binding *placementBinding,
	req contract.CreateSessionRequest,
	grant computers.Reservation,
	replay bool,
) (result placementAttempt, err error) {
	d := binding.decision
	if grant.Release != nil {
		defer func() {
			if result.outcome != placementAccepted || d.Chosen.ComputerID == computers.LocalID {
				grant.Release()
			}
		}()
	}
	req.ProjectComputerID, req.Workspace, req.WorkspacePath = "", d.Chosen.WorkspaceID, ""
	req.ReservationID, req.Placed, req.PlacementRuntime = grant.ID, placementInput(d), nil
	if d.Chosen.ComputerID == computers.LocalID {
		return send(ctx, d, &req, replay), nil
	}
	req.Computer = ""
	wait := remoteCreateTimeout(&req)
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	sent := h.nowUTC()
	// The entire send must fit. A late request could otherwise create a new session.
	if replay && sent.Add(wait).After(binding.targetUntil) {
		return placementAttempt{}, &placementReplayExpired{computer: d.Chosen.Name}
	}
	result = send(ctx, d, &req, replay)
	// A lost reply cannot prove that a repeat refreshed the target record.
	if !replay || result.outcome == placementAccepted {
		binding.targetUntil = sent.Add(sessionCreateTTL(true))
	}
	return result, nil
}
