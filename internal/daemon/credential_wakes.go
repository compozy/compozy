package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type credentialWakeStore interface {
	DueCredentialWakes(context.Context) ([]credential.Request, error)
	CompleteCredentialWake(context.Context, string, string) error
}

type credentialWakeSessions interface {
	monitorSessionManager
	monitorWakeLedger
	ResumeIdleSessionAfterRestart(context.Context, string) error
}

type credentialWaker struct {
	db       credentialWakeStore
	engine   *credential.Engine
	sessions credentialWakeSessions
	recovery *session.CheckpointResumeFilter
}

func enableCredentialWakes(state *bootState, recovery *session.CheckpointResumeFilter) {
	db, ok := state.registry.(credentialWakeStore)
	if !ok || state.deps.Credentials == nil {
		return
	}
	sessions, ok := state.sessions.(credentialWakeSessions)
	if !ok {
		return
	}
	w := credentialWaker{db: db, engine: state.deps.Credentials, sessions: sessions, recovery: recovery}
	w.engine.EnableWakes(w.deliver)
}

func (w credentialWaker) deliver(ctx context.Context) error {
	rows, err := w.db.DueCredentialWakes(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := w.deliverOne(ctx, row); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (w credentialWaker) deliverOne(ctx context.Context, row credential.Request) error {
	sid := row.SessionID
	r, err := w.engine.Read(
		ctx,
		row.RequestID,
		credential.Caller{SessionID: sid, ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID},
	)
	if errors.Is(err, credential.ErrNotFound) {
		return nil
	}
	if err != nil || r.WakeState != credential.WakeDue {
		return err
	}
	id := credential.WakePrefix + r.RequestID + ":" + r.Status
	info, err := w.sessions.Status(ctx, sid)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return w.db.CompleteCredentialWake(ctx, r.RequestID, credential.WakeDropped)
	}
	if err != nil || info == nil {
		return err
	}
	if info.ArchivedAt != nil || info.ReplacedBySessionID != "" || info.ProfileID != r.ProfileID ||
		info.WorkspaceID != r.WorkspaceID {
		return w.db.CompleteCredentialWake(ctx, r.RequestID, credential.WakeDropped)
	}
	admitted, err := w.sessions.SyntheticWakeAdmitted(ctx, sid, id)
	if err != nil {
		return err
	}
	if admitted {
		return w.db.CompleteCredentialWake(ctx, r.RequestID, credential.WakeSent)
	}
	return w.enqueue(ctx, info, r, id)
}

func (w credentialWaker) enqueue(ctx context.Context, info *session.Info, r credential.Request, id string) error {
	sid := r.SessionID
	if info.State == session.StateStopped {
		switch info.StopReason {
		case store.StopShutdown:
			if w.recovery.ResumePending(sid) {
				return nil
			}
			// A settled turn has no interrupted prompt to replay. Reopen only its eligible binding.
			if err := w.sessions.ResumeIdleSessionAfterRestart(ctx, sid); err != nil {
				return err
			}
		case store.StopAgentCrashed:
			return nil
		default:
			return w.db.CompleteCredentialWake(ctx, r.RequestID, credential.WakeDropped)
		}
	} else if info.State != session.StateActive {
		return nil
	}
	_, err := w.sessions.EnqueueSyntheticWake(ctx, sid, session.SyntheticPromptOpts{
		MessageID: id,
		Message:   credentialWakeMessage(r),
		Priority:  1,
		Metadata: acp.PromptSyntheticMeta{
			Kind:        "credential",
			Reason:      "credential_decided",
			WakeEventID: id,
			Summary:     "Credential request result",
		},
	})
	if err != nil {
		return err
	}
	return w.db.CompleteCredentialWake(ctx, r.RequestID, credential.WakeSent)
}

func credentialWakeMessage(r credential.Request) string {
	prefix := "[COMPOZY CREDENTIAL - NOT USER INPUT]\nRequest " + r.RequestID
	switch r.Status {
	case credential.RequestApproved:
		g := r.Grant
		if g == nil || g.State != credential.GrantActive || !time.Now().Before(g.ExpiresAt) {
			return prefix + " was approved. The grant is no longer available. Check credential status."
		}
		scope := " for one use of the command."
		action := " Run the same command now with compozy__terminal_exec and the same credentials."
		if r.InputRequestID != "" {
			scope = " for one answer to the hidden prompt."
			action = " Answer the same hidden prompt with compozy__terminal_write and the same credential."
		}
		if g.Scope == credential.ScopeSession {
			scope = " for this session."
		}
		expiry := g.ExpiresAt.UTC().Format(time.RFC3339)
		return prefix + " was approved" + scope + action + " The access expires at " + expiry + "."
	case credential.RequestDenied:
		return prefix + " was denied. Do not ask again for the same use."
	case credential.RequestExpired:
		return prefix + " expired. Do not ask again for the same use."
	default:
		switch r.Reason {
		case "prompt_closed":
			return prefix + " was canceled because the hidden prompt closed (prompt_closed). Do not send input."
		case "source_reset", "source_changed", "source_disconnected":
			return prefix + " was canceled (" + r.Reason + "). Check the 1Password connection with the operator."
		default:
			return prefix + " was canceled. Do not use the credential."
		}
	}
}
