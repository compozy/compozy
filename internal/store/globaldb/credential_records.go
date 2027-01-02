package globaldb

import (
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (t *credentialTx) request(r sqlcgen.CredentialRequest) (credential.Request, error) {
	row := credential.Request{
		RequestID:      r.RequestID,
		ProfileID:      r.ProfileID,
		WorkspaceID:    r.WorkspaceID,
		SessionID:      r.SessionID,
		Status:         r.Status,
		Reason:         r.Reason,
		Subject:        r.Subject,
		SubjectDigest:  r.SubjectDigest,
		UseDigest:      r.UseDigest,
		InputRequestID: r.InputRequestID,
		CreatedAt:      time.Unix(r.CreatedAt, 0).UTC(),
		ExpiresAt: time.Unix(r.ExpiresAt, 0).
			UTC(),
		DecidedAt:   credentialTime(r.DecidedAt),
		DecidedBy:   r.DecidedBy,
		DecisionJTI: r.DecisionJti,
		WakeState:   r.WakeState,
	}
	if err := json.Unmarshal([]byte(r.FieldsJson), &row.Fields); err != nil {
		return row, err
	}
	if err := json.Unmarshal([]byte(r.OfferedSeconds), &row.OfferedSeconds); err != nil {
		return row, err
	}
	var subject struct {
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
		Agent string `json:"agent"`
	}
	if err := json.Unmarshal(r.Subject, &subject); err != nil {
		return row, err
	}
	row.Profile, row.Agent = subject.Profile.Name, subject.Agent
	s, err := t.Session(row.SessionID)
	if err == nil {
		row.ParentSessionID = s.ParentSessionID
	} else if !errors.Is(err, credential.ErrNotFound) {
		return row, err
	}
	if row.Status == credential.RequestApproved {
		g, err := t.q.CredentialGrantForRequest(t.ctx, row.RequestID)
		if err == nil {
			grant, err := t.grant(g)
			if err != nil {
				return row, err
			}
			row.Grant = &grant
		} else if !errors.Is(err, sql.ErrNoRows) {
			return row, err
		}
	}
	return row, nil
}
func (t *credentialTx) Request(id string) (credential.Request, error) {
	r, err := t.q.CredentialRequestByID(t.ctx, id)
	if err != nil {
		return credential.Request{}, credentialFound(err)
	}
	return t.request(r)
}
func (t *credentialTx) Repeat(id, digest string, agent bool) (credential.Request, error) {
	r, err := t.q.CredentialRepeat(
		t.ctx,
		sqlcgen.CredentialRepeatParams{
			SessionID: id,
			UseDigest: digest,
			Since:     credentialTimestamp(t.now.Add(-15 * time.Minute)),
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return credential.Request{}, nil
	}
	if err != nil {
		return credential.Request{}, err
	}
	if agent && r.Status == credential.RequestPending && r.WakeState == credential.WakeDropped {
		if err := t.q.SetPendingCredentialWake(t.ctx, sqlcgen.SetPendingCredentialWakeParams{
			RequestID: r.RequestID, WakeState: credential.WakeNone,
		}); err != nil {
			return credential.Request{}, err
		}
		r.WakeState = credential.WakeNone
	}
	return t.request(r)
}
func (t *credentialTx) requests(rows []sqlcgen.CredentialRequest, err error) ([]credential.Request, error) {
	if err != nil {
		return nil, err
	}
	out := make([]credential.Request, len(rows))
	for i, r := range rows {
		out[i], err = t.request(r)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (t *credentialTx) Open(profile, input string, due int64) ([]credential.Request, error) {
	return t.requests(
		t.q.OpenCredentialRequests(
			t.ctx,
			sqlcgen.OpenCredentialRequestsParams{Profile: profile, Input: input, Session: "", Due: due},
		),
	)
}
func (t *credentialTx) Insert(r credential.Request) error {
	fields, err := json.Marshal(r.Fields)
	if err != nil {
		return err
	}
	offered, err := json.Marshal(r.OfferedSeconds)
	if err != nil {
		return err
	}
	if err := t.q.AddCredentialRequest(
		t.ctx,
		sqlcgen.AddCredentialRequestParams{
			RequestID:      r.RequestID,
			ProfileID:      r.ProfileID,
			WorkspaceID:    r.WorkspaceID,
			SessionID:      r.SessionID,
			Subject:        r.Subject,
			SubjectDigest:  r.SubjectDigest,
			UseDigest:      r.UseDigest,
			InputRequestID: r.InputRequestID,
			FieldsJson:     string(fields),
			OfferedSeconds: string(offered),
			CreatedAt:      r.CreatedAt.Unix(),
			ExpiresAt:      r.ExpiresAt.Unix(),
		},
	); err != nil {
		return err
	}
	if r.WakeState == credential.WakeDropped {
		if err := t.q.SetPendingCredentialWake(t.ctx, sqlcgen.SetPendingCredentialWakeParams{
			RequestID: r.RequestID, WakeState: credential.WakeDropped,
		}); err != nil {
			return err
		}
	}
	return t.attention(r.SessionID, 1)
}
func (t *credentialTx) settle(id string, d credential.Decision) (credential.Request, error) {
	r, err := t.q.SettleCredentialRequest(
		t.ctx,
		sqlcgen.SettleCredentialRequestParams{
			ID:     id,
			Now:    credentialTimestamp(t.now),
			Wanted: d.Status,
			Reason: d.Reason,
			Actor:  d.Actor,
			Jti:    d.JTI,
		},
	)
	if err != nil {
		return credential.Request{}, credentialFound(err)
	}
	return t.request(r)
}
func (t *credentialTx) Settle(id string, d credential.Decision) (credential.Request, error) {
	r, err := t.settle(id, d)
	if err != nil {
		return r, err
	}
	return r, t.attention(r.SessionID, -1)
}

// CancelRequests records each outcome but advances session attention once per batch.
func (t *credentialTx) CancelRequests(ids []string, reason string) ([]credential.Change, error) {
	var changes []credential.Change
	counts := map[string]int64{}
	for _, id := range ids {
		r, err := t.settle(id, credential.Decision{
			Status: credential.RequestCanceled, Actor: credential.ActorSystem, Reason: reason,
		})
		if err != nil {
			return nil, err
		}
		counts[r.SessionID]++
		changes = append(changes, credential.Change{Request: &r})
	}
	for id, n := range counts {
		if err := t.attention(id, -n); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func (t *credentialTx) grant(g sqlcgen.CredentialGrant) (credential.Grant, error) {
	grant := credential.Grant{
		GrantID:      g.GrantID,
		SessionID:    g.SessionID,
		RequestID:    g.RequestID,
		Scope:        g.Scope,
		State:        g.State,
		ClaimedUseID: g.ClaimedUseID,
		UseDigest:    g.UseDigest,
		CreatedAt:    time.Unix(g.CreatedAt, 0).UTC(),
		ExpiresAt:    time.Unix(g.ExpiresAt, 0).UTC(),
	}
	if (grant.State == credential.GrantActive || grant.State == credential.GrantClaimed) &&
		!t.now.Before(grant.ExpiresAt) {
		grant.State = credential.GrantExpired
	}
	if err := json.Unmarshal([]byte(g.FieldsJson), &grant.Fields); err != nil {
		return grant, err
	}
	s, err := t.Session(g.SessionID)
	if err == nil {
		grant.Profile = s.Profile
	} else if !errors.Is(err, credential.ErrNotFound) {
		return grant, err
	}
	grant.Uses, err = t.q.CredentialUseCount(t.ctx, g.GrantID)
	return grant, err
}
func (t *credentialTx) Grant(id string) (credential.Grant, error) {
	g, err := t.q.CredentialGrantByID(t.ctx, id)
	if err != nil {
		return credential.Grant{}, credentialFound(err)
	}
	return t.grant(g)
}
func (t *credentialTx) grants(rows []sqlcgen.CredentialGrant, err error) ([]credential.Grant, error) {
	if err != nil {
		return nil, err
	}
	out := make([]credential.Grant, len(rows))
	for i, r := range rows {
		out[i], err = t.grant(r)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (t *credentialTx) Active(session, profile string) ([]credential.Grant, error) {
	return t.grants(
		t.q.ActiveCredentialGrants(
			t.ctx,
			sqlcgen.ActiveCredentialGrantsParams{Session: session, Profile: profile, Now: t.now.Unix()},
		),
	)
}
func (t *credentialTx) CreateGrant(g credential.Grant) error {
	fields, err := json.Marshal(g.Fields)
	if err != nil {
		return err
	}
	return t.q.AddCredentialGrant(
		t.ctx,
		sqlcgen.AddCredentialGrantParams{
			GrantID:    g.GrantID,
			SessionID:  g.SessionID,
			RequestID:  g.RequestID,
			Scope:      g.Scope,
			FieldsJson: string(fields),
			UseDigest:  g.UseDigest,
			CreatedAt:  g.CreatedAt.Unix(),
			ExpiresAt:  g.ExpiresAt.Unix(),
		},
	)
}
func (t *credentialTx) EndGrant(id, state, by string) error {
	return credentialAffected(
		t.q.EndCredentialGrant(
			t.ctx,
			sqlcgen.EndCredentialGrantParams{
				GrantID: id,
				State:   state,
				EndedAt: credentialTimestamp(t.now),
				EndedBy: by,
			},
		),
	)
}
func (t *credentialTx) Claim(g credential.Grant, u credential.UseRecord) error {
	if g.Scope == credential.ScopeOnce {
		if err := credentialAffected(
			t.q.ClaimCredentialGrant(
				t.ctx,
				sqlcgen.ClaimCredentialGrantParams{GrantID: g.GrantID, ClaimedUseID: u.UseID},
			),
		); err != nil {
			return err
		}
	}
	fields, err := json.Marshal(u.Fields)
	if err != nil {
		return err
	}
	return t.q.AddCredentialUse(
		t.ctx,
		sqlcgen.AddCredentialUseParams{
			UseID:       u.UseID,
			GrantID:     g.GrantID,
			SessionID:   g.SessionID,
			FieldsJson:  string(fields),
			Destination: u.Destination,
			UsedAt:      t.now.Unix(),
		},
	)
}
func (t *credentialTx) Start(id string) error {
	return credentialAffected(t.q.StartCredentialUse(t.ctx, id))
}
func (t *credentialTx) Finish(id, previous string, r credential.Receipt) error {
	row, err := t.q.FinishCredentialUse(
		t.ctx,
		sqlcgen.FinishCredentialUseParams{
			Outcome:    string(r.Outcome),
			Previous:   previous,
			TerminalID: r.TerminalID,
			UseID:      id,
			ErrorCode:  r.ErrorCode,
		},
	)
	// The process can have a durable receipt before its stdin writer fails.
	if errors.Is(err, sql.ErrNoRows) && previous == credential.UseStarting && r.Outcome == credential.Delivered &&
		r.ErrorCode == credential.StdinIncompleteCode {
		return t.q.MarkCredentialStdinIncomplete(t.ctx, id)
	}
	if err != nil {
		return credentialFound(err)
	}
	return t.q.FinishCredentialGrant(
		t.ctx,
		sqlcgen.FinishCredentialGrantParams{
			Result:       row.Result,
			Now:          t.now.Unix(),
			GrantID:      row.GrantID,
			ClaimedUseID: id,
		},
	)
}
func (t *credentialTx) Recover() error {
	rows, err := t.q.InterruptedCredentialUses(t.ctx)
	if err != nil {
		return err
	}
	for _, u := range rows {
		outcome := credential.Unknown
		if u.Result == credential.UseReading {
			outcome = credential.NotStarted
		}
		if err := t.Finish(
			u.UseID,
			u.Result,
			credential.Receipt{Outcome: outcome, ErrorCode: "interrupted"},
		); err != nil {
			return err
		}
	}
	return nil
}
func (t *credentialTx) Requests(f credential.Filter, recent bool) ([]credential.Request, error) {
	if recent {
		return t.requests(
			t.q.RecentCredentialRequests(
				t.ctx,
				sqlcgen.RecentCredentialRequestsParams{
					Profile:  f.Profile,
					Session:  f.Session,
					Children: f.Children,
					Since:    credentialTimestamp(t.now.Add(-time.Minute)),
				},
			),
		)
	}
	return t.requests(
		t.q.PageCredentialRequests(
			t.ctx,
			sqlcgen.PageCredentialRequestsParams{
				Profile:  f.Profile,
				Session:  f.Session,
				Children: f.Children,
				Filter:   f.Status,
				Stamp:    f.Stamp,
				Cursor:   f.Cursor,
				PageSize: int64(f.Limit + 1),
			},
		),
	)
}
func (t *credentialTx) Grants(f credential.Filter) ([]credential.Grant, error) {
	return t.grants(
		t.q.PageCredentialGrants(
			t.ctx,
			sqlcgen.PageCredentialGrantsParams{
				Profile:  f.Profile,
				Session:  f.Session,
				Now:      t.now.Unix(),
				Stamp:    f.Stamp,
				Cursor:   f.Cursor,
				PageSize: int64(f.Limit + 1),
			},
		),
	)
}
func (t *credentialTx) Uses(f credential.Filter) ([]credential.UseRecord, error) {
	if f.Cursor == "" {
		f.Stamp = 1<<63 - 1
	}
	rows, err := t.q.PageCredentialUses(
		t.ctx,
		sqlcgen.PageCredentialUsesParams{
			Profile:  f.Profile,
			Session:  f.Session,
			Since:    f.Since.Unix(),
			Stamp:    f.Stamp,
			Cursor:   f.Cursor,
			PageSize: int64(f.Limit + 1),
		},
	)
	if err != nil {
		return nil, err
	}
	out := make([]credential.UseRecord, len(rows))
	for i, r := range rows {
		g, err := t.q.CredentialGrantByID(t.ctx, r.GrantID)
		if err != nil {
			return nil, err
		}
		req, err := t.q.CredentialRequestByID(t.ctx, g.RequestID)
		if err != nil {
			return nil, err
		}
		out[i] = credential.UseRecord{
			UseID:       r.UseID,
			GrantID:     r.GrantID,
			SessionID:   r.SessionID,
			TerminalID:  r.TerminalID,
			Result:      r.Result,
			ErrorCode:   r.ErrorCode,
			Destination: r.Destination,
			ApprovedBy:  req.DecidedBy,
			UsedAt:      time.Unix(r.UsedAt, 0).UTC(),
		}
		if err := json.Unmarshal([]byte(r.FieldsJson), &out[i].Fields); err != nil {
			return nil, err
		}
	}
	return out, nil
}
