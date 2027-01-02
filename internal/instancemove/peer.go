package instancemove

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"strings"

	"github.com/compozy/compozy/internal/remoteproto"
)

const PeerPath = "/api/agent-instance-moves/peer/"
const ManifestLimit = 8 << 20

// Message is an authenticated request only. No reply contains a decision token.
type Message struct {
	Transfer
	AccountID    string     `json:"account_id"`
	Token        string     `json:"token"`
	Definition   Definition `json:"definition,omitzero"`
	Preparation  string     `json:"preparation,omitempty"`
	Confirmation string     `json:"confirmation,omitempty"`
	Digest       string     `json:"digest,omitempty"`
	Operation    string     `json:"operation"`
	Signature    string     `json:"signature,omitempty"`
}

type Reply struct {
	Target          Endpoint `json:"target"`
	Plan            Plan     `json:"plan"`
	Phase           string   `json:"phase"`
	Digest          string   `json:"digest,omitempty"`
	Code            string   `json:"code,omitempty"`
	MaxPayloadBytes int64    `json:"max_payload_bytes"`
}

func validDefinition(def Definition) bool {
	if len(def.Files) > MaxDefinitionFiles || len(def.Digest) > 128 {
		return false
	}
	if len(def.VaultNames)+len(def.MCPLogins) > MaxDefinitionFiles {
		return false
	}
	for _, names := range [][]string{def.VaultNames, def.MCPLogins} {
		for _, name := range names {
			if name == "" || len(name) > MaxDefinitionPathBytes || strings.ContainsAny(name, "\r\n\x00") {
				return false
			}
		}
	}
	for path, digest := range def.Files {
		if len(path) > MaxDefinitionPathBytes || len(digest) > 128 || !fs.ValidPath(path) || path == "." ||
			strings.ContainsAny(path, "\\:\x00") {
			return false
		}
	}
	return true
}

func validPayload(p Payload, limit int64) bool {
	if len(p.Data) == 0 || int64(len(p.Data)) > limit {
		return false
	}
	sum := sha256.Sum256(p.Data)
	return base64.RawURLEncoding.EncodeToString(sum[:]) == p.Digest
}

func (c *Coordinator) sign(ctx context.Context, j *Journal, phase string, generation int64) (string, error) {
	return c.Cloud.Sign(ctx, remoteproto.AgentMoveProof{
		Protocol: remoteproto.AgentInstanceMoveProtocol, Phase: phase, AccountID: j.AccountID, OriginID: j.InstanceID,
		MoveID: j.MoveID, SourceComputerID: remoteproto.ComputerID(j.Source.ComputerID),
		TargetComputerID: remoteproto.ComputerID(j.Target.ComputerID), Generation: generation,
		TokenDigest: remoteproto.AgentMoveDigest(j.Token), PayloadDigest: j.Digest,
	})
}

func (c *Coordinator) send(ctx context.Context, j *Journal, op string, payload []byte) (Reply, error) {
	m := &Message{Transfer: j.Transfer, AccountID: j.AccountID, Token: j.Token, Operation: op,
		Preparation: j.Preparation, Confirmation: j.Confirmation, Digest: j.Digest}
	if op == opAdmit || op == Prepare {
		m.Definition = j.Definition
	}
	if op != opPayload {
		raw, err := json.Marshal(m, json.Deterministic(true))
		if err != nil {
			return Reply{}, err
		}
		envelope := &Journal{
			Transfer:  j.Transfer,
			AccountID: j.AccountID,
			Token:     j.Token,
			Digest:    remoteproto.AgentMoveDigest(string(raw)),
		}
		m.Signature, err = c.sign(ctx, envelope, Prepare, j.Generation+1)
		if err != nil {
			return Reply{}, err
		}
	}
	return c.Peer.Send(ctx, j.Target.ComputerID, op, m, payload)
}

func (m *Message) addressedTo(local Computer) bool {
	return local.ID != "" && local.ID == m.Target.ComputerID && local.AccountID != "" &&
		local.AccountID == m.AccountID && m.Generation >= 1 && len(m.Token) >= 26 && len(m.Token) <= 256 &&
		m.InstanceID != "" && validDefinition(m.Definition)
}

