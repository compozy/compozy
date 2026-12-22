package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type browserLoginBridge struct{ state *bootState }

func (s *bootState) configureLogin(cfg *browser.ServiceConfig) {
	bridge := browserLoginBridge{s}
	cfg.Login = browser.LoginConfig{Attention: bridge, ClearAttention: bridge.clear, Waker: bridge}
	if db, ok := s.registry.(extensionDBSource); ok {
		v := browserVault{db: db, state: s}
		cfg.Login.Policy = browser.VaultPolicy{Store: v}
		cfg.Login.Reader = v
		cfg.Login.RestoreValue = v.restore
		cfg.Login.ListPolicies = v.list
	}
}

type browserAttentionPublisher interface {
	PublishPendingInteractionCommits([]store.SessionAttentionCommit, func()) bool
}

func (b browserLoginBridge) publish(commit store.SessionAttentionCommit) error {
	pub, ok := b.state.sessions.(browserAttentionPublisher)
	if !ok || !pub.PublishPendingInteractionCommits([]store.SessionAttentionCommit{commit}, nil) {
		return errors.New("the session manager cannot publish the browser login request")
	}
	return nil
}

type browserLoginAttentionPublisher interface {
	PublishBrowserLoginAttention(context.Context, *session.Info, string, time.Time)
}

func (b browserLoginBridge) loginParent(ctx context.Context, a browser.Actor) (*session.Info, error) {
	directory := browserSessionDirectory(b)
	scope := browserSessionScope(a.ProfileID, a.WorkspaceID)
	home, err := directory.Home(ctx, scope, a.ID)
	if err != nil || home.ID == "" || home.ID == a.ID {
		return nil, err
	}
	parent, err := directory.read(ctx, home.ID)
	if err != nil {
		return nil, err
	}
	if browserSessionScope(parent.ProfileID, parent.WorkspaceID) != scope {
		return nil, nil
	}
	return parent, nil
}

// Only a committed request can signal its parent. A failed relay must leave
// the request available to the session that created it.
func (b browserLoginBridge) notifyLoginParent(ctx context.Context, a browser.Actor, created time.Time) {
	parent, err := b.loginParent(ctx, a)
	if err != nil {
		b.state.logger.WarnContext(
			ctx,
			"Cannot find the parent for a Browser sign-in.",
			"session_id",
			a.ID,
			"error",
			err,
		)
		return
	}
	if parent == nil {
		return
	}
	relay, ok := b.state.sessions.(browserLoginAttentionPublisher)
	if !ok {
		b.state.logger.WarnContext(ctx, "Cannot send a Browser sign-in to the parent.", "session_id", a.ID)
		return
	}
	relay.PublishBrowserLoginAttention(ctx, parent, a.ID, created)
}

func (b browserLoginBridge) NotifyLogin(ctx context.Context, a browser.Actor, r browser.LoginRequestRecord) error {
	if r.SessionID != "" {
		if a.Kind != browser.ActorAgent || a.ID != r.SessionID {
			return errors.New("the requester does not own this browser login")
		}
		attention, ok := b.state.registry.(store.SessionAttentionStore)
		if !ok {
			return errors.New("the session attention store is unavailable")
		}
		created := time.Now().UTC()
		commit, err := attention.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			SessionID:         r.SessionID,
			InteractionID:     r.ID,
			ProviderRequestID: r.ID,
			Kind:              store.PendingInteractionKindClarify,
			Title:             "Sign in to the browser",
			CreatedAt:         created,
			ExpiresAt:         &r.DeadlineAt,
			Payload: store.PendingInteractionPayload{
				Mode:        "blocking",
				Description: r.Reason,
				Resource:    "/browser/" + r.TabID,
				Action:      "browser.login",
				ToolID:      "compozy__browser_request_login",
			},
		})
		if err != nil {
			return err
		}
		if err := b.publish(commit); err != nil {
			return err
		}
		b.notifyLoginParent(ctx, a, created)
		return nil
	}

	return nil
}

func (b browserLoginBridge) clear(ctx context.Context, r browser.LoginReceipt) error {
	if r.SessionID == "" {
		return nil
	}
	attention, ok := b.state.registry.(store.SessionAttentionStore)
	if !ok {
		return errors.New("the session attention store is unavailable")
	}
	change := store.PendingInteractionTransition{
		InteractionID: r.ID,
		At:            time.Now().UTC(),
		Resolution:    r.Status,
		ResolvedBy:    browserSystemActorID,
		Status:        store.PendingInteractionStatusCanceled,
	}
	switch r.Status {
	case "completed":
		change.Status = store.PendingInteractionStatusResolved
		change.ResolvedBy = session.PendingInteractionActorOperator
	case "timed_out":
		change.Status = store.PendingInteractionStatusTimedOut
	}
	commit, err := attention.TransitionPendingInteraction(ctx, change)
	if errors.Is(err, store.ErrPendingInteractionNotFound) ||
		errors.Is(err, store.ErrPendingInteractionAlreadyResolved) {
		return nil
	}
	if err != nil {
		return err
	}
	if commit.Outcome == store.PendingInteractionOutcomeAlreadyResolved {
		return nil
	}
	return b.publish(commit)
}

func (b browserLoginBridge) loginWakeError(sid string, info *session.Info, err error) error {
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return errors.Join(browser.ErrLoginSessionEnded, err)
	}
	if !errors.Is(err, session.ErrSessionNotActive) {
		return err
	}
	// A later stop or deletion takes precedence over the boot recovery filter.
	if info != nil && (info.StopReason == "" || info.StopReason == store.StopShutdown) && b.state.browser != nil {
		recovery := b.state.browser.sessionRecovery.Load()
		if recovery == nil || recovery.ResumePending(sid) {
			return browser.ErrLoginSessionPending
		}
	}
	return errors.Join(browser.ErrLoginSessionEnded, err)
}

func (b browserLoginBridge) WakeSession(ctx context.Context, sid, id, msg string) error {
	sessions, ok := b.state.sessions.(interface {
		monitorSessionManager
		monitorWakeLedger
	})
	if !ok {
		return errors.New("the session wake queue is unavailable")
	}
	admitted, err := sessions.SyntheticWakeAdmitted(ctx, sid, id)
	if err != nil || admitted {
		return b.loginWakeError(sid, nil, err)
	}
	info, err := sessions.Status(ctx, sid)
	if err != nil {
		return b.loginWakeError(sid, info, err)
	}
	if info == nil || info.State == session.StateStopping || info.State == session.StateStopped {
		return b.loginWakeError(sid, info, session.ErrSessionNotActive)
	}
	_, err = sessions.EnqueueSyntheticWake(ctx, sid, session.SyntheticPromptOpts{
		MessageID: id,
		Message:   msg,
		Priority:  1,
		Metadata: acp.PromptSyntheticMeta{
			Kind:        "browser_login",
			Reason:      "browser_login_resolved",
			WakeEventID: id,
			Summary:     "Browser login result",
		},
	})
	return b.loginWakeError(sid, info, err)
}
