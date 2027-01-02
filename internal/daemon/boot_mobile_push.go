package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

type mobilePushStore interface {
	ListSessions(context.Context, store.SessionListQuery) ([]store.SessionInfo, error)
	RecentAttentionSessionIDs(context.Context, time.Time) ([]string, error)
	ListSessionInteractionsSince(context.Context, string, time.Time) ([]store.PendingInteraction, error)
	ListHeldApprovals(context.Context, tools.ApprovalFilter) ([]tools.ApprovalStatus, error)
}

// mobilePushReader reads the durable session state that phone notifications replay.
type mobilePushReader struct{ store mobilePushStore }

func (r mobilePushReader) RecentSessionIDs(ctx context.Context, since time.Time) ([]string, error) {
	return r.store.RecentAttentionSessionIDs(ctx, since)
}

func (r mobilePushReader) Session(ctx context.Context, id string) (store.SessionInfo, bool, error) {
	sessions, err := r.store.ListSessions(ctx, store.SessionListQuery{
		ID: id, ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveInclude, Limit: 1,
	})
	if err != nil || len(sessions) == 0 {
		return store.SessionInfo{}, false, err
	}
	return sessions[0], true, nil
}

func (r mobilePushReader) Interactions(
	ctx context.Context, sessionID string, since time.Time,
) ([]store.PendingInteraction, error) {
	return r.store.ListSessionInteractionsSince(ctx, sessionID, since)
}

// HeldAction reads the default profile only. A phone gets no finished alert of another profile.
func (r mobilePushReader) HeldAction(ctx context.Context, sessionID string) (bool, error) {
	held, err := r.store.ListHeldApprovals(
		tools.WithApprovalProfile(ctx, store.DefaultProfileID), tools.ApprovalFilter{SessionID: sessionID},
	)
	return len(held) > 0, err
}

type mobilePushCatalog interface {
	SubscribeSessionCatalogEvents(context.Context, session.CatalogScope) (<-chan session.CatalogEvent, func(), error)
}

// mobilePushPresence tells which sessions an operator has on a screen.
type mobilePushPresence interface{ SessionWatched(sessionID string) bool }

var _ mobilePushPresence = (*session.Manager)(nil)

