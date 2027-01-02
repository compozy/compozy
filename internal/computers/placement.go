package computers

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	LocalID               remoteproto.ComputerID = "local"
	AutoPlacement                                = "auto"
	PlacementProtocol                            = "placement/1"
	PlacementTimeout                             = 2 * time.Second
	ReservationTimeout                           = 5 * time.Second
	Available             CandidateState         = "available"
	Selected              CandidateState         = "selected"
	AutomaticLimitReached CandidateState         = "automatic_limit_reached"
	NoAnswer              CandidateState         = "no_answer"
	UpdateRequired        CandidateState         = "update_required"
	AllFull               PlacementReason        = "all_full"
	NoOtherComputer       PlacementReason        = "no_other_computer"
	LocalUnavailable      PlacementReason        = "local_unavailable"
	LocalResource         PlacementReason        = "local_resource"
)

type CandidateState string
type PlacementReason string

type PlacementCandidate struct {
	ComputerID        remoteproto.ComputerID
	Name, WorkspaceID string
	Preference        int
	State             CandidateState
	Occupied, Limit   int
	Load              *float64
}

type PlacementDecision struct {
	Chosen     PlacementCandidate
	Reason     PlacementReason
	Candidates []PlacementCandidate
}

func (d PlacementDecision) Cause() string {
	if d.Reason == "local_pressure" {
		return string(d.Local().State)
	}
	return ""
}

func (d PlacementDecision) Local() PlacementCandidate {
	for _, c := range d.Candidates {
		if c.ComputerID == LocalID {
			return c
		}
	}
	return PlacementCandidate{}
}

func (c PlacementCandidate) state() CandidateState {
	switch {
	case c.State != "" && c.State != Available && c.State != Selected:
		return c.State
	case c.Preference <= 0:
		return "manual_only"
	case c.WorkspaceID == "":
		return "project_not_found"
	case c.Limit <= 0:
		return NoAnswer
	case c.Occupied >= c.Limit:
		return AutomaticLimitReached
	default:
		return Available
	}
}

func (c PlacementCandidate) full() bool {
	switch c.State {
	case AutomaticLimitReached:
		return true
	case "cpu_busy", "memory_busy", "on_battery", "low_disk":
		return c.ComputerID == LocalID
	}
	return false
}

func SelectPlacement(candidates []PlacementCandidate) (PlacementDecision, error) {
	d := PlacementDecision{Candidates: slices.Clone(candidates)}
	best := -1
	for i := range d.Candidates {
		c := &d.Candidates[i]
		c.State = c.state()
		if c.State != Available && !c.full() {
			continue
		}
		if best < 0 || placementBefore(*c, d.Candidates[best]) {
			best = i
		}
	}
	if best < 0 {
		reasons := make(map[string]string, len(d.Candidates))
		for _, c := range d.Candidates {
			reasons[string(c.ComputerID)] = string(c.State)
		}
		return d, NoEligibleComputer(reasons)
	}
	d.Chosen = d.Candidates[best]
	d.Reason = d.reason()
	d.Candidates[best].State = Selected
	return d, nil
}

func placementBefore(a, b PlacementCandidate) bool {
	if a.full() != b.full() {
		return !a.full()
	}
	if !a.full() && a.Preference != b.Preference {
		return a.Preference > b.Preference
	}
	if (a.ComputerID == LocalID) != (b.ComputerID == LocalID) {
		return a.ComputerID == LocalID
	}
	return cmp.Or(cmp.Compare(a.Occupied*b.Limit, b.Occupied*a.Limit),
		cmp.Compare(b.Limit-b.Occupied, a.Limit-a.Occupied),
		cmp.Compare(a.Name, b.Name), cmp.Compare(a.ComputerID, b.ComputerID)) < 0
}

func (d PlacementDecision) reason() PlacementReason {
	if d.Chosen.full() {
		if d.Chosen.State == AutomaticLimitReached || d.Chosen.Limit > 0 && d.Chosen.Occupied >= d.Chosen.Limit {
			return AllFull
		}
		return NoOtherComputer
	}
	if d.Chosen.ComputerID == LocalID {
		return "local_available"
	}
	local := d.Local()
	switch local.State {
	case "local_execution_disabled":
		return "local_execution_disabled"
	case "cpu_busy", "memory_busy":
		return "local_pressure"
	case "on_battery":
		return "local_on_battery"
	case "low_disk":
		return "local_low_disk"
	case AutomaticLimitReached:
		return "local_full"
	case Available:
		return "preferred_computer"
	}
	return LocalUnavailable
}

func NoEligibleComputer(reasons map[string]string) error {
	return &Failure{
		Status:  http.StatusConflict,
		Code:    "no_eligible_computer",
		Message: "No computer can run this project.",
		Details: reasons,
	}
}

type NameRequest struct {
	Required, Optional []string
	InCommit           map[string]bool
}

// PlacementRequest contains only facts used to evaluate the requested work.
type PlacementRequest struct {
	Kind                                             string
	RequestID, WorkspaceID, ProfileID, RepositoryKey string
	ProjectComputerID                                remoteproto.ComputerID
	Agent, Provider, Model                           string
	Skills, MCPServers                               NameRequest
	ProbeDeadline                                    time.Time
	NewWorktree                                      bool
	Reach                                            func(remoteproto.ComputerID) bool
	StayLocal                                        PlacementReason
}

