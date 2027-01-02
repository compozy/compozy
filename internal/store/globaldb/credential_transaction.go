package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type credentialTx struct {
	ctx  context.Context
	q    *sqlcgen.Queries
	now  time.Time
	exec globalSQLExecutor
}

func newCredentialWriter(ctx context.Context, exec globalSQLExecutor, now time.Time) *credentialTx {
	return &credentialTx{ctx: ctx, q: sqlcgen.New(exec), now: now, exec: exec}
}

func (g *SessionRepo) readCredentials(ctx context.Context, fn func(*sqlcgen.Queries) error) (err error) {
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, "credential read")) }()
	if err := fn(sqlcgen.New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func (g *SessionRepo) CredentialRead(
	ctx context.Context,
	clock func() time.Time,
	fn func(credential.Reader, time.Time) error,
) error {
	return g.readCredentials(ctx, func(q *sqlcgen.Queries) error {
		now := clock().UTC()
		return fn(&credentialTx{ctx: ctx, q: q, now: now}, now)
	})
}

func (g *SessionRepo) CredentialTransaction(
	ctx context.Context,
	clock func() time.Time,
	fn func(credential.Transaction, time.Time) error,
) error {
	return g.withImmediateTransaction(ctx, "credential", func(exec globalSQLExecutor) error {
		now := clock().UTC()
		return fn(newCredentialWriter(ctx, exec, now), now)
	})
}
func credentialTimestamp(t time.Time) sql.NullInt64 {
	return sql.NullInt64{Int64: t.Unix(), Valid: !t.IsZero()}
}
func credentialTime(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.Unix(v.Int64, 0).UTC()
}
func credentialFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return credential.ErrNotFound
	}
	return err
}
func credentialAffected(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return credential.ErrNotFound
	}
	return nil
}
func (t *credentialTx) Session(id string) (credential.Session, error) {
	r, err := t.q.CredentialSession(t.ctx, id)
	// An explicit daemon stop leaves the session available for an operator retry.
	reason := store.StopReason(r.StopReason.String)
	daemonStop := reason == store.StopUserCanceled && strings.TrimSpace(r.StopActor.String) == "daemon" &&
		strings.TrimSpace(r.StopDetail.String) == "daemon stopped by user"
	resting := r.State == globalDBSessionStateStopped
	return credential.Session{
		SessionID:       id,
		ProfileID:       r.ProfileID,
		WorkspaceID:     r.WorkspaceID,
		Name:            r.Name.String,
		Profile:         r.ProfileName,
		Workspace:       r.WorkspaceName,
		Agent:           r.AgentName,
		ParentSessionID: r.ParentSessionID.String,
		Pending:         r.PendingCredentialCount,
		Active:          r.State == globalDBSessionStateActive,
		Resting:         resting,
		Ended: r.ArchivedAt.Valid || (resting && !daemonStop &&
			reason != store.StopShutdown && reason != store.StopAgentCrashed),
	}, credentialFound(
		err,
	)
}
func (t *credentialTx) SourceID(profile string) (string, error) {
	r, err := t.q.CredentialSourceByProfile(t.ctx, profile)
	if errors.Is(err, sql.ErrNoRows) {
		return "", credential.ErrSourceMissing
	}
	return r.SourceID, err
}
func (t *credentialTx) Admission() (credential.Admission, error) {
	a, err := t.q.CredentialAdmissionState(t.ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return credential.Admission{State: credential.AdmissionNever}, nil
	}
	return credential.Admission{AuthorityID: a.AuthorityID, State: a.State, Generation: a.Generation}, err
}
func credentialApprover(r sqlcgen.CredentialApprovalKey) credential.Approver {
	return credential.Approver{
		Key: remoteproto.ApprovalKey{
			KeyID:        r.KeyID,
			DeviceID:     remoteproto.DeviceID(r.DeviceID),
			PublicKey:    r.PublicKey,
			CredentialID: r.CredentialID.String,
			Origin:       r.Origin,
			RPID:         r.RpID,
		},
		Kind: remoteproto.DeviceKind(
			r.DeviceKind,
		),
		Name:       r.DeviceName,
		Generation: r.Generation,
		State:      r.State,
		Subject:    r.Subject,
		CreatedAt: time.Unix(r.CreatedAt, 0).
			UTC(),
		ExpiresAt:   credentialTime(r.ExpiresAt),
		LastUsedAt:  credentialTime(r.LastUsedAt),
		ConfirmedAt: credentialTime(r.ConfirmedAt),
		ConfirmedBy: r.ConfirmedBy,
		ConfirmJTI:  r.ConfirmJti,
	}
}
func (t *credentialTx) Key(id string) (credential.Approver, error) {
	k, err := t.q.CredentialKey(t.ctx, id)
	key := credentialApprover(k)
	if key.State == credential.ApproverPending && !t.now.Before(key.ExpiresAt) {
		key.State = credential.ApproverExpired
	}
	return key, credentialFound(err)
}
func (t *credentialTx) Keys() ([]credential.Approver, error) {
	rows, err := t.q.CredentialKeys(t.ctx, credentialTimestamp(t.now))
	out := make([]credential.Approver, len(rows))
	for i, row := range rows {
		out[i] = credentialApprover(row)
	}
	return out, err
}
func (t *credentialTx) Register(k credential.Approver) error {
	if err := t.q.ExpireCredentialKeys(t.ctx, credentialTimestamp(t.now)); err != nil {
		return err
	}
	proof := "jws"
	if k.Key.CredentialID != "" {
		proof = "webauthn"
	}
	return t.q.AddCredentialKey(t.ctx, sqlcgen.AddCredentialKeyParams{
		KeyID:         k.Key.KeyID,
		DeviceID:      string(k.Key.DeviceID),
		DeviceKind:    string(k.Kind),
		DeviceName:    k.Name,
		Generation:    k.Generation,
		Proof:         proof,
		PublicKey:     k.Key.PublicKey,
		KeyThumbprint: remoteproto.CredentialDigest(k.Key.PublicKey),
		CredentialID:  sql.NullString{String: k.Key.CredentialID, Valid: k.Key.CredentialID != ""},
		RpID:          k.Key.RPID,
		Origin:        k.Key.Origin,
		Subject:       k.Subject,
		CreatedAt:     k.CreatedAt.Unix(),
		ExpiresAt:     credentialTimestamp(k.ExpiresAt),
	})
}
func (t *credentialTx) Activate(k credential.Approver, by, jti string) error {
	if by == credential.ActorOperator {
		if err := credentialAffected(t.q.CloseCredentialAdmission(t.ctx, k.Generation)); err != nil {
			return err
		}
	}
	now := credentialTimestamp(t.now)
	return credentialAffected(
		t.q.ActivateCredentialKey(
			t.ctx,
			sqlcgen.ActivateCredentialKeyParams{
				KeyID:       k.Key.KeyID,
				ConfirmedAt: now,
				ConfirmedBy: by,
				ConfirmJti:  jti,
				Now:         now,
				Generation:  k.Generation,
			},
		),
	)
}
func (t *credentialTx) RemoveKey(id string) error {
	return credentialAffected(
		t.q.RevokeCredentialKey(
			t.ctx,
			sqlcgen.RevokeCredentialKeyParams{KeyID: id, RevokedAt: credentialTimestamp(t.now)},
		),
	)
}
func (t *credentialTx) Touch(id string) error {
	return credentialAffected(
		t.q.TouchCredentialKey(
			t.ctx,
			sqlcgen.TouchCredentialKeyParams{KeyID: id, LastUsedAt: credentialTimestamp(t.now)},
		),
	)
}
func (t *credentialTx) attention(id string, delta int64) error {
	if err := credentialAffected(
		t.q.CredentialAttention(
			t.ctx,
			sqlcgen.CredentialAttentionParams{
				SessionID: id,
				Delta:     delta,
				ChangedAt: sql.NullString{String: store.FormatTimestamp(t.now), Valid: true},
			},
		),
	); err != nil {
		return err
	}
	recordCaseCredentialChange(t.ctx, t.exec, id, t.now)
	return nil
}
func (t *credentialTx) NextExpiry() (time.Time, error) {
	at, err := t.q.NextCredentialExpiry(t.ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return time.Unix(at, 0), err
}
func (t *credentialTx) RecoveryDue() (bool, error) {
	_, err := t.q.CredentialRecoveryDue(t.ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

const (
	credentialHistoryRetention = 90 * 24 * time.Hour
	// Match the maximum request lifetime even when the relay is offline.
	credentialWithdrawalRetention = 72 * time.Hour
)

func (t *credentialTx) MaintenanceDue() (bool, error) {
	_, err := t.q.CredentialMaintenanceDue(t.ctx, sqlcgen.CredentialMaintenanceDueParams{
		Cutoff: t.now.Add(-credentialHistoryRetention).Unix(), Now: t.now.Unix(),
		WithdrawalCutoff: t.now.Add(-credentialWithdrawalRetention).Unix(),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (t *credentialTx) Maintain() error {
	now := credentialTimestamp(t.now)
	return errors.Join(
		t.q.ExpireCredentialGrants(t.ctx, now),
		t.q.ExpireCredentialKeys(t.ctx, now),
		t.q.TrimCredentialHistory(t.ctx, t.now.Add(-credentialHistoryRetention).Unix()),
		t.q.TrimCredentialWithdrawals(t.ctx, t.now.Add(-credentialWithdrawalRetention).Unix()),
	)
}
func (g *SessionRepo) CredentialMoveBusy(ctx context.Context, id string) (bool, error) {
	n, err := g.readQueries.CredentialMoveBusy(ctx, id)
	return n != 0, err
}