func (c *Coordinator) verify(ctx context.Context, m *Message) error {
	local := c.Local()
	if !m.addressedTo(local) {
		return refuse(Invalid)
	}
	source, err := c.Lookup(ctx, m.Source.ComputerID)
	if err != nil || source.AccountID != local.AccountID || source.SigningJWK == nil {
		return refuse(invalidSourceKey)
	}
	proof, err := remoteproto.VerifyAgentMoveProof(m.Signature, *source.SigningJWK)
	ref := remoteproto.AgentMoveRef{AccountID: m.AccountID, OriginID: m.InstanceID, MoveID: m.MoveID, Token: m.Token}
	target := remoteproto.ComputerID(local.ID)
	if err != nil || !proof.Matches(ref, Prepare, source.ID, target) {
		return refuse(Invalid)
	}
	m.Signature = ""
	raw, err := json.Marshal(m, json.Deterministic(true))
	if err != nil || proof.PayloadDigest != remoteproto.AgentMoveDigest(string(raw)) {
		return refuse(Invalid)
	}
	if m.Operation == Prepare {
		p, err := remoteproto.VerifyAgentMoveProof(m.Preparation, *source.SigningJWK)
		if err != nil || !p.Matches(ref, Prepare, source.ID, target) || p.PayloadDigest != m.Digest ||
			p.Generation != m.Generation+1 {
			return refuse(Invalid)
		}
	}
	return nil
}

