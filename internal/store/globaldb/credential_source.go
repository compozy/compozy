package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type CredentialSource struct {
	ProfileID, SourceID, TokenRef, VaultsJSON, LastErrorCode string
	ConnectedAt, CheckedAt, LastReadAt                       time.Time
}

func credentialSourceRow(r sqlcgen.CredentialSource) CredentialSource {
	return CredentialSource{
		ProfileID:     r.ProfileID,
		SourceID:      r.SourceID,
		TokenRef:      r.TokenRef,
		VaultsJSON:    r.VaultsJson,
		LastErrorCode: r.LastErrorCode,
		ConnectedAt:   time.Unix(r.ConnectedAt, 0).UTC(),
		CheckedAt:     time.Unix(r.CheckedAt, 0).UTC(),
		LastReadAt:    credentialTime(r.LastReadAt),
	}
}

func (g *GlobalDB) CredentialSource(
	ctx context.Context,
	profile string,
) (source CredentialSource, generation int64, err error) {
	err = g.readCredentials(ctx, func(q *sqlcgen.Queries) error {
		a, err := q.CredentialAdmissionState(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		generation = a.Generation
		r, err := q.CredentialSourceByProfile(ctx, profile)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		source = credentialSourceRow(r)
		return err
	})
	return
}

type CredentialSourceChange struct {
	ProfileID, ExpectedSourceID, AuthorityID string
	Generation                               int64
	Source                                   *CredentialSource
	Reset                                    bool
	// Keep accepts the IDs in a replacement. A metadata check keeps every item.
	Keep func(credential.FieldID) bool
	// WriteConnections saves or removes Vault tokens and source rows in this transaction.
	WriteConnections func(context.Context, *store.WriteTx, []CredentialSource) error
}

// ChangeCredentialSource runs the token write and its access changes under the same writer.
// Publish returned changes only after the new source client is visible.
func (g *GlobalDB) ChangeCredentialSource(ctx context.Context, in CredentialSourceChange) ([]credential.Change, error) {
	var changes []credential.Change
	err := store.ExecuteWriteOperation(
		ctx,
		g.db,
		"change credential source",
		func(ctx context.Context, exec *store.WriteTx) error {
			t := &credentialTx{ctx, sqlcgen.New(exec), g.SessionRepo.now().UTC()}
			a, err := t.checkSourceChange(in)
			if err != nil {
				return err
			}
			rows, err := t.q.CredentialSources(ctx)
			if err != nil {
				return err
			}
			var affected []CredentialSource
			for _, r := range rows {
				if in.Reset || r.ProfileID == in.ProfileID {
					affected = append(affected, credentialSourceRow(r))
				}
			}
			if err := t.updateAdmission(in, a); err != nil {
				return err
			}
			changes, err = t.endSourceAccess(in, affected)
			if err != nil {
				return err
			}
			if in.WriteConnections != nil {
				return in.WriteConnections(ctx, exec, affected)
			}
			if s := in.Source; s != nil {
				// A concurrent check can have saved a newer catalog and read time.
				if s.SourceID == in.ExpectedSourceID && s.LastErrorCode != "" {
					return t.q.RecordCredentialCheckFailure(ctx, sqlcgen.RecordCredentialCheckFailureParams{
						ProfileID: s.ProfileID, CheckedAt: s.CheckedAt.Unix(), LastErrorCode: s.LastErrorCode,
					})
				}
				return t.q.SaveCredentialSource(
					ctx,
					sqlcgen.SaveCredentialSourceParams{
						ProfileID:     s.ProfileID,
						SourceID:      s.SourceID,
						TokenRef:      s.TokenRef,
						VaultsJson:    s.VaultsJSON,
						LastErrorCode: s.LastErrorCode,
						ConnectedAt:   s.ConnectedAt.Unix(),
						CheckedAt:     s.CheckedAt.Unix(),
						LastReadAt:    credentialTimestamp(s.LastReadAt),
					},
				)
			}
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	return changes, nil
}

func (t *credentialTx) checkSourceChange(in CredentialSourceChange) (credential.Admission, error) {
	a, err := t.Admission()
	if err != nil {
		return credential.Admission{}, err
	}
	revision, err := t.SourceID(in.ProfileID)
	if err != nil && !errors.Is(err, credential.ErrSourceMissing) {
		return credential.Admission{}, err
	}
	if a.Generation != in.Generation || revision != in.ExpectedSourceID {
		return credential.Admission{}, credential.ErrSourceChanged
	}
	if in.Source != nil &&
		(in.Source.ProfileID != in.ProfileID || in.Source.SourceID == "" ||
			in.AuthorityID == "" && a.State == credential.AdmissionNever) {
		return credential.Admission{}, credential.ErrSourceChanged
	}
	if in.Reset && in.Source == nil {
		return credential.Admission{}, credential.ErrSourceMissing
	}
	return a, nil
}

func (t *credentialTx) updateAdmission(in CredentialSourceChange, a credential.Admission) error {
	if in.Source != nil && a.State == credential.AdmissionNever {
		if err := t.q.OpenCredentialAdmission(t.ctx, in.AuthorityID); err != nil {
			return err
		}
	}
	if in.Reset {
		keys, err := t.Keys()
		if err != nil {
			return err
		}
		for _, k := range keys {
			if err := t.RemoveKey(k.Key.KeyID); err != nil {
				return err
			}
		}
		if err := t.q.ResetCredentialAdmission(t.ctx); err != nil {
			return err
		}
	}
	return nil
}

func (t *credentialTx) endSourceAccess(
	in CredentialSourceChange,
	affected []CredentialSource,
) ([]credential.Change, error) {
	var changes []credential.Change
	reason := "source_changed"
	if in.Reset {
		reason = "source_reset"
	} else if in.Source == nil {
		reason = "source_disconnected"
	}
	for _, r := range affected {
		if in.WriteConnections == nil && (in.Source == nil || in.Reset) {
			if err := t.q.RemoveCredentialSource(t.ctx, r.ProfileID); err != nil {
				return nil, err
			}
		}
		if in.Reset || in.Source == nil || in.Source.SourceID != in.ExpectedSourceID {
			keep := in.Keep
			if in.Reset || in.Source == nil {
				keep = nil
			}
			batch, err := t.endAccess(r.ProfileID, "", reason, keep)
			if err != nil {
				return nil, err
			}
			changes = append(changes, batch...)
		}
	}
	return changes, nil
}

func (t *credentialTx) endAccess(
	profile, session, reason string,
	keep func(credential.FieldID) bool,
) ([]credential.Change, error) {
	retained := func(fields []credential.Field) bool {
		if keep == nil {
			return false
		}
		for _, f := range fields {
			if !keep(f.ID) {
				return false
			}
		}
		return true
	}
	rows, err := t.q.OpenCredentialRequests(
		t.ctx,
		sqlcgen.OpenCredentialRequestsParams{Profile: profile, Session: session, Input: "", Due: 0},
	)
	if err != nil {
		return nil, err
	}
	var changes []credential.Change
	counts := map[string]int64{}
	for _, row := range rows {
		r, err := t.request(row)
		if err != nil {
			return nil, err
		}
		if retained(r.Fields) {
			continue
		}
		r, err = t.settle(
			r.RequestID,
			credential.Decision{Status: credential.RequestCanceled, Actor: credential.ActorSystem, Reason: reason},
		)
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
	grants, err := t.Active(session, profile)
	if err != nil {
		return nil, err
	}
	for _, g := range grants {
		if !retained(g.Fields) {
			if err := t.EndGrant(g.GrantID, credential.GrantEnded, reason); err != nil {
				return nil, err
			}
		}
	}
	if session != "" {
		return changes, t.q.DropCredentialWakes(t.ctx, session)
	}
	return changes, nil
}
func endReplacementCredentials(ctx context.Context, q *sqlcgen.Queries, id string) error {
	t := &credentialTx{ctx, q, time.Now().UTC()}
	_, err := t.endAccess("", id, "session_ended", nil)
	return err
}
func (g *SessionRepo) DueCredentialWakes(ctx context.Context) ([]credential.Request, error) {
	t := &credentialTx{ctx, g.readQueries, g.now()}
	return t.requests(t.q.DueCredentialWakes(ctx))
}
func (g *SessionRepo) CompleteCredentialWake(ctx context.Context, id, state string) error {
	if state != credential.WakeSent && state != credential.WakeDropped {
		return credential.ErrBindingInvalid
	}
	return g.executeWriteQuery(ctx, "complete credential wake", func(ctx context.Context, q *sqlcgen.Queries) error {
		_, err := q.CompleteCredentialWake(ctx, sqlcgen.CompleteCredentialWakeParams{RequestID: id, WakeState: state})
		return err
	})
}
