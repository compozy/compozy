package credential

import (
	"context"
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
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
func destination(u Use, p Prompt) map[string]any {
	if u.Kind == "prompt" {
		return map[string]any{
			"kind":             "prompt",
			"terminal_id":      u.Terminal,
			"input_request_id": u.Input,
			"program":          p.Program,
			"excerpt":          p.Excerpt,
		}
	}
	return map[string]any{
		"kind":    "command",
		"command": u.Command,
		"args":    u.Args,
		"cwd":     u.Cwd,
		"env":     u.Env,
		"visible": u.Visible,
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
			"kind":       f.Kind,
			"bind":       bind,
		}
	}
	return json.Marshal(
		map[string]any{
			"v":            1,
			"type":         "request",
			"authority_id": authority,
			"request_id":   r.RequestID,
			"computer":     computer,
			"profile": map[string]string{
				"id":   r.ProfileID,
				"name": r.Profile,
			},
			"workspace": map[string]string{"id": r.WorkspaceID, "name": s.Workspace},
			"session": map[string]string{
				"id":   r.SessionID,
				"name": s.Name,
			},
			"agent":         r.Agent,
			"fields":        fields,
			"use":           destination(u, p),
			"purpose":       input.Purpose,
			"asked_seconds": int64(input.Duration / time.Second),
			"created_at":    r.CreatedAt.Unix(),
			"expires_at":    r.ExpiresAt.Unix(),
		},
	)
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
		s, err := tx.Session(c.SessionID)
		if err != nil || !s.Active || s.Ended || s.Caller != c {
			return ErrSessionRequired
		}
		rev, err := tx.SourceID(c.ProfileID)
		if err != nil || rev != u.SourceID {
			return ErrSourceChanged
		}
		grants, err := tx.Active(c.SessionID, c.ProfileID)
		if err != nil {
			return err
		}
		if g, _, err := selectGrant(grants, u, digest); err == nil {
			r = Request{Status: "approved", Grant: &g}
			return nil
		}
		prior, err := tx.Repeat(c.SessionID, digest)
		if err != nil {
			return err
		}
		switch prior.Status {
		case "pending":
			r = prior
			return nil
		case "denied":
			return ErrRecentlyDenied.With(map[string]any{"retry_at": prior.DecidedAt.Add(15 * time.Minute)})
		}
		keys, err := tx.Keys()
		if err != nil {
			return err
		}
		active := false
		for _, k := range keys {
			if k.State == "active" &&
				e.authorized(ctx, Actor{DeviceID: k.Key.DeviceID, LocalOperator: k.Key.DeviceID == "local"}) {
				active = true
				break
			}
		}
		if !active {
			return ErrApproverMissing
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
			Status:          "pending",
			CreatedAt:       now.Truncate(time.Second),
			ExpiresAt:       now.Add(ttl).Truncate(time.Second),
			OfferedSeconds:  offered(maxGrant),
			Fields:          fields,
			UseDigest:       digest,
			InputRequestID:  u.Input,
			Created:         true,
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
	if u.Input != "" && r.Status == "pending" {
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
	return e.decide(ctx, id, actor, Caller{}, Decision{Status: "approved"}, &p)
}
func (e *Engine) Deny(ctx context.Context, actor Actor, id string) (Request, error) {
	return e.decide(ctx, id, actor, Caller{}, Decision{Status: "denied", Actor: "operator"}, nil)
}
func (e *Engine) Cancel(ctx context.Context, c Caller, id string) (Request, error) {
	if c.SessionID == "" {
		return Request{}, ErrSessionRequired
	}
	return e.decide(ctx, id, Actor{}, c, Decision{Status: "canceled", Reason: "agent", Actor: "session"}, nil)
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
		if r.Status != "pending" {
			if proof != nil && r.DecidedBy == d.Actor && r.DecisionJTI == d.JTI {
				return nil
			}
			return resolved(r)
		}
		if proof != nil && now.Before(r.ExpiresAt) {
			_, limit := e.opts.Limits()
			if err := st.Validate(now, r.SubjectDigest, r.OfferedSeconds); err != nil {
				return proofError(err, now)
			}
			if st.Seconds > int64(limit/time.Second) {
				return ErrApprovalInvalid
			}
			if err := tx.Touch(st.KeyID); err != nil {
				return err
			}
		}
		r, err = tx.Settle(id, d)
		if err != nil {
			return err
		}
		changed = true
		if r.Status == "approved" {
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
func resolved(r Request) error {
	return ErrAlreadyResolved.With(map[string]any{"status": r.Status, "decided_by": r.DecidedBy})
}
func newGrant(r Request, st remoteproto.CredentialStatement, now time.Time) Grant {
	lifetime := time.Duration(st.Seconds) * time.Second
	if st.Scope == "once" {
		lifetime = time.Hour
	}
	return Grant{
		GrantID:   newID("cgr_"),
		RequestID: r.RequestID,
		SessionID: r.SessionID,
		Profile:   r.Profile,
		Scope:     st.Scope,
		State:     "active",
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
		return tx.EndGrant(id, "revoked", "operator")
	})
}
