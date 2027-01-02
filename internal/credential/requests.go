package credential

import (
	"context"
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	subjectKind = "kind"
	subjectName = "name"
)

func offered(limit time.Duration) []int64 {
	values := make([]int64, 0, 3)
	for _, n := range []int64{3600, 14400, 28800} {
		if time.Duration(n)*time.Second <= limit {
			values = append(values, n)
		}
	}
	return values
}

// OfferedSeconds preserves the original choices for history and caps pending choices at the live limit.
func (e *Engine) OfferedSeconds(r Request) []int64 {
	if r.Status != RequestPending {
		return r.OfferedSeconds
	}
	_, limit := e.opts.Limits()
	choices := make([]int64, 0, len(r.OfferedSeconds))
	for _, seconds := range r.OfferedSeconds {
		if seconds > 0 && seconds <= int64(limit/time.Second) {
			choices = append(choices, seconds)
		}
	}
	return choices
}

func destination(u Use, p Prompt) map[string]any {
	if u.Kind == UsePrompt {
		return map[string]any{
			subjectKind:        UsePrompt,
			"terminal_id":      u.Terminal,
			"input_request_id": u.Input,
			"program":          p.Program,
			"excerpt":          p.Excerpt,
		}
	}
	return map[string]any{
		subjectKind: UseCommand,
		"command":   u.Command,
		"args":      u.Args,
		"cwd":       u.Cwd,
		"env":       u.Env,
		"visible":   u.Visible,
	}
}
func subject(r Request, s Session, u Use, p Prompt, input RequestInput, computer, authority string) ([]byte, error) {
	fields := make([]map[string]any, len(r.Fields))
	for i, f := range r.Fields {
		b := u.Bindings[i]
		bind := map[string]any{"env": b.Env}
		if b.Stdin {
			bind = map[string]any{"stdin": true}
		} else if b.Prompt {
			bind = map[string]any{"prompt": true}
		}
		fields[i] = map[string]any{
			"vault_id":   f.ID.VaultID,
			"item_id":    f.ID.ItemID,
			"section_id": f.ID.SectionID,
			"field_id":   f.ID.FieldID,
			"vault":      f.Vault,
			"item":       f.Item,
			"label":      f.Label,
			subjectKind:  f.Kind,
			"bind":       bind,
		}
	}
	payload := map[string]any{
		"v":            1,
		"type":         "request",
		"authority_id": authority,
		"request_id":   r.RequestID,
		"computer":     computer,
		"profile": map[string]string{
			"id":        r.ProfileID,
			subjectName: r.Profile,
		},
		"workspace": map[string]string{"id": r.WorkspaceID, subjectName: s.Workspace},
		"session": map[string]string{
			"id":        r.SessionID,
			subjectName: s.Name,
		},
		"agent":         r.Agent,
		"fields":        fields,
		"use":           destination(u, p),
		"purpose":       input.Purpose,
		"asked_seconds": int64(input.Duration / time.Second),
		"created_at":    r.CreatedAt.Unix(),
		"expires_at":    r.ExpiresAt.Unix(),
	}
	if input.Use.savedCommand {
		payload["requested_by"] = ActorOperator
	}
	return json.Marshal(payload)
}
func existingAccess(tx Transaction, c Caller, u Use, digest string, agent bool) (Request, bool, error) {
	grants, err := tx.Active(c.SessionID, c.ProfileID)
	if err != nil {
		return Request{}, false, err
	}
	if g, _, err := selectGrant(grants, u, digest); err == nil {
		return Request{Status: RequestApproved, Grant: &g}, true, nil
	}
	prior, err := tx.Repeat(c.SessionID, digest, agent)
	if err != nil {
		return Request{}, false, err
	}
	switch prior.Status {
	case RequestPending:
		return prior, true, nil
	case RequestDenied:
		return Request{}, false, ErrRecentlyDenied.With(
			map[string]any{"retry_at": prior.DecidedAt.Add(15 * time.Minute)},
		)
	}
	return Request{}, false, nil
}

