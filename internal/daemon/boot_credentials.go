package daemon

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remoteproto"
)

func bootCredentials(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	db, ok := state.registry.(credential.Store)
	if !ok {
		return nil
	}
	if signals, ok := db.(interface {
		SetCredentialDecisionCommitSignal(func(context.Context, credential.Change))
	}); ok && state.hookDispatcher != nil {
		signals.SetCredentialDecisionCommitSignal(func(ctx context.Context, change credential.Change) {
			publishCredentialHook(ctx, state, change)
		})
		cleanup.add(func(context.Context) error {
			signals.SetCredentialDecisionCommitSignal(nil)
			return nil
		})
	}
	remote := state.deps.Remote
	opts := credential.Options{
		Store:  db,
		Limits: func() (time.Duration, time.Duration) { return state.currentConfig().Credentials.Limits() },
		ComputerName: func() string {
			if remote != nil {
				return remote.Status().Name
			}
			return "local"
		},
		HostedName: func() string {
			if remote != nil {
				route := remote.Status().CloudRoute
				if route.Enabled && route.Hostname != nil {
					return *route.Hostname
				}
			}
			return ""
		},
		Authorized: func(_ context.Context, id remoteproto.DeviceID) bool {
			host, ok := remote.(interface {
				CredentialDeviceAllowed(remoteproto.DeviceID) bool
			})
			return ok && host.CredentialDeviceAllowed(id)
		},
		AfterCommit: func(ctx context.Context, c credential.Change) {
			publishCredentialHook(ctx, state, c)
			if c.Request != nil {
				if s, ok := state.sessions.(interface{ PublishCredentialAttention(context.Context, string) }); ok {
					s.PublishCredentialAttention(ctx, c.Request.SessionID)
				}
			}
		},
	}
	if err := configureCredentialSources(ctx, state, cleanup, &opts); err != nil {
		return err
	}
	return startCredentialEngine(ctx, state, cleanup, opts)
}