func (c *Coordinator) Dispatch(ctx context.Context, id, op string, body io.Reader) (Reply, error) {
	if !strings.HasPrefix(id, "im_") || len(id) > 128 {
		return Reply{}, refuse(Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, c.Config().PhaseTimeout)
	defer cancel()
	if op == opPayload {
		return c.receive(ctx, id, body)
	}
	var m Message
	if err := json.UnmarshalRead(
		io.LimitReader(body, ManifestLimit+1),
		&m,
		json.RejectUnknownMembers(true),
	); err != nil ||
		m.MoveID != id ||
		m.Operation != op {
		return Reply{}, refuse(Invalid)
	}
	if err := c.verify(ctx, &m); err != nil {
		return Reply{}, err
	}
	if op == opAdmit {
		return c.admit(ctx, &m)
	}
	defer c.lock(id)()
	j, err := c.Store.ReadMove(ctx, id)
	if errors.Is(err, ErrMissing) && op == Prepare {
		return c.createArrival(ctx, &m)
	}
	if err != nil {
		return Reply{}, err
	}
	if j.Role != Target || j.Token != m.Token || j.Source.ComputerID != m.Source.ComputerID ||
		j.InstanceID != m.InstanceID ||
		j.Digest != m.Digest {
		return Reply{}, refuse(Invalid)
	}
	return c.targetOperation(ctx, j, &m)
}

func (c *Coordinator) admit(ctx context.Context, m *Message) (Reply, error) {
	if c.Local().Plan != "pro" {
		return Reply{}, refuse(requiresPro)
	}
	if c.Resolve != nil {
		if err := c.Resolve(ctx, &m.Transfer); err != nil {
			return Reply{}, err
		}
	}
	plan, err := c.State.Admit(ctx, &m.Transfer, m.Definition)
	if err != nil {
		return Reply{}, err
	}
	plan.Definition = Definition{}
	return Reply{Target: m.Target, Plan: plan, MaxPayloadBytes: c.Config().MaxPayloadBytes}, nil
}

func (c *Coordinator) createArrival(ctx context.Context, m *Message) (Reply, error) {
	reply, err := c.admit(ctx, m)
	if err != nil {
		return Reply{}, err
	}
	if len(reply.Plan.Blockers) != 0 || m.MaxPayloadBytes <= 0 || m.MaxPayloadBytes > reply.MaxPayloadBytes {
		return Reply{}, refuse(Blocked)
	}
	timeout := c.Config().PhaseTimeout
	j := &Journal{
		Transfer:    m.Transfer,
		Plan:        reply.Plan,
		AccountID:   m.AccountID,
		Token:       m.Token,
		Preparation: m.Preparation,
		Role:        Target,
		Phase:       Arriving,
		Digest:      m.Digest,
		Timeout:     timeout,
		Attempt:     1,
		Deadline:    c.Now().Add(timeout),
	}
	if err := c.Store.InsertMove(ctx, j); err != nil {
		return Reply{}, err
	}
	c.recordPhase(ctx, Arriving)
	return receipt(j), nil
}

func receipt(j *Journal) Reply { return Reply{Phase: j.Phase, Digest: j.Digest, Code: j.Code} }

func (c *Coordinator) receive(ctx context.Context, id string, body io.Reader) (Reply, error) {
	defer c.lock(id)()
	j, err := c.Store.ReadMove(ctx, id)
	if err != nil {
		return Reply{}, err
	}
	if j.Role != Target || j.AccountID != c.Local().AccountID || j.Target.ComputerID != c.Local().ID {
		return Reply{}, refuse(Invalid)
	}
	if j.Phase == Prepared || j.Phase == Completed {
		return receipt(j), nil
	}
	if j.Phase != Arriving || c.Now().After(j.Deadline) {
		return Reply{}, refuse(Invalid)
	}
	data, err := io.ReadAll(io.LimitReader(body, j.MaxPayloadBytes+1))
	p := Payload{Data: data, Digest: j.Digest}
	if err != nil || !validPayload(p, j.MaxPayloadBytes) {
		return Reply{}, refuse(Invalid)
	}
	j.Snapshot, err = c.State.Import(ctx, &j.Transfer, p)
	if err != nil {
		return Reply{}, err
	}
	if err := c.save(ctx, j, Prepared); err != nil {
		return Reply{}, err
	}
	return receipt(j), nil
}

func (c *Coordinator) targetOperation(ctx context.Context, j *Journal, m *Message) (Reply, error) {
	switch m.Operation {
	case opInspect, Prepare:
	case opAbort:
		return c.abortArrival(ctx, j)
	case opDecide, Activate, Complete:
		if j.Phase == Superseded {
			return Reply{}, refuse(Lost)
		}
		if j.Phase == Completed {
			return receipt(j), nil
		}
		if j.Phase != Prepared && j.Phase != Activate {
			return Reply{}, refuse(Invalid)
		}
		d, err := c.Cloud.ReadAgentMove(ctx, j.ref())
		if err != nil {
			return Reply{}, err
		}
		if !decided(d) || d.ConfirmationDigest != remoteproto.AgentMoveDigest(m.Confirmation) {
			return Reply{}, refuse(Invalid)
		}
		j.Confirmation = m.Confirmation
		if err := c.activate(ctx, j, d); err != nil {
			return Reply{}, err
		}
	default:
		return Reply{}, refuse(Invalid)
	}
	return receipt(j), nil
}

func (c *Coordinator) abortArrival(ctx context.Context, j *Journal) (Reply, error) {
	if j.Phase == Canceled || j.Phase == Superseded {
		return receipt(j), nil
	}
	if j.Phase != Arriving && j.Phase != Prepared {
		return Reply{}, refuse(alreadyCommitted)
	}
	if j.Phase == Prepared {
		d, err := c.Cloud.ReadAgentMove(ctx, j.ref())
		if err != nil && !errors.Is(err, ErrMissing) {
			return Reply{}, err
		}
		if err == nil && d.State != remoteproto.AgentMoveReleased {
			return Reply{}, refuse(alreadyCommitted)
		}
	}
	if err := c.remove(ctx, j, Canceled); err != nil {
		return Reply{}, err
	}
	return receipt(j), nil
}

func (c *Coordinator) remove(ctx context.Context, j *Journal, phase string) error {
	if err := c.State.RemoveImport(ctx, &j.Transfer); err != nil {
		return err
	}
	return c.save(ctx, j, phase)
}

func (c *Coordinator) activate(ctx context.Context, j *Journal, d remoteproto.AgentMoveDecision) error {
	if d.Generation < d.OwnerGeneration || d.State == remoteproto.AgentMoveReleased {
		return c.discardClaim(ctx, j, d.OwnerGeneration)
	}
	if !decided(d) {
		return refuse(InProgress)
	}
	j.Generation = d.Generation
	if err := c.save(ctx, j, Activate); err != nil {
		return err
	}
	claim, err := c.Cloud.Change(ctx, Activate, remoteproto.AgentMoveRequest{AgentMoveRef: j.ref()})
	if Code(err) == Lost {
		current, err := c.Cloud.ReadAgentMove(ctx, j.ref())
		if err != nil {
			return err
		}
		return c.discardClaim(ctx, j, current.OwnerGeneration)
	}
	if err != nil {
		return err
	}
	if claim.State != remoteproto.AgentMoveActive || claim.Generation != j.Generation ||
		claim.OwnerGeneration != j.Generation {
		return refuse(Invalid)
	}
	if err := c.State.Activate(ctx, &j.Transfer, j.Snapshot); err != nil {
		return err
	}
	return c.save(ctx, j, Completed)
}

// The activation transaction can commit just before a crash. In that case the
// local copy is live, and removing an arriving import would leave it running.
func (c *Coordinator) discardClaim(ctx context.Context, j *Journal, owner int64) error {
	if j.Phase == Activate {
		current, err := c.Store.OwnedMove(ctx, j.InstanceID)
		if err != nil && !errors.Is(err, ErrMissing) {
			return err
		}
		if err == nil && current.MoveID == j.MoveID {
			j.Generation = owner
			return c.supersede(ctx, j)
		}
	}
	j.Code = Lost
	if err := c.remove(ctx, j, Superseded); err != nil {
		return err
	}
	return refuse(Lost)
}