func (e *Engine) requireApprover(ctx context.Context, tx Transaction) error {
	keys, err := tx.Keys()
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.State == ApproverActive &&
			e.authorized(ctx, Actor{DeviceID: k.Key.DeviceID, LocalOperator: k.Key.DeviceID == LocalDeviceID}) {
			return nil
		}
	}
	return ErrApproverMissing
}

func requestSession(tx Transaction, c Caller, u Use, d Destination) (Session, error) {
	s, err := tx.Session(c.SessionID)
	if err != nil || !d.permits(s, c) {
		return Session{}, ErrSessionRequired
	}
	rev, err := tx.SourceID(c.ProfileID)
	if err != nil || rev != u.SourceID {
		return Session{}, ErrSourceChanged
	}
	return s, nil
}

func (e *Engine) validateApproval(
	tx Transaction,
	st remoteproto.CredentialStatement,
	r Request,
	now time.Time,
) error {
	_, limit := e.opts.Limits()
	if err := st.Validate(now, r.SubjectDigest, r.OfferedSeconds); err != nil {
		return proofError(err, now)
	}
	if st.Seconds > int64(limit/time.Second) {
		return ErrApprovalInvalid
	}
	return tx.Touch(st.KeyID)
}

func (e *Engine) Request(ctx context.Context, c Caller, in RequestInput) (Request, error) {
	if c.SessionID == "" || in.SessionID != c.SessionID {
		return Request{}, ErrSessionRequired
	}
	if strings.TrimSpace(in.Purpose) == "" || in.Duration < 0 {
		return Request{}, ErrBindingInvalid
	}
	u, fields, p, err := e.ResolveUse(ctx, c, in.Use, in.Fields)
	if err != nil {
		return Request{}, err
	}
	digest, err := u.Digest()
	if err != nil {
		return Request{}, err
	}
	if _, err = e.Sweep(ctx, false, ""); err != nil {
		return Request{}, err
	}
	var r Request
	computer := e.opts.ComputerName()
	err = e.transact(ctx, func(tx Transaction, now time.Time) error {
		s, err := requestSession(tx, c, u, in.Use)
		if err != nil {
			return err
		}
		prior, found, err := existingAccess(tx, c, u, digest, !in.Use.savedCommand)
		if err != nil || found {
			r = prior
			return err
		}
		if err := e.requireApprover(ctx, tx); err != nil {
			return err
		}
		if s.Pending >= 5 {
			return ErrRequestLimit
		}
		a, err := tx.Admission()
		if err != nil {
			return err
		}
		ttl, maxGrant := e.opts.Limits()
		r = Request{
			RequestID:       newID("crq_"),
			SessionID:       c.SessionID,
			WorkspaceID:     c.WorkspaceID,
			ProfileID:       c.ProfileID,
			Profile:         s.Profile,
			Agent:           s.Agent,
			ParentSessionID: s.ParentSessionID,
			Status:          RequestPending,
			CreatedAt:       now.Truncate(time.Second),
			ExpiresAt:       now.Add(ttl).Truncate(time.Second),
			OfferedSeconds:  offered(maxGrant),
			Fields:          fields,
			UseDigest:       digest,
			InputRequestID:  u.Input,
			Created:         true,
		}
		if in.Use.savedCommand {
			// Only a later agent request for the same use can enable a wake.
			r.WakeState = WakeDropped
		}
		r.Subject, err = subject(r, s, u, p, in, computer, a.AuthorityID)
		if err != nil {
			return err
		}
		r.SubjectDigest = remoteproto.CredentialDigest(r.Subject)
		return tx.Insert(r)
	})
	if err != nil {
		return Request{}, err
	}
	if r.Created {
		e.Publish(ctx, Change{Request: &r})
	}
	return e.checkRequestPrompt(ctx, c, u, r)
}

func (e *Engine) checkRequestPrompt(ctx context.Context, c Caller, u Use, r Request) (Request, error) {
	if u.Input != "" && r.Status == RequestPending {
		current, err := e.opts.Prompt(ctx, c, u.Terminal)
		if err != nil || current.InputRequestID != u.Input {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err := e.PromptClosed(cleanup, u.Input); err != nil {
				return Request{}, err
			}
			return e.Read(cleanup, r.RequestID, c)
		}
	}
	return r, nil
}

