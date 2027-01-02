package instancemove

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// The Cloud suite exercises the real account transaction and concurrent decisions.
// Here each computer has an independent clock, journal, signing key and agent state.
// Requests pass through the peer decoder, including the binary payload.
type movePair struct {
	source, target            *moveHost
	decision                  remoteproto.AgentMoveDecision
	restore                   remoteproto.AgentMoveDecision
	restoreErr                error
	outage, loseConfirmation  bool
	oldCloud, losePreparation bool
	noPreflight, retiredOwner bool
	ownerID                   remoteproto.ComputerID
	lastReleased              int64
	releaseErr                error
	reads                     int
}

type moveHost struct {
	*Coordinator
	pair            *movePair
	id              string
	key             ed25519.PrivateKey
	public          remoteproto.JWK
	now             time.Time
	row             *Journal
	linked, offline bool
	mode            string
	jobs            [2]bool
	checks, stops   int
	failAt          string
	failInstall     bool
}

func newMovePair(t *testing.T) *movePair {
	t.Helper()
	p := &movePair{ownerID: "source"}
	makeHost := func(id string, offset time.Duration) *moveHost {
		h := &moveHost{
			pair: p,
			now:  time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC).Add(offset),
		}
		h.link(t, id)
		h.restart(t)
		return h
	}
	p.source = makeHost("source", 0)
	p.target = makeHost("target", 6*time.Hour)
	p.source.mode = "active"
	p.source.jobs = [2]bool{true, false}
	return p
}

func (h *moveHost) link(t *testing.T, id string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwk, err := remoteproto.NewPublicJWK(pub)
	if err != nil {
		t.Fatal(err)
	}
	h.id, h.key, h.public, h.linked = id, key, jwk, true
}

func (h *moveHost) restart(t *testing.T) {
	t.Helper()
	if h.Coordinator != nil {
		h.Close()
	}
	h.Coordinator = New(t.Context(), Options{
		State: h, Store: h, Cloud: h, Peer: h,
		Now:    func() time.Time { return h.now },
		Config: func() Config { return Config{MaxPayloadBytes: 4096, PhaseTimeout: time.Minute} },
		Local:  func() Computer { return Computer{ID: h.id, Name: h.id, AccountID: "account", Plan: "pro"} },
		Lookup: func(_ context.Context, id string) (remoteproto.AccountComputer, error) {
			for _, peer := range []*moveHost{h.pair.source, h.pair.target} {
				if peer.id == id && peer.linked {
					return remoteproto.AccountComputer{
						ID:         remoteproto.ComputerID(id),
						Name:       id,
						AccountID:  "account",
						SigningJWK: &peer.public,
					}, nil
				}
			}
			return remoteproto.AccountComputer{}, ErrMissing
		},
	})
	t.Cleanup(h.Close)
}

func (h *moveHost) recoverAtBoot(t *testing.T) {
	t.Helper()
	h.restart(t)
	if err := h.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.workers.Wait()
}

func (h *moveHost) Capabilities(context.Context, string) ([]string, error) {
	return []string{remoteproto.AgentInstanceMoveProtocol}, nil
}

func (h *moveHost) Send(ctx context.Context, id, op string, m *Message, data []byte) (Reply, error) {
	target := h.pair.target
	if id != target.id || target.offline || h.failAt == op {
		return Reply{}, refuse(Unavailable)
	}
	if op != opPayload {
		var err error
		data, err = json.Marshal(m)
		if err != nil {
			return Reply{}, err
		}
	}
	reply, err := target.Dispatch(ctx, m.MoveID, op, bytes.NewReader(data))
	if err == nil && op == opPayload && h.pair.losePreparation {
		target.offline = true
		return Reply{}, refuse(Unavailable)
	}
	return reply, err
}

func (h *moveHost) Sign(_ context.Context, p remoteproto.AgentMoveProof) (string, error) {
	return remoteproto.SignAgentMoveProof(h.key, p)
}

func (h *moveHost) ReadAgentMove(
	_ context.Context,
	ref remoteproto.AgentMoveRef,
) (remoteproto.AgentMoveDecision, error) {
	p := h.pair
	p.reads++
	if p.oldCloud {
		return remoteproto.AgentMoveDecision{}, refuse(Unsupported)
	}
	if p.outage || h.offline {
		return remoteproto.AgentMoveDecision{}, refuse(Unavailable)
	}
	if p.decision.State == "" || h.row == nil || ref.Token != h.row.Token {
		return remoteproto.AgentMoveDecision{}, ErrMissing
	}
	return p.decision, nil
}

