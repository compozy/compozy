package daemon

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/terminal"
)

func bootCredentials(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	db, ok := state.registry.(credential.Store)
	if !ok {
		return nil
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
		Prompt: state.credentialPrompt,
		AfterCommit: func(ctx context.Context, c credential.Change) {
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
	engine := credential.New(opts)
	if _, err := engine.Sweep(ctx, true, ""); err != nil {
		return err
	}
	state.deps.Credentials = engine
	if state.terminals != nil {
		state.terminals.Observe(func(ctx context.Context, event terminal.Event) {
			if event.Kind != terminal.EventKindInputProvided {
				return
			}
			id := event.DetailValue().RequestID
			if id == "" {
				return
			}
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err := engine.PromptClosed(cleanup, string(id)); err != nil {
				state.logger.ErrorContext(ctx, "credential prompt closure failed")
			}
		})
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.credentials = worker
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, "credentials", worker) })
	finish, ok := worker.Begin()
	if !ok {
		cancel()
		return context.Canceled
	}
	go func() { defer finish(); engine.Run(workerCtx) }()
	return nil
}

func (s *bootState) credentialPrompt(ctx context.Context, c credential.Caller, id string) (credential.Prompt, error) {
	if s.terminals == nil {
		return credential.Prompt{}, credential.ErrPromptMissing
	}
	rows, err := s.terminals.InputRequests(ctx, c.WorkspaceID, store.ReadScope{ProfileID: c.ProfileID}, terminal.ID(id))
	if err != nil {
		return credential.Prompt{}, err
	}
	for _, row := range rows {
		if row.Source != terminal.InputSourceDetected || row.SessionID != c.SessionID {
			continue
		}
		if !row.Redacted {
			return credential.Prompt{}, credential.ErrPromptVisible
		}
		info, err := s.terminals.Get(ctx, c.WorkspaceID, c.ProfileID, terminal.ID(id))
		if err != nil {
			return credential.Prompt{}, credential.ErrPromptMissing
		}
		program := info.Title
		if info.Foreground != nil {
			program = info.Foreground.Command
		}
		return credential.Prompt{InputRequestID: string(row.ID), Program: program, Excerpt: row.PromptExcerpt}, nil
	}
	return credential.Prompt{}, credential.ErrPromptMissing
}
