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

func (b browserLoginBridge) NotifyLogin(ctx context.Context, a browser.Actor, r browser.LoginRequestRecord) error {
	if r.SessionID != "" {
		if a.Kind != browser.ActorAgent || a.ID != r.SessionID {
			return errors.New("the requester does not own this browser login")
		}
		attention, ok := b.state.registry.(store.SessionAttentionStore)
		if !ok {
			return errors.New("the session attention store is unavailable")
		}
		commit, err := attention.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			SessionID:         r.SessionID,
			InteractionID:     r.ID,
			ProviderRequestID: r.ID,
			Kind:              store.PendingInteractionKindClarify,
			Title:             "Sign in to the browser",
			CreatedAt:         time.Now().UTC(),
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
		return b.publish(commit)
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