// mobilePushChanges forwards session changes that can affect a phone notification.
// A computer without phones skips reloads. The first change after reconnection closes the stream
// so the source replays the missed window.
func mobilePushChanges(
	catalog mobilePushCatalog,
	host mobilePushTransport,
	credentials *mobilepush.CredentialSource,
) mobilepush.Changes {
	return func(ctx context.Context) (<-chan string, error) {
		events, cancel, err := catalog.SubscribeSessionCatalogEvents(ctx, session.CatalogScope{
			ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, ExcludeOperatorNotifications: true,
		})
		if err != nil {
			return nil, err
		}
		changes := make(chan string)
		go func() {
			defer close(changes)
			defer cancel()
			skipped := false
			for {
				select {
				case <-ctx.Done():
					return
				case event, open := <-events:
					if !open {
						return
					}
					if credentials != nil && !event.ActivityOnly {
						credentials.NotifySession(cmp.Or(event.SideSessionID, event.SessionID))
					}
					if event.Name != session.CatalogEventNameChanged || event.Kind != session.CatalogEventUpserted ||
						event.SessionID == "" {
						continue
					}
					if !host.HasPushPhones() {
						skipped = true
						continue
					}
					if skipped {
						return
					}
					// A progress event can trigger the reconnect replay above, but it cannot change an alert.
					if event.TurnProgress {
						continue
					}
					select {
					case changes <- event.SessionID:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
		return changes, nil
	}
}

type mobilePushTransport interface {
	mobilepush.Eligibility
	mobilepush.Relay
	HasPushPhones() bool
}

// mobilePushHost adapts the remote host to the recipient and relay contracts of the emitter.
type mobilePushHost struct{ host *remotehost.Host }

func (h mobilePushHost) HasPushPhones() bool { return h.host.HasPushPhones() }

func (h mobilePushHost) Identity() (remoteproto.ComputerID, string) { return h.host.PushIdentity() }

func (h mobilePushHost) Recipients(ctx context.Context, now time.Time) ([]mobilepush.Recipient, error) {
	admitted, err := h.host.PushRecipients(ctx, now)
	if errors.Is(err, remotehost.ErrPushRouteOff) {
		return nil, mobilepush.ErrRouteOff
	}
	if errors.Is(err, remotehost.ErrAccessUnconfirmed) {
		return nil, fmt.Errorf("%w: %w", mobilepush.ErrAccessUnconfirmed, err)
	}
	if err != nil {
		return nil, err
	}
	recipients := make([]mobilepush.Recipient, 0, len(admitted))
	for _, phone := range admitted {
		recipients = append(recipients, mobilepush.Recipient{DeviceID: phone.DeviceID, PushKey: phone.PushKey})
	}
	return recipients, nil
}

func (h mobilePushHost) Phones(ctx context.Context) (map[remoteproto.DeviceID]string, error) {
	return h.host.PushPhones(ctx)
}

func (h mobilePushHost) Send(
	ctx context.Context, request remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	result, err := h.host.RelayPush(ctx, request)
	return result, mobilePushRelayError(err)
}

func (h mobilePushHost) Outcome(ctx context.Context, eventID string) (remoteproto.PushOutcome, error) {
	outcome, err := h.host.PushOutcome(ctx, eventID)
	return outcome, mobilePushRelayError(err)
}

func mobilePushRelayError(err error) error {
	if errors.Is(err, remotehost.ErrNotLinked) {
		return mobilepush.ErrRouteOff
	}
	if failure, ok := errors.AsType[*cloudclient.Failure](err); ok {
		return &mobilepush.RelayError{Status: failure.Status, Code: failure.Code, Err: err}
	}
	return err
}

// remoteHostService adds phone notifications to the remote host operations of every surface.
type remoteHostService struct {
	*remotehost.Host
	push *mobilepush.Emitter
}

var _ core.RemoteHostService = remoteHostService{}

func (s remoteHostService) PushStatus(ctx context.Context) remoteproto.PushStatus {
	return s.push.Status(ctx)
}

func (s remoteHostService) SendTestPush(
	ctx context.Context, device remoteproto.DeviceID,
) (remoteproto.PushTestResult, error) {
	result, err := s.push.SendTest(ctx, device)
	if failure, ok := errors.AsType[*mobilepush.Error](err); ok {
		return result, &remotehost.Failure{Status: failure.Status, Code: failure.Code, Message: failure.Message}
	}
	return result, err
}

func (d *Daemon) newMobilePush(
	state *bootState,
	host mobilePushTransport,
	settings config.RemotePushConfig,
) *mobilepush.Emitter {
	options := mobilepush.Options{
		Eligibility: host, Relay: host, Config: settings, Now: d.now, Logger: state.logger,
		Observe: func(ctx context.Context, observation mobilepush.Observation) {
			d.observeMobilePush(ctx, state, observation)
		},
	}
	if db, ok := state.registry.(mobilepush.NoticeStore); ok {
		options.Notices = db
	}
	if db, ok := state.registry.(mobilepush.ReminderStore); ok {
		options.Reminders = db
		options.Timezone = state.userTimezone
	}
	if db, ok := state.registry.(mobilepush.CredentialStore); ok {
		options.Credentials = mobilepush.NewCredentialSource(db, d.now, state.logger)
	}
	if presence, ok := state.sessions.(mobilePushPresence); ok {
		options.Watched = presence.SessionWatched
	}
	reader, readable := state.registry.(mobilePushStore)
	catalog, live := state.sessions.(mobilePushCatalog)
	if readable && live {
		options.Source = mobilepush.NewStoreSource(
			mobilePushReader{store: reader}, mobilePushChanges(catalog, host, options.Credentials), d.now, state.logger,
		)
	}
	return mobilepush.NewEmitter(options)
}

func (d *Daemon) observeMobilePush(ctx context.Context, state *bootState, observation mobilepush.Observation) {
	if state.notifier == nil {
		return
	}
	payload := hookspkg.RemotePushPayload{
		Timestamp: d.now().UTC(),
		EventID:   observation.EventID, Kind: string(observation.Kind),
		ProfileID: observation.ProfileID, SessionID: observation.SessionID,
		DeviceCount: observation.DeviceCount, State: observation.State, Reason: observation.Reason,
	}
	dispatch := state.notifier.DispatchRemotePushSent
	if observation.State == mobilepush.ObservationFailed {
		dispatch = state.notifier.DispatchRemotePushFailed
	}
	if _, err := dispatch(ctx, payload); err != nil && ctx.Err() == nil {
		state.logger.WarnContext(
			ctx,
			"daemon: push hook dispatch failed",
			"event_id",
			observation.EventID,
			"error",
			err,
		)
	}
}

// startMobilePush runs after session recovery, so the replay reads settled interactions.
func startMobilePush(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	emitter := state.runtimeWorkers.push
	if emitter == nil || !emitter.HasSource() {
		return nil
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.pushWorker = worker
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, mobilePushWorkerLabel, worker) })
	finish, ok := worker.Begin()
	if !ok {
		return fmt.Errorf("daemon: start %s: %w", mobilePushWorkerLabel, context.Canceled)
	}
	go func() {
		defer finish()
		if err := emitter.Run(workerCtx); err != nil && !errors.Is(err, context.Canceled) {
			state.logger.WarnContext(workerCtx, "daemon: phone notifications stopped", "error", err)
		}
	}()
	return nil
}

const mobilePushWorkerLabel = "phone notifications"