func (e *Engine) Approve(ctx context.Context, actor Actor, id string, p remoteproto.ApprovalProof) (Request, error) {
	return e.decide(ctx, id, actor, Caller{}, Decision{Status: RequestApproved}, &p)
}
func (e *Engine) Deny(ctx context.Context, actor Actor, id string) (Request, error) {
	by := ActorOperator
	if actor.DeviceID != LocalDeviceID {
		by += ":" + string(actor.DeviceID)
	}
	return e.decide(ctx, id, actor, Caller{}, Decision{Status: RequestDenied, Actor: by}, nil)
}
func (e *Engine) Cancel(ctx context.Context, c Caller, id string) (Request, error) {
	if c.SessionID == "" {
		return Request{}, ErrSessionRequired
	}
	decision := Decision{Status: RequestCanceled, Reason: "agent", Actor: ActorSession}
	return e.decide(ctx, id, Actor{}, c, decision, nil)
}

func (e *Engine) decide(
	ctx context.Context,
	id string,
	actor Actor,
	c Caller,
	d Decision,
	proof *remoteproto.ApprovalProof,
) (Request, error) {
	var r Request
	var changed bool
	err := e.transact(ctx, func(tx Transaction, now time.Time) error {
		if c.SessionID == "" && !e.authorized(ctx, actor) {
			return ErrOperatorOnly
		}
		var st remoteproto.CredentialStatement
		var err error
		if proof != nil {
			st, err = e.authenticate(ctx, tx, actor, "request", id, *proof, now)
			if err != nil {
				return err
			}
			d.Actor, d.JTI = "approver:"+st.KeyID, st.JTI
		}
		r, err = tx.Request(id)
		if err != nil {
			return err
		}
		if !visible(r, c) {
			return ErrNotFound
		}
		if r.Status != RequestPending {
			return replayDecision(r, d, proof)
		}
		if proof != nil && now.Before(r.ExpiresAt) {
			if err := e.validateApproval(tx, st, r, now); err != nil {
				return err
			}
		}
		r, err = tx.Settle(id, d)
		if err != nil {
			return err
		}
		changed = true
		if r.Status == RequestApproved {
			g := newGrant(r, st, now)
			if err := tx.CreateGrant(g); err != nil {
				return err
			}
			r.Grant = &g
		}
		return nil
	})
	if err != nil {
		return Request{}, err
	}
	if changed {
		e.Publish(ctx, Change{Request: &r})
		if r.Status != d.Status {
			return r, resolved(r)
		}
	}
	return r, nil
}
func replayDecision(r Request, d Decision, proof *remoteproto.ApprovalProof) error {
	if proof != nil && r.DecidedBy == d.Actor && r.DecisionJTI == d.JTI {
		return nil
	}
	return resolved(r)
}

func resolved(r Request) error {
	return ErrAlreadyResolved.With(map[string]any{"status": r.Status, "decided_by": r.DecidedBy})
}
func newGrant(r Request, st remoteproto.CredentialStatement, now time.Time) Grant {
	lifetime := time.Duration(st.Seconds) * time.Second
	if st.Scope == ScopeOnce {
		lifetime = time.Hour
	}
	return Grant{
		GrantID:   newID("cgr_"),
		RequestID: r.RequestID,
		SessionID: r.SessionID,
		Profile:   r.Profile,
		Scope:     st.Scope,
		State:     GrantActive,
		Fields:    r.Fields,
		UseDigest: r.UseDigest,
		CreatedAt: now.Truncate(time.Second),
		ExpiresAt: now.Add(lifetime).Truncate(time.Second),
	}
}
func (e *Engine) Revoke(ctx context.Context, actor Actor, id string) error {
	return e.transact(ctx, func(tx Transaction, _ time.Time) error {
		if !e.authorized(ctx, actor) {
			return ErrOperatorOnly
		}
		return tx.EndGrant(id, GrantRevoked, ActorOperator)
	})
}