func (h *moveHost) Change(
	_ context.Context,
	op string,
	r remoteproto.AgentMoveRequest,
) (remoteproto.AgentMoveDecision, error) {
	p := h.pair
	d := &p.decision
	if p.oldCloud || (p.noPreflight && op == remoteproto.AgentMovePreflight) {
		return remoteproto.AgentMoveDecision{}, refuse(Unsupported)
	}
	if op == Reserve && h.failAt == InProgress {
		return remoteproto.AgentMoveDecision{}, refuse(InProgress)
	}
	if p.outage || h.offline || h.failAt == op {
		return remoteproto.AgentMoveDecision{}, refuse(Unavailable)
	}
	switch op {
	case remoteproto.AgentMovePreflight:
		if r.SourceComputerID != remoteproto.ComputerID(h.id) || !p.eligible() {
			return *d, refuse(Lost)
		}
		return remoteproto.AgentMoveDecision{
			State: remoteproto.AgentMoveEligible, OwnerGeneration: r.OwnerGeneration,
		}, nil
	case Reserve, remoteproto.AgentMoveRelease:
		return p.allocate(op, r)
	case Confirm:
		return p.confirmMove(r)
	case Activate:
		if !decided(*d) || d.OwnerGeneration != d.Generation {
			return *d, refuse(Lost)
		}
		d.State = remoteproto.AgentMoveActive
	case remoteproto.AgentMoveRestore:
		return p.restoreMove()
	default:
		return *d, refuse(Invalid)
	}
	return *d, nil
}

func (p *movePair) confirmMove(r remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	d := &p.decision
	if d.State == remoteproto.AgentMoveReleased {
		return *d, refuse(Lost)
	}
	proof, err := remoteproto.VerifyAgentMoveProof(r.Proof, p.source.public)
	if err != nil || proof.Generation != d.Generation ||
		!proof.Matches(r.AgentMoveRef, Confirm, p.ownerID, remoteproto.ComputerID(p.target.id)) {
		return *d, refuse(Invalid)
	}
	d.State, d.OwnerGeneration = remoteproto.AgentMoveConfirmed, d.Generation
	d.ConfirmationDigest = remoteproto.AgentMoveDigest(r.Proof)
	if p.loseConfirmation {
		p.outage = true
		return remoteproto.AgentMoveDecision{}, refuse(Unavailable)
	}
	return *d, nil
}

func (p *movePair) restoreMove() (remoteproto.AgentMoveDecision, error) {
	d := &p.decision
	if p.restoreErr != nil {
		return remoteproto.AgentMoveDecision{}, p.restoreErr
	}
	if d.State == remoteproto.AgentMoveReleased {
		return *d, refuse(Lost)
	}
	if d.State == remoteproto.AgentMoveReserved {
		d.State = remoteproto.AgentMoveReleased
	}
	if d.State == "" {
		*d = p.restore
	}
	d.OwnerGeneration = p.restore.Generation
	return p.restore, nil
}

func (p *movePair) eligible() bool {
	return p.ownerID == remoteproto.ComputerID(p.source.id) || p.retiredOwner && p.source.id != p.target.id
}

func (p *movePair) allocate(op string, r remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	d := &p.decision
	if !p.eligible() || (op == Reserve && r.SourceComputerID != remoteproto.ComputerID(p.source.id)) {
		return *d, refuse(Lost)
	}
	if op == Reserve {
		if !p.target.linked {
			return remoteproto.AgentMoveDecision{}, refuse(Unavailable)
		}
		if d.State == remoteproto.AgentMoveReleased {
			return *d, refuse(Lost)
		}
	} else {
		if p.releaseErr != nil {
			return remoteproto.AgentMoveDecision{}, p.releaseErr
		}
		if decided(*d) {
			return *d, refuse(Lost)
		}
	}
	if d.State == "" {
		if r.OwnerGeneration < 1 || string(r.TargetComputerID) != p.target.id {
			return *d, refuse(Invalid)
		}
		p.ownerID, p.retiredOwner = remoteproto.ComputerID(p.source.id), false
		d.Generation, d.OwnerGeneration = max(p.lastReleased, r.OwnerGeneration)+1, r.OwnerGeneration
		d.State = remoteproto.AgentMoveReserved
	}
	if op == remoteproto.AgentMoveRelease {
		d.State = remoteproto.AgentMoveReleased
		p.lastReleased = d.Generation
	}
	return *d, nil
}