type Reservation struct {
	ID        string
	ExpiresAt time.Time
	Release   func()
}

type Placer interface {
	Preview(context.Context, PlacementRequest) (PlacementDecision, error)
	Reserve(context.Context, PlacementRequest) (PlacementDecision, Reservation, error)
}

type PlacementService struct {
	Candidates func(context.Context, PlacementRequest) ([]PlacementCandidate, error)
	Capacity   func(context.Context, PlacementRequest, *PlacementCandidate)
	Acquire    func(context.Context, PlacementRequest, PlacementCandidate) (Reservation, CandidateState)
}

var _ Placer = PlacementService{}

func (p PlacementService) Preview(ctx context.Context, r PlacementRequest) (PlacementDecision, error) {
	deadline := time.Now().Add(PlacementTimeout)
	if !r.ProbeDeadline.IsZero() && r.ProbeDeadline.Before(deadline) {
		deadline = r.ProbeDeadline
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	candidates, err := p.Candidates(ctx, r)
	if err != nil {
		return PlacementDecision{}, err
	}
	var wg sync.WaitGroup
	for i := range candidates {
		c := &candidates[i]
		if c.State != "" {
			continue
		}
		if (r.StayLocal != "" && c.ComputerID != cmp.Or(r.ProjectComputerID, LocalID)) ||
			(r.Reach != nil && !r.Reach(c.ComputerID)) {
			c.State = "not_permitted"
			continue
		}
		if c.Preference == 0 {
			c.State = "manual_only"
			continue
		}
		wg.Go(func() { p.Capacity(ctx, r, c) })
	}
	wg.Wait()
	return choose(r, candidates)
}

func choose(r PlacementRequest, candidates []PlacementCandidate) (PlacementDecision, error) {
	d, err := SelectPlacement(candidates)
	if err == nil && r.StayLocal != "" && d.Chosen.State == Available {
		d.Reason = r.StayLocal
	}
	return d, err
}

func (p PlacementService) Reserve(ctx context.Context, r PlacementRequest) (PlacementDecision, Reservation, error) {
	d, err := p.Preview(ctx, r)
	if err != nil {
		return d, Reservation{}, err
	}
	return p.reserve(ctx, r, d)
}

// Retry keeps the original sample. Each refusal removes a free candidate permanently.
func (p PlacementService) Retry(
	ctx context.Context,
	r PlacementRequest,
	d PlacementDecision,
	state CandidateState,
) (PlacementDecision, Reservation, error) {
	next, err := refuse(r, d, state)
	if err != nil {
		return next, Reservation{}, err
	}
	return p.reserve(ctx, r, next)
}

func refuse(r PlacementRequest, d PlacementDecision, state CandidateState) (PlacementDecision, error) {
	slog.Info("computers.reservation.refused", "computer", d.Chosen.ComputerID, "state", state)
	candidates := slices.Clone(d.Candidates)
	for i := range candidates {
		c := &candidates[i]
		if c.ComputerID != d.Chosen.ComputerID {
			continue
		}
		if state == Available || state == Selected || state == "" {
			state = NoAnswer
		}
		c.State = state
		if state == AutomaticLimitReached {
			c.Occupied = max(c.Occupied, c.Limit)
		}
	}
	return choose(r, candidates)
}

func (p PlacementService) reserve(
	ctx context.Context,
	r PlacementRequest,
	d PlacementDecision,
) (PlacementDecision, Reservation, error) {
	var grant Reservation
	for d.Chosen.State == Available {
		if err := ctx.Err(); err != nil {
			return d, Reservation{}, err
		}
		attempt, cancel := context.WithTimeout(ctx, ReservationTimeout)
		res, state := p.Acquire(attempt, r, d.Chosen)
		cancel()
		if state == "" {
			if err := ctx.Err(); err != nil {
				if res.Release != nil {
					res.Release()
				}
				return d, Reservation{}, err
			}
			grant = res
			break
		}
		if res.Release != nil {
			res.Release()
		}
		next, err := refuse(r, d, state)
		if err != nil {
			return next, Reservation{}, err
		}
		d = next
	}
	states := make(map[string]CandidateState, len(d.Candidates))
	for _, c := range d.Candidates {
		states[string(c.ComputerID)] = c.State
	}
	var load any
	if d.Chosen.Load != nil {
		load = *d.Chosen.Load
	}
	slog.InfoContext(
		ctx,
		"computers.placement.decided",
		"kind",
		cmp.Or(r.Kind, "session"),
		"computer",
		d.Chosen.ComputerID,
		"reason",
		d.Reason,
		"occupied",
		d.Chosen.Occupied,
		"limit",
		d.Chosen.Limit,
		"load",
		load,
		"candidates",
		states,
	)
	return d, grant, nil
}

func ProbeState(status int, err error) CandidateState {
	switch {
	case status == http.StatusNotFound:
		return UpdateRequired
	case status == http.StatusForbidden:
		return "not_permitted"
	case err != nil || status != http.StatusOK:
		return NoAnswer
	default:
		return ""
	}
}

// RetryPlacement selects again without acquiring a second slot before peer admission.
func RetryPlacement(previous PlacementDecision, state CandidateState) (PlacementDecision, error) {
	return refuse(PlacementRequest{}, previous, state)
}