func (h *moveHost) SaveMove(_ context.Context, j *Journal) error {
	row := *j
	h.row = &row
	return nil
}
func (h *moveHost) InsertMove(ctx context.Context, j *Journal) error {
	if ids, _ := h.OpenMoves(ctx); len(ids) != 0 {
		return refuse(InProgress)
	}
	// Each fixture keeps the current attempt and the last released generation.
	if j.Role == Source && h.pair.decision.State == remoteproto.AgentMoveReleased {
		h.pair.decision = remoteproto.AgentMoveDecision{}
	}
	return h.SaveMove(ctx, j)
}
func (h *moveHost) ReadMove(_ context.Context, id string) (*Journal, error) {
	if h.row == nil || h.row.MoveID != id {
		return nil, ErrMissing
	}
	row := *h.row
	return &row, nil
}
func (h *moveHost) OpenMoves(context.Context) ([]string, error) {
	if h.row == nil {
		return nil, nil
	}
	if !h.row.CleanupPending {
		switch h.row.Phase {
		case Completed, Failed, Canceled, Superseded:
			return nil, nil
		}
	}
	return []string{h.row.MoveID}, nil
}
func (h *moveHost) PendingMove(ctx context.Context, _ string) (*Journal, error) {
	ids, _ := h.OpenMoves(ctx)
	if len(ids) == 0 {
		return nil, ErrMissing
	}
	return h.ReadMove(ctx, ids[0])
}
func (h *moveHost) OwnedMoves(context.Context) ([]string, error) {
	if h.row != nil && (h.row.Phase == Completed || h.row.Phase == Activate || h.row.Phase == Restoring ||
		h.row.Stopping) &&
		(h.mode == "active" || h.mode == "paused") {
		return []string{h.row.InstanceID}, nil
	}
	return nil, nil
}
func (h *moveHost) OwnedMove(ctx context.Context, _ string) (*Journal, error) {
	ids, _ := h.OwnedMoves(ctx)
	if len(ids) == 0 {
		return nil, ErrMissing
	}
	return h.ReadMove(ctx, h.row.MoveID)
}

func (h *moveHost) Preflight(context.Context, *Transfer) (Plan, error) {
	return Plan{Definition: Definition{Digest: "same", Files: map[string]string{"agent.md": "digest"}}}, nil
}
func (h *moveHost) Admit(_ context.Context, t *Transfer, def Definition) (Plan, error) {
	if def.Files["agent.md"] != "digest" {
		return Plan{}, refuse(Blocked)
	}
	t.Target.ProfileID = "local"
	return Plan{}, nil
}

func (h *moveHost) Freeze(context.Context, *Transfer) (Snapshot, error) {
	s := Snapshot{PreviousStateJSON: h.mode, HeldAutomationJSON: "[true,false]"}
	h.mode = "moving"
	h.jobs = [2]bool{}
	h.row.Snapshot = s
	if h.failAt == Freeze {
		return s, refuse(Blocked)
	}
	return s, nil
}

func (h *moveHost) Release(_ context.Context, _ *Transfer, s Snapshot) error {
	if h.mode == "moving" {
		h.mode = s.PreviousStateJSON
		return json.Unmarshal([]byte(s.HeldAutomationJSON), &h.jobs)
	}
	return nil
}

func (h *moveHost) Export(_ context.Context, _ *Transfer, s Snapshot) (Payload, error) {
	if h.failAt == Export {
		return Payload{}, refuse(Blocked)
	}
	data, err := json.Marshal(s)
	return Payload{Data: data, Digest: remoteproto.AgentMoveDigest(string(data))}, err
}

func (h *moveHost) Import(_ context.Context, _ *Transfer, p Payload) (Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(p.Data, &s); err != nil {
		return s, err
	}
	h.row.Snapshot = s
	h.mode = "arriving"
	return s, nil
}

func (h *moveHost) RemoveImport(context.Context, *Transfer) error {
	if h.mode == "arriving" {
		h.mode = ""
	}
	return nil
}

func (h *moveHost) Archive(context.Context, *Transfer) error {
	if h.failAt == Archive {
		return refuse(Unavailable)
	}
	h.mode = "archived"
	h.jobs = [2]bool{}
	return nil
}

func (h *moveHost) Activate(_ context.Context, t *Transfer, s Snapshot) error {
	if h.failAt == Activate || h.failInstall {
		return refuse(Unavailable)
	}
	if t.Target.ComputerID != h.id || t.Generation != h.pair.decision.OwnerGeneration {
		return errors.New("activation without ownership")
	}
	if h.mode == "active" || h.mode == "paused" {
		return nil
	}
	h.mode = s.PreviousStateJSON
	if h.mode == "active" && !h.now.Before(t.CopyAt) {
		h.checks++
	}
	return json.Unmarshal([]byte(s.HeldAutomationJSON), &h.jobs)
}

func (h *moveHost) Complete(context.Context, *Transfer) error {
	if h.failAt == Complete {
		return refuse(Unavailable)
	}
	h.stops++
	return nil
}
