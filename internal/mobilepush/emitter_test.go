package mobilepush_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const pushComputer remoteproto.ComputerID = "cmp_studio"

const (
	pushSession    = "sess-1"
	pushRequest    = "int-1"
	secretCommand  = "rm -rf ./build && make release"
	refusalMessage = "Compozy Cloud rejected the notification format. Check that the Cloud relay supports expires_at."
)

// durableSessions is the committed session state that survives an emitter restart.
type durableSessions struct {
	mu           sync.Mutex
	sessions     map[string]store.SessionInfo
	interactions []store.PendingInteraction
	held         map[string]bool
	changes      chan string
	hangup       chan struct{}
	failures     map[string]error
	reads        map[string]int
	onRead       func(id string, reads int)
}

func newDurableSessions() *durableSessions {
	return &durableSessions{
		sessions: map[string]store.SessionInfo{
			pushSession: {ID: pushSession, WorkspaceID: "ws-1", Name: "Fix login"},
			"sess-2":    {ID: "sess-2", WorkspaceID: "ws-1", Name: "Other work"},
		},
		held:     make(map[string]bool),
		changes:  make(chan string, 16),
		hangup:   make(chan struct{}),
		failures: make(map[string]error),
		reads:    make(map[string]int),
	}
}

// failReads makes the reads of a session fail until cause is nil. The empty ID names the session list.
func (d *durableSessions) failReads(id string, cause error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failures[id] = cause
}

func (d *durableSessions) readCount(id string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reads[id]
}

func (d *durableSessions) RecentSessionIDs(context.Context, time.Time) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.failures[""]; err != nil {
		return nil, err
	}
	return []string{pushSession, "sess-2"}, nil
}

func (d *durableSessions) Session(_ context.Context, id string) (store.SessionInfo, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads[id]++
	if d.onRead != nil {
		d.onRead(id, d.reads[id])
	}
	if err := d.failures[id]; err != nil {
		return store.SessionInfo{}, false, err
	}
	info, ok := d.sessions[id]
	return info, ok, nil
}

func (d *durableSessions) Interactions(
	_ context.Context, sessionID string, _ time.Time,
) ([]store.PendingInteraction, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(d.interactions), func(item store.PendingInteraction) bool {
		return item.SessionID != sessionID
	}), nil
}

func (d *durableSessions) HeldAction(_ context.Context, sessionID string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.held[sessionID], nil
}

// hold commits the state of an action that waits for a decision, without a live change.
func (d *durableSessions) hold(sessionID string, waits bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held[sessionID] = waits
}

// ask commits a permission request without a live change.
func (d *durableSessions) ask(sessionID, id string, at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.interactions = append(d.interactions, store.PendingInteraction{
		InteractionID: id, SessionID: sessionID, Kind: store.PendingInteractionKindPermission,
		Title: secretCommand, Status: store.PendingInteractionStatusPending, CreatedAt: at,
	})
}

func (d *durableSessions) settle(id, status string, at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for index := range d.interactions {
		if d.interactions[index].InteractionID != id {
			continue
		}
		d.interactions[index].Status = status
		if status != store.PendingInteractionStatusOrphaned {
			d.interactions[index].ResolvedAt = &at
		}
	}
}

// finish commits a settled turn that nobody has seen, without a live change.
func (d *durableSessions) finish(sessionID, profileID string, revision int64, at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	info := d.sessions[sessionID]
	info.ProfileID = profileID
	info.Attention = &store.SessionAttention{
		LastSettledRevision: revision, LastSeenRevision: revision - 1, AttentionChangedAt: &at,
	}
	d.sessions[sessionID] = info
}

func (d *durableSessions) source() mobilepush.Source {
	return mobilepush.NewStoreSource(d, func(ctx context.Context) (<-chan string, error) {
		out := make(chan string)
		go func() {
			defer close(out)
			for {
				select {
				case <-ctx.Done():
					return
				case <-d.hangup:
					return
				case id := <-d.changes:
					select {
					case out <- id:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
		return out, nil
	}, time.Now, nil)
}

type pushPhones struct {
	mu         sync.Mutex
	recipients []mobilepush.Recipient
	names      map[remoteproto.DeviceID]string
	err        error
}

func (p *pushPhones) Identity() (remoteproto.ComputerID, string) { return pushComputer, "Studio" }

func (p *pushPhones) Recipients(context.Context, time.Time) ([]mobilepush.Recipient, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.recipients), p.err
}

func (p *pushPhones) Phones(context.Context) (map[remoteproto.DeviceID]string, error) {
	return p.names, nil
}

// refuse makes the computer admit no phone for this cause. A nil cause admits them again.
func (p *pushPhones) refuse(cause error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = cause
}

type sentPush struct {
	remoteproto.PushRelayRequest
	at time.Time
}

// relayRecorder is the cloud boundary. It records every request, including the ones that fail.
type relayRecorder struct {
	mu       sync.Mutex
	sent     []sentPush
	failure  error
	outcomes []remoteproto.PushDeviceOutcome
}

func (r *relayRecorder) Send(
	_ context.Context, request remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, sentPush{PushRelayRequest: request, at: time.Now()})
	if r.failure != nil {
		return remoteproto.PushRelayResult{}, r.failure
	}
	var result remoteproto.PushRelayResult
	for _, envelope := range request.Envelopes {
		result.Results = append(result.Results, remoteproto.PushDeviceResult{
			DeviceID: envelope.DeviceID, State: remoteproto.PushStateQueued,
		})
	}
	return result, nil
}

func (r *relayRecorder) Outcome(_ context.Context, eventID string) (remoteproto.PushOutcome, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return remoteproto.PushOutcome{EventID: eventID, Results: slices.Clone(r.outcomes)}, nil
}

func (r *relayRecorder) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = err
}

func (r *relayRecorder) requests() []sentPush {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sent)
}

type pushObservations struct {
	mu    sync.Mutex
	items []mobilepush.Observation
}

func (o *pushObservations) add(_ context.Context, item mobilepush.Observation) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.items = append(o.items, item)
}

func (o *pushObservations) all() []mobilepush.Observation {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.items)
}

type pushFixture struct {
	credentials *mobilepush.CredentialSource
	reminders   mobilepush.ReminderStore
	state       *durableSessions
	phones      *pushPhones
	relay       *relayRecorder
	observed    *pushObservations
	settings    config.RemotePushConfig
	watched     func(sessionID string) bool
}

func newPushFixture() *pushFixture {
	return &pushFixture{
		state:  newDurableSessions(),
		phones: &pushPhones{recipients: []mobilepush.Recipient{{DeviceID: "dev_phone"}}},
		relay:  &relayRecorder{}, observed: &pushObservations{},
		settings: config.DefaultRemoteConfig().Push,
	}
}

func (f *pushFixture) emitter() *mobilepush.Emitter {
	return mobilepush.NewEmitter(mobilepush.Options{
		Reminders:   f.reminders,
		Source:      f.state.source(),
		Credentials: f.credentials,
		Eligibility: f.phones,
		Relay:       f.relay,
		Config:      f.settings,
		Observe:     f.observed.add,
		Now:         time.Now,
		Watched:     f.watched,
	})
}

// run starts one daemon lifetime. The returned function ends it and joins its goroutines.
func (f *pushFixture) run(t *testing.T) (*mobilepush.Emitter, func()) {
	t.Helper()
	emitter := f.emitter()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- emitter.Run(ctx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run() = %v, want context canceled", err)
		}
	})
	t.Cleanup(stop)
	synctest.Wait()
	return emitter, stop
}

// commit announces a session change the way the daemon does: with the session ID only.
func (f *pushFixture) commit(sessionID string) {
	f.state.changes <- sessionID
	synctest.Wait()
}

func wantEventID(kind, source string) string {
	sum := sha256.Sum256([]byte(string(pushComputer) + "\x00" + kind + "\x00" + source))
	return hex.EncodeToString(sum[:])
}

// Invariant: every committed transition reaches the relay under one stable event ID, and an answer withdraws
// its own alert. Owning layer: mobilepush Emitter over the durable session source.
func TestEmitterTransitions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		ttl  time.Duration
	}{
		{"Should keep the standard deadline when the relay refuses the alert", 0},
		{"Should keep a shorter deadline when the relay refuses the alert", time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				created := time.Now()
				f.state.ask(pushSession, pushRequest, created)
				deadline := created.Add(remoteproto.PushDeliveryLifetime)
				if tc.ttl != 0 {
					deadline = created.Add(tc.ttl)
					f.state.interactions[0].ExpiresAt = &deadline
				}
				f.relay.fail(&mobilepush.RelayError{Status: http.StatusBadRequest, Code: "invalid_request"})
				emitter, _ := f.run(t)
				sent := f.relay.requests()
				if len(sent) != 1 || !sent[0].ExpiresAt.Equal(deadline) {
					t.Fatalf("relay received %d calls, want one with deadline %v", len(sent), deadline)
				}
				if status := emitter.Status(t.Context()); status.Backlog != 0 || status.LastError == nil ||
					status.LastError.Code != "invalid_request" || status.LastError.Message != refusalMessage {
					t.Fatalf("status after refusal = %+v", status)
				}
			})
		})
	}
	t.Run("Should send one alert per request and one resolution for its answer", func(t *testing.T) {
		t.Parallel()
		// UT-070, UT-077.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.run(t)
			created := time.Now()
			f.state.ask(pushSession, pushRequest, created)
			time.Sleep(2 * time.Second)
			f.commit(pushSession)
			f.commit(pushSession)

			sent := f.relay.requests()
			if len(sent) != 1 {
				t.Fatalf("relay requests after two reloads = %d, want 1", len(sent))
			}
			alert := sent[0]
			if alert.Kind != "needs_you" || alert.EventID != wantEventID("needs_you", pushRequest) ||
				alert.Seq != created.UnixMilli() || alert.RequestID != pushRequest ||
				alert.SessionID != pushSession || alert.WorkspaceID != "ws-1" {
				t.Fatalf("alert = %+v", alert.PushRelayRequest)
			}

			answered := time.Now()
			f.state.settle(pushRequest, store.PendingInteractionStatusResolved, answered)
			f.commit(pushSession)
			sent = f.relay.requests()
			if len(sent) != 2 {
				t.Fatalf("relay requests after the answer = %d, want 2", len(sent))
			}
			resolved := sent[1]
			if resolved.Kind != "resolved" || resolved.EventID != wantEventID("resolved", pushRequest) ||
				resolved.Seq != answered.UnixMilli() || resolved.RequestID != alert.RequestID ||
				resolved.GroupKey != alert.GroupKey {
				t.Fatalf("resolution = %+v, want the request and group of %+v",
					resolved.PushRelayRequest, alert.PushRelayRequest)
			}
			if want := []remoteproto.PushEnvelope{{DeviceID: "dev_phone"}}; !slices.Equal(resolved.Envelopes, want) {
				t.Fatalf("resolution envelopes = %+v, want no text", resolved.Envelopes)
			}
		})
	})

	t.Run("Should preserve the sound decision for held actions after a relay failure and restart", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			q := new(scheduledRequests)
			f.settings.Enabled = true
			f.reminders = q
			emitter := f.emitter()
			open := func(id string) {
				member := store.ReminderMember{
					Kind: "approval", ProfileID: store.DefaultProfileID, SessionID: pushSession, RequestID: id,
				}
				q.rows = append(q.rows, store.RequestReminder{ReminderMember: member, DueAt: time.Now()})
			}
			open("a")
			if err := emitter.DispatchReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
			open("b")
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
			if err := emitter.DispatchReminders(t.Context()); err == nil {
				t.Fatal("missing relay error")
			}
			f.relay.fail(nil)
			if err := f.emitter().DispatchReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
			sent := f.relay.requests()
			if len(sent) != 3 || sent[0].Silent || !sent[1].Silent || !sent[2].Silent ||
				sent[0].EventID == sent[1].EventID || sent[1].EventID != sent[2].EventID {
				t.Fatalf("held actions and retries: %+v", sent)
			}
		})
	})
	t.Run("Should mute a second alert of the session inside 30 seconds only", func(t *testing.T) {
		t.Parallel()
		// UT-072.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.run(t)
			for _, step := range []struct {
				after       time.Duration
				session, id string
			}{
				{0, pushSession, "int-a"},
				{10 * time.Second, pushSession, "int-b"},
				{0, "sess-2", "int-other"},
				{31 * time.Second, pushSession, "int-c"},
			} {
				time.Sleep(step.after)
				f.state.ask(step.session, step.id, time.Now())
				f.commit(step.session)
			}
			sent := f.relay.requests()
			if len(sent) != 4 {
				t.Fatalf("relay requests = %d, want 4", len(sent))
			}
			for index, silent := range []bool{false, true, false, false} {
				if sent[index].Silent != silent {
					t.Fatalf("alert %s silent = %t, want %t", sent[index].RequestID, sent[index].Silent, silent)
				}
			}
			first, second, other, third := sent[0], sent[1], sent[2], sent[3]
			if first.GroupKey != second.GroupKey || first.GroupKey != third.GroupKey ||
				first.GroupKey == other.GroupKey {
				t.Fatalf("group keys = %q %q %q %q", first.GroupKey, second.GroupKey, other.GroupKey, third.GroupKey)
			}
			if first.Seq >= second.Seq || second.Seq >= third.Seq {
				t.Fatalf("sequences = %d %d %d, want increasing", first.Seq, second.Seq, third.Seq)
			}
		})
	})

	t.Run("Should keep the alert of a held action when its turn ends", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.run(t)
			f.state.hold(pushSession, true)
			f.state.finish(pushSession, store.DefaultProfileID, 1, time.Now())
			f.commit(pushSession)
			if sent := f.relay.requests(); len(sent) != 0 {
				t.Fatalf("requests = %+v, want no finished alert above the decision", sent)
			}

			time.Sleep(time.Second)
			f.state.hold(pushSession, false)
			f.state.finish(pushSession, store.DefaultProfileID, 2, time.Now())
			f.commit(pushSession)
			if sent := f.relay.requests(); len(sent) != 1 || sent[0].Kind != "finished" {
				t.Fatalf("requests = %+v, want the finished turn after the decision", sent)
			}
		})
	})

	t.Run("Should send only the requests of a session outside the default profile", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			settled := time.Now()
			f.state.finish(pushSession, "profile-work", 1, settled)
			f.state.finish("sess-2", store.DefaultProfileID, 1, settled)
			time.Sleep(time.Minute)
			f.run(t)
			sent := f.relay.requests()
			if len(sent) != 1 || sent[0].Kind != "finished" || sent[0].SessionID != "sess-2" {
				t.Fatalf("replayed requests = %+v, want only the finished turn of the default profile", sent)
			}

			f.state.finish(pushSession, "profile-work", 2, time.Now())
			f.commit(pushSession)
			f.state.finish("sess-2", store.DefaultProfileID, 2, time.Now())
			f.commit("sess-2")
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			sent = f.relay.requests()
			if len(sent) != 3 || sent[1].Kind != "finished" || sent[1].SessionID != "sess-2" ||
				sent[2].Kind != "needs_you" || sent[2].SessionID != pushSession {
				t.Fatalf("requests = %+v, want the live finished turn of the default profile and the request", sent)
			}
		})
	})
}

// Invariant: a send survives a cloud outage or a restart for 10 minutes and never changes its event ID.
// Owning layer: mobilepush Emitter retry queue and replay.
func TestEmitterRecovery(t *testing.T) {
	t.Parallel()

	t.Run("Should double the retry wait from 5 seconds and drop the event at 10 minutes", func(t *testing.T) {
		t.Parallel()
		// UT-073.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
			emitter, _ := f.run(t)
			start := time.Now()
			f.state.ask(pushSession, pushRequest, start)
			f.commit(pushSession)
			time.Sleep(9 * time.Minute)
			if status := emitter.Status(t.Context()); status.Backlog != 1 || status.LastError == nil ||
				status.LastError.Code != "cloud_unreachable" {
				t.Fatalf("status during the outage = %+v", status)
			}
			if reported := f.observed.all(); len(reported) != 0 {
				t.Fatalf("observations before the deadline = %+v", reported)
			}
			time.Sleep(10 * time.Minute)
			synctest.Wait()

			var offsets []time.Duration
			for _, request := range f.relay.requests() {
				offsets = append(offsets, request.at.Sub(start))
				if request.EventID != wantEventID("needs_you", pushRequest) {
					t.Fatalf("retry changed the event ID to %q", request.EventID)
				}
			}
			want := []time.Duration{
				0, 5 * time.Second, 15 * time.Second, 35 * time.Second, 75 * time.Second, 155 * time.Second,
				315 * time.Second,
			}
			if !slices.Equal(offsets, want) {
				t.Fatalf("attempts at %v, want %v", offsets, want)
			}
			if status := emitter.Status(t.Context()); status.Backlog != 0 {
				t.Fatalf("backlog after the deadline = %d, want 0", status.Backlog)
			}
			reported := f.observed.all()
			if len(reported) != 1 || reported[0].State != mobilepush.ObservationFailed ||
				reported[0].ProfileID != store.DefaultProfileID || reported[0].Reason != "cloud_unreachable" {
				t.Fatalf("observations = %+v, want one failure", reported)
			}
		})
	})

	t.Run("Should repeat the same event after a lost acknowledgement and a restart", func(t *testing.T) {
		t.Parallel()
		// UT-073. A restart orphans the request, and the operator can still answer it.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.relay.fail(&mobilepush.RelayError{Err: errors.New("connection reset")})
			_, stop := f.run(t)
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			stop()
			f.state.settle(pushRequest, store.PendingInteractionStatusOrphaned, time.Now())
			f.relay.fail(nil)
			time.Sleep(time.Minute)
			f.run(t)

			sent := f.relay.requests()
			if len(sent) != 2 || sent[0].EventID != sent[1].EventID || sent[0].Seq != sent[1].Seq {
				t.Fatalf("requests across the restart = %+v, want the same event twice", sent)
			}
		})
	})

	t.Run("Should replay only the transitions of the last 10 minutes", func(t *testing.T) {
		t.Parallel()
		// UT-073.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			now := time.Now()
			f.state.ask(pushSession, "int-old", now.Add(-11*time.Minute))
			f.state.ask(pushSession, "int-answered-long-ago", now.Add(-20*time.Minute))
			f.state.settle("int-answered-long-ago", store.PendingInteractionStatusResolved, now.Add(-15*time.Minute))
			f.state.ask(pushSession, "int-answered", now.Add(-12*time.Minute))
			f.state.settle("int-answered", store.PendingInteractionStatusResolved, now.Add(-time.Minute))
			f.run(t)

			sent := f.relay.requests()
			if len(sent) != 1 || sent[0].EventID != wantEventID("resolved", "int-answered") {
				t.Fatalf("replayed requests = %+v, want only the recent resolution", sent)
			}
		})
	})

	t.Run("Should drop a refused event without a retry", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusForbidden, Code: "computer_not_owned"})
			f.run(t)
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			time.Sleep(time.Minute)
			synctest.Wait()
			reported := f.observed.all()
			if len(f.relay.requests()) != 1 || len(reported) != 1 || reported[0].Reason != "computer_not_owned" {
				t.Fatalf("requests = %d, observations = %+v", len(f.relay.requests()), reported)
			}
		})
	})

	t.Run("Should not send an alert that was answered during an outage", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
			f.run(t)
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			time.Sleep(time.Second)
			f.state.settle(pushRequest, store.PendingInteractionStatusResolved, time.Now())
			f.relay.fail(nil)
			f.commit(pushSession)
			time.Sleep(time.Minute)
			synctest.Wait()
			sent := f.relay.requests()
			if len(sent) != 2 || sent[0].Kind != "needs_you" || sent[1].Kind != "resolved" {
				t.Fatalf("requests = %+v, want one failed alert and its resolution", sent)
			}
		})
	})

	t.Run("Should deliver an alert after a temporary read failure of its session", func(t *testing.T) {
		t.Parallel()
		// Business Rule 26.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.run(t)
			f.state.failReads(pushSession, errors.New("database is locked"))
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			f.state.ask("sess-2", "int-other", time.Now())
			f.commit("sess-2")
			if sent := f.relay.requests(); len(sent) != 1 || sent[0].RequestID != "int-other" {
				t.Fatalf("requests during the failure = %+v, want only the readable session", sent)
			}
			f.state.failReads(pushSession, nil)
			time.Sleep(time.Second)
			synctest.Wait()
			if sent := f.relay.requests(); len(sent) != 2 || sent[1].EventID != wantEventID("needs_you", pushRequest) {
				t.Fatalf("requests after the failure = %+v, want the delayed alert", sent)
			}
		})
	})

	t.Run("Should replay the window when reads fail after the change stream reopens", func(t *testing.T) {
		t.Parallel()
		// Business Rule 26.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.run(t)
			f.state.failReads("", errors.New("database is locked"))
			f.state.failReads(pushSession, errors.New("database is locked"))
			f.state.hangup <- struct{}{}
			f.state.ask(pushSession, pushRequest, time.Now())
			time.Sleep(time.Second)
			synctest.Wait()
			f.state.failReads("", nil)
			time.Sleep(time.Second)
			synctest.Wait()
			if sent := f.relay.requests(); len(sent) != 0 {
				t.Fatalf("requests during the failure = %+v", sent)
			}
			f.state.failReads(pushSession, nil)
			time.Sleep(time.Second)
			synctest.Wait()
			if sent := f.relay.requests(); len(sent) != 1 || sent[0].EventID != wantEventID("needs_you", pushRequest) {
				t.Fatalf("requests after the failure = %+v, want the missed alert", sent)
			}
		})
	})

	t.Run("Should stop the reads of an unreadable session after the replay window", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.run(t)
			f.state.failReads(pushSession, errors.New("row is corrupt"))
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			time.Sleep(mobilepush.ReplayWindow)
			synctest.Wait()
			reads := f.state.readCount(pushSession)
			time.Sleep(mobilepush.ReplayWindow)
			synctest.Wait()
			if got := f.state.readCount(pushSession); got != reads {
				t.Fatalf("reads after the window = %d, want %d", got, reads)
			}

			f.state.failReads(pushSession, nil)
			f.state.ask(pushSession, "int-later", time.Now())
			f.commit(pushSession)
			if sent := f.relay.requests(); len(sent) != 1 || sent[0].RequestID != "int-later" {
				t.Fatalf("requests after a new commit = %+v, want only the new alert", sent)
			}
		})
	})

	for _, stopped := range []struct {
		name     string
		cause    error
		cancelAt int
	}{
		{"Should stop a window replay at the first read after a cancellation", nil, 1},
		{"Should stop the due retries at the first read after a cancellation", errors.New("database is locked"), 2},
	} {
		t.Run(stopped.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				state := newDurableSessions()
				state.failReads(pushSession, stopped.cause)
				state.failReads("sess-2", stopped.cause)
				state.onRead = func(id string, reads int) {
					if id == pushSession && reads == stopped.cancelAt {
						cancel()
					}
				}
				events, err := state.source().Subscribe(ctx)
				if err != nil {
					t.Fatalf("Subscribe() error = %v", err)
				}
				state.hangup <- struct{}{}
				for event := range events {
					t.Errorf("event = %+v, want none", event)
				}
				if got := state.readCount(pushSession); got != stopped.cancelAt {
					t.Errorf("reads of the first session = %d, want %d", got, stopped.cancelAt)
				}
				if got := state.readCount("sess-2"); got != stopped.cancelAt-1 {
					t.Errorf("reads of the next session = %d, want %d", got, stopped.cancelAt-1)
				}
			})
		})
	}

	for _, closed := range []struct {
		name  string
		cause error
	}{
		{"Should hold an event in silence until the phone route opens", mobilepush.ErrRouteOff},
		{"Should hold an event in silence until the phone access is confirmed", mobilepush.ErrAccessUnconfirmed},
	} {
		t.Run(closed.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				f.phones.refuse(closed.cause)
				emitter, _ := f.run(t)
				f.state.ask(pushSession, pushRequest, time.Now())
				f.commit(pushSession)
				status := emitter.Status(t.Context())
				if len(f.relay.requests()) != 0 || status.Backlog != 0 || status.LastError != nil {
					t.Fatalf("requests = %d, status = %+v", len(f.relay.requests()), status)
				}
				f.phones.refuse(nil)
				time.Sleep(5 * time.Second)
				synctest.Wait()
				if sent := f.relay.requests(); len(sent) != 1 || sent[0].RequestID != pushRequest {
					t.Fatalf("requests after the phones came back = %+v", sent)
				}
			})
		})
	}
}

// Invariant: a request that the operator sees on a screen rings a phone only when it stays unanswered.
// Owning layer: mobilepush Emitter with the presence of the session manager.
func TestEmitterWatchedSession(t *testing.T) {
	t.Parallel()

	watchedFixture := func() (*pushFixture, *atomic.Bool) {
		f, open := newPushFixture(), &atomic.Bool{}
		open.Store(true)
		f.watched = func(sessionID string) bool { return sessionID == pushSession && open.Load() }
		return f, open
	}

	t.Run("Should send nothing for a request that the operator answers on the screen", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f, _ := watchedFixture()
			f.run(t)
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			time.Sleep(10 * time.Second)
			f.state.settle(pushRequest, store.PendingInteractionStatusResolved, time.Now())
			f.commit(pushSession)
			time.Sleep(time.Minute)
			synctest.Wait()
			if sent := f.relay.requests(); len(sent) != 0 {
				t.Fatalf("relay requests = %+v, want none", sent)
			}
		})
	})

	t.Run("Should send the alert after 30 seconds and then its resolution", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f, _ := watchedFixture()
			f.run(t)
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			time.Sleep(29 * time.Second)
			synctest.Wait()
			if sent := f.relay.requests(); len(sent) != 0 {
				t.Fatalf("relay requests before 30 seconds = %+v, want none", sent)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			f.state.settle(pushRequest, store.PendingInteractionStatusResolved, time.Now())
			f.commit(pushSession)
			sent := f.relay.requests()
			if len(sent) != 2 || sent[0].Kind != "needs_you" || sent[0].Silent || sent[1].Kind != "resolved" {
				t.Fatalf("relay requests = %+v, want an alert with sound and its resolution", sent)
			}
		})
	})

	t.Run("Should ring for the next request when no phone got the first one", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f, open := watchedFixture()
			f.run(t)
			f.state.ask(pushSession, "int-answered", time.Now())
			f.commit(pushSession)
			time.Sleep(5 * time.Second)
			f.state.settle("int-answered", store.PendingInteractionStatusResolved, time.Now())
			f.commit(pushSession)
			open.Store(false)
			f.state.ask(pushSession, pushRequest, time.Now())
			f.commit(pushSession)
			sent := f.relay.requests()
			if len(sent) != 1 || sent[0].RequestID != pushRequest || sent[0].Silent {
				t.Fatalf("relay requests = %+v, want only the second request, with sound", sent)
			}
		})
	})

	t.Run("Should send the waiting alert first when the next request finds a closed screen", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f, open := watchedFixture()
			f.run(t)
			f.state.ask(pushSession, "int-first", time.Now())
			f.commit(pushSession)
			time.Sleep(5 * time.Second)
			open.Store(false)
			f.state.ask(pushSession, "int-second", time.Now())
			f.commit(pushSession)
			sent := f.relay.requests()
			if len(sent) != 2 || sent[0].RequestID != "int-first" || sent[0].Silent ||
				sent[1].RequestID != "int-second" || !sent[1].Silent {
				t.Fatalf("relay requests = %+v, want both in order and one sound", sent)
			}
		})
	})

	t.Run("Should alert at once for a session that no screen shows", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f, _ := watchedFixture()
			f.run(t)
			f.state.ask("sess-2", pushRequest, time.Now())
			f.commit("sess-2")
			if sent := f.relay.requests(); len(sent) != 1 || sent[0].SessionID != "sess-2" {
				t.Fatalf("relay requests = %+v, want the request at once", sent)
			}
		})
	})
}

// Invariant: only a turn the operator must act on or has not seen alerts a phone.
// Owning layer: the durable session projection.
func TestSessionEvents(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	from := now.Add(-mobilepush.ReplayWindow)
	settled := store.SessionInfo{ID: pushSession, Attention: &store.SessionAttention{
		LastSettledRevision: 4, LastSeenRevision: 3, AttentionChangedAt: &now,
	}}
	request := store.PendingInteraction{
		InteractionID: pushRequest, SessionID: pushSession, Kind: store.PendingInteractionKindClarify,
		Status: store.PendingInteractionStatusPending, CreatedAt: now,
	}
	for _, tt := range []struct {
		name   string
		change func(info *store.SessionInfo, request *store.PendingInteraction)
		ask    bool
		want   []mobilepush.Kind
	}{
		{name: "Should remind once when Later returns even with an old unseen turn", change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			info.Attention.LaterReturnedAt = &now
		}, want: []mobilepush.Kind{mobilepush.KindReminder}},
		{name: "Should not replay a stale reminder", change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			old := from.Add(-time.Second)
			info.Attention.LaterReturnedAt = &old
			info.Attention.AttentionChangedAt = &old
		}},
		{name: "Should remind in the owning profile", change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			info.ProfileID = "other"
			info.Attention.LaterReturnedAt = &now
		}, want: []mobilepush.Kind{mobilepush.KindReminder}},
		{name: "Should report an unseen settled turn", want: []mobilepush.Kind{mobilepush.KindFinished}},
		{name: "Should keep a password alert above an unseen turn", change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			info.Attention.PendingCredentialCount = 1
		}},
		{name: "Should report the request and not the turn that waits for it", ask: true,
			want: []mobilepush.Kind{mobilepush.KindNeedsYou}},
		{name: "Should withdraw an acknowledged question without an answer", ask: true, change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			info.Attention.BlockerState = store.BlockerState{BlockerRevision: 2, BlockerAckRevision: 2}
		}, want: []mobilepush.Kind{mobilepush.KindResolved}},
		{name: "Should skip a seen turn", change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			info.Attention.LastSeenRevision = 4
		}},
		{name: "Should skip the turn of a subagent", change: func(info *store.SessionInfo, _ *store.PendingInteraction) {
			info.Lineage = &store.SessionLineage{ParentSessionID: "sess-parent"}
		}},
		{name: "Should skip an archived session", ask: true,
			change: func(info *store.SessionInfo, _ *store.PendingInteraction) { info.ArchivedAt = &now }},
		{name: "Should skip a question that does not block the turn", ask: true,
			change: func(_ *store.SessionInfo, request *store.PendingInteraction) {
				request.Payload.Mode = "nonblocking"
			}, want: []mobilepush.Kind{mobilepush.KindFinished}},
		{name: "Should skip the answer of a question that does not block the turn", ask: true,
			change: func(_ *store.SessionInfo, request *store.PendingInteraction) {
				request.Payload.Mode = "nonblocking"
				request.Status, request.ResolvedAt = store.PendingInteractionStatusResolved, &now
			}, want: []mobilepush.Kind{mobilepush.KindFinished}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			info, item := settled, request
			info.Attention = store.CloneSessionAttention(settled.Attention)
			if tt.change != nil {
				tt.change(&info, &item)
			}
			var interactions []store.PendingInteraction
			if tt.ask {
				interactions = append(interactions, item)
			}
			var kinds []mobilepush.Kind
			for _, event := range mobilepush.SessionEvents(&info, interactions, from) {
				kinds = append(kinds, event.Kind)
			}
			if !slices.Equal(kinds, tt.want) {
				t.Fatalf("events = %v, want %v", kinds, tt.want)
			}
		})
	}
}

const (
	credentialCard  = "crq_card"
	reminderSent    = "sent"
	reminderDropped = "canceled"
	reminderSending = "sending"
)

type credentialRows struct {
	mu        sync.Mutex
	row       store.CredentialPush
	queue     scheduledRequests
	expires   time.Time
	active    string
	second    string
	failRead  bool
	failWrite bool
	deleted   bool
	reminder  string
}

func (f *pushFixture) credentialRequest(created time.Time) *credentialRows {
	rows := &credentialRows{row: store.CredentialPush{
		RequestID:   credentialCard,
		SessionID:   pushSession,
		WorkspaceID: "ws-1",
		ProfileID:   "other",
	}, active: "dev_phone", expires: created.Add(2 * time.Hour)}
	rows.queue.open(credentialCard, created)
	for i := range rows.queue.rows {
		item := &rows.queue.rows[i]
		item.Kind = "credential"
		item.ProfileID = rows.row.ProfileID
		item.WorkspaceID = rows.row.WorkspaceID
		item.SessionName = f.state.sessions[pushSession].Name
	}
	f.settings.QuietHours = ""
	f.reminders = rows
	f.credentials = mobilepush.NewCredentialSource(rows, time.Now, nil)
	f.phones.recipients = append(
		f.phones.recipients,
		mobilepush.Recipient{DeviceID: "dev_other"},
		mobilepush.Recipient{DeviceID: "dev_unconfirmed"},
	)
	f.phones.names = map[remoteproto.DeviceID]string{
		"dev_phone":       "First",
		"dev_other":       "Other",
		"dev_unconfirmed": "Unconfirmed",
	}
	return rows
}

func (r *credentialRows) CredentialPushes(
	_ context.Context,
	_ time.Time,
) ([]store.CredentialPush, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failRead {
		return nil, errors.New("database is locked")
	}
	if r.deleted {
		return nil, nil
	}
	return []store.CredentialPush{r.row}, nil
}

func (r *credentialRows) PruneReminderHistory(context.Context, time.Time) error { return nil }

func (r *credentialRows) ReminderCandidates(
	ctx context.Context,
	w store.ReminderWindow,
) ([]store.RequestReminder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failRead {
		return nil, errors.New("database is locked")
	}
	if r.deleted || r.row.Withdrawal || !r.row.DecidedAt.IsZero() || !w.Now.Before(r.expires) {
		return nil, nil
	}
	return r.queue.ReminderCandidates(ctx, w)
}

func (r *credentialRows) ClaimReminders(
	ctx context.Context,
	id string,
	rows []store.RequestReminder,
	at time.Time,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rows[0].Step == 1 {
		r.reminder = reminderSending
	}
	return r.queue.ClaimReminders(ctx, id, rows, at)
}

func (r *credentialRows) SkipReminders(ctx context.Context, rows []store.RequestReminder) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range rows {
		if row.Step == 1 {
			r.reminder = reminderDropped
		}
	}
	return r.queue.SkipReminders(ctx, rows)
}

func (r *credentialRows) CredentialPushPhones(
	_ context.Context,
	id string,
	now time.Time,
	resolved bool,
) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == "crq_second" && r.second != "" {
		return []string{r.second}, nil
	}
	if id != r.row.RequestID {
		return nil, errors.New("unknown request")
	}
	if resolved {
		return []string{"dev_phone", "dev_other", "dev_unlinked"}, nil
	}
	if r.deleted || !now.Before(r.expires) || !r.row.DecidedAt.IsZero() || r.active == "" {
		return nil, nil
	}
	return []string{r.active}, nil
}

func (r *credentialRows) ConfirmReminder(ctx context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failWrite {
		return errors.New("commit interrupted")
	}
	for _, row := range r.queue.rows {
		if row.Step == 1 && row.EventID == id {
			r.reminder = reminderSent
		}
	}
	return r.queue.ConfirmReminder(ctx, id)
}

func (r *credentialRows) CompleteCredentialWithdrawal(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.row.RequestID == id && r.row.Withdrawal {
		r.deleted = true
	}
	return nil
}

func (r *credentialRows) state() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reminder
}

func TestRequestNotificationDelivery(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a relay refusal visible until the relay accepts a real notification", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			q := new(scheduledRequests)
			f.reminders = q
			f.settings.Enabled = true
			f.relay.fail(&mobilepush.RelayError{
				Status: http.StatusBadRequest, Code: "invalid_request", Err: errors.New(secretCommand),
			})
			q.open(pushRequest, time.Now())
			e := f.emitter()
			if err := e.DispatchReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
			problem := e.Status(t.Context()).LastError
			if problem == nil || problem.Code != "invalid_request" || problem.Message != refusalMessage ||
				problem.At.IsZero() {
				t.Fatalf("missing relay guidance: %+v", problem)
			}

			f.relay.fail(nil)
			f.relay.outcomes = []remoteproto.PushDeviceOutcome{
				{DeviceID: "dev_phone", State: remoteproto.PushStateProviderAccepted},
			}
			if result, err := e.SendTest(t.Context(), ""); err != nil || result.Accepted() != 1 {
				t.Fatalf("test push: %+v, error: %v", result, err)
			}
			if got := e.Status(t.Context()).LastError; got == nil || *got != *problem {
				t.Fatalf("test push changed the relay refusal: %+v", got)
			}
			q.open("another-request", time.Now())
			if err := e.DispatchReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
			sent := f.relay.requests()
			if len(sent) != 3 || sent[0].ExpiresAt.IsZero() || !sent[1].ExpiresAt.IsZero() ||
				sent[2].ExpiresAt.IsZero() || sent[2].RequestID != "another-request" || e.Status(t.Context()).LastError != nil {
				t.Fatalf("unexpected relay recovery: %+v", sent)
			}
		})
	})
	t.Run("Should sleep between idle reads and wake on a new request", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			q := new(scheduledRequests)
			f := newPushFixture()
			f.settings.Enabled = true
			f.reminders = q
			e, stop := f.run(t)
			defer stop()
			synctest.Wait()
			reads := q.reads
			time.Sleep(30 * time.Second)
			synctest.Wait()
			if reads == 0 || q.reads != reads {
				t.Fatalf("idle reads changed from %d to %d", reads, q.reads)
			}
			q.open(pushRequest, time.Now())
			e.NotifyReminders()
			synctest.Wait()
			if len(f.relay.requests()) != 1 {
				t.Fatal("the change did not wake the reminder queue")
			}
		})
	})
	t.Run("Should wait for the watched session before the first alert", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			q := new(scheduledRequests)
			q.open(pushRequest, time.Now())
			f := newPushFixture()
			f.reminders = q
			f.settings.Enabled = true
			f.watched = func(id string) bool { return id == pushSession }
			e := f.emitter()
			for _, wait := range []time.Duration{0, 29 * time.Second, time.Second} {
				time.Sleep(wait)
				if err := e.DispatchReminders(t.Context()); err != nil {
					t.Fatal(err)
				}
				if sent := len(
					f.relay.requests(),
				); wait == time.Second && sent != 1 ||
					wait != time.Second && sent != 0 {
					t.Fatalf("after %v: %d notifications", wait, sent)
				}
			}
		})
	})
	for _, kind := range []string{"approval", "question", "approval_resolved", "question_resolved"} {
		for _, unlinked := range []bool{true, false} {
			name := "relay refusal"
			if unlinked {
				name = "no phones"
			}
			t.Run(kind+" with "+name, func(t *testing.T) {
				t.Parallel()
				q := new(scheduledRequests)
				q.open(pushRequest, time.Now())
				q.rows[0].Kind = kind
				if kind == "approval_resolved" || kind == "question_resolved" {
					q.rows = q.rows[:1]
				}
				remaining := len(q.rows) - 1
				f := newPushFixture()
				f.settings.Enabled = true
				f.reminders = q
				want := 1
				if unlinked {
					f.phones.recipients = nil
					want = 0
				} else {
					f.relay.fail(&mobilepush.RelayError{Status: http.StatusBadRequest})
				}
				e := f.emitter()
				for range 2 {
					if err := e.DispatchReminders(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				if len(q.rows) != remaining || len(f.relay.requests()) != want {
					t.Fatalf("remaining rows: %+v, relay attempts: %d", q.rows, len(f.relay.requests()))
				}
			})
		}
	}
}

// The emitter delivers one reminder identity across restarts and withdraws both attempts by request ID.
func TestCredentialPush(t *testing.T) {
	t.Parallel()
	t.Run("Should send only the second reminder after four hours offline", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		rows := f.credentialRequest(time.Now().Add(-4 * time.Hour))
		rows.expires = time.Now().Add(time.Hour)
		emitter := f.emitter()
		for range 2 {
			if err := emitter.DispatchReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		sent := f.relay.requests()
		if len(sent) != 1 || sent[0].EventID != wantEventID("needs_you", credentialCard+"#2") ||
			len(sent[0].Envelopes) != 1 || sent[0].Envelopes[0].DeviceID != "dev_phone" || len(rows.queue.rows) != 0 {
			t.Fatalf("second reminder: %+v, remaining rows: %+v", sent, rows.queue.rows)
		}
	})
	t.Run("Should check every credential in a group before relay and retry the same event", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		rows := f.credentialRequest(time.Now().Add(-15 * time.Minute))
		second := rows.queue.rows[1]
		second.RequestID = "crq_second"
		rows.queue.rows = append(rows.queue.rows, second)
		rows.second = "dev_other"
		emitter := f.emitter()
		err := emitter.DispatchReminders(t.Context())
		if !errors.Is(err, mobilepush.ErrAccessUnconfirmed) || len(f.relay.requests()) != 0 {
			t.Fatalf("relay received a group with stale access: %v", err)
		}
		id := rows.queue.rows[0].EventID
		if id == "" || len(rows.queue.rows) != 3 || rows.queue.rows[2].EventID != id {
			t.Fatalf("missing group claim: %+v", rows.queue.rows)
		}
		rows.active = "dev_other"
		if err := emitter.DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 1 || sent[0].EventID != id || len(sent[0].Envelopes) != 1 ||
			sent[0].Envelopes[0].DeviceID != "dev_other" ||
			len(rows.queue.rows) != 1 || rows.queue.rows[0].Step != 2 {
			t.Fatalf("group delivery: %+v, remaining rows: %+v", sent, rows.queue.rows)
		}
	})
	for _, tc := range []struct {
		name                                  string
		expire, revoke, withdrawal, replayEnd bool
	}{
		{name: "read the new approval key after a temporary relay failure"},
		{name: "skip a retry after key removal", revoke: true},
		{name: "skip a retry after request expiry", expire: true},
		{name: "skip a retry after the replay window", replayEnd: true},
		{name: "withdraw an alert from linked former approvers", withdrawal: true},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				created := time.Now()
				if tc.replayEnd {
					created = created.Add(-mobilepush.ReplayWindow + time.Second)
				}
				rows := f.credentialRequest(created)
				rows.row.Withdrawal = tc.withdrawal
				if tc.expire {
					rows.expires = time.Now().Add(time.Second)
				}
				f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
				f.run(t)
				rows.mu.Lock()
				switch {
				case tc.revoke, tc.withdrawal:
					rows.active = ""
				case !tc.expire && !tc.replayEnd:
					rows.active = "dev_other"
				}
				rows.mu.Unlock()
				f.relay.fail(nil)
				time.Sleep(6 * time.Second)
				synctest.Wait()
				sent := f.relay.requests()
				if len(sent) == 0 || !sent[0].ExpiresAt.Equal(created.Add(remoteproto.PushDeliveryLifetime)) {
					t.Fatal("missing initial delivery deadline")
				}
				if tc.expire || tc.revoke || tc.replayEnd {
					if len(sent) != 1 {
						t.Fatalf("stale notification reached the relay in %d calls", len(sent))
					}
					return
				}
				if len(sent) != 2 || sent[1].EventID != sent[0].EventID || !sent[1].ExpiresAt.Equal(sent[0].ExpiresAt) {
					t.Fatalf("invalid retry identity or deadline in %d calls", len(sent))
				}
				if tc.withdrawal {
					if !sent[1].Silent || sent[1].Kind != remoteproto.PushKindResolved || len(sent[1].Envelopes) != 2 {
						t.Fatal("missing silent withdrawal for former approvers")
					}
				} else if len(sent[1].Envelopes) != 1 || sent[1].Envelopes[0].DeviceID != "dev_other" {
					t.Fatal("retry used an old approval key")
				}
			})
		})
	}
	t.Run("Should log a failed credential read and deliver other alerts during recovery", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			rows := f.credentialRequest(time.Now().Add(-15*time.Minute + time.Second))
			var warnings bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&warnings, &slog.HandlerOptions{Level: slog.LevelWarn}))
			f.credentials = mobilepush.NewCredentialSource(rows, time.Now, logger)
			f.run(t)
			rows.mu.Lock()
			rows.failRead = true
			rows.mu.Unlock()
			f.credentials.Notify()
			time.Sleep(time.Second)
			synctest.Wait()
			if warnings.Len() == 0 {
				t.Fatal("missing warning for the failed credential read")
			}
			f.state.finish("sess-2", store.DefaultProfileID, 1, time.Now())
			f.commit("sess-2")
			if sent := f.relay.requests(); len(sent) != 1 || sent[0].Kind != remoteproto.PushKindFinished {
				t.Fatalf("expected a finished notification during the failure, got %d sends", len(sent))
			}
			rows.mu.Lock()
			rows.failRead = false
			rows.mu.Unlock()
			time.Sleep(time.Second)
			synctest.Wait()
			if sent := f.relay.requests(); len(sent) != 2 || sent[1].RequestID != credentialCard ||
				rows.state() != reminderSent {
				t.Fatal("the retry did not deliver the due reminder")
			}
		})
	})
	t.Run(
		"Should bypass the watched delay only for credential requests and remind the current approver",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				f.watched = func(string) bool { return true }
				created := time.Now()
				rows := f.credentialRequest(created)
				f.state.ask(pushSession, pushRequest, created)
				f.run(t)
				f.credentials.Notify()
				synctest.Wait()
				sent := f.relay.requests()
				if len(sent) != 1 || sent[0].RequestID != credentialCard ||
					sent[0].EventID != wantEventID("needs_you", credentialCard) ||
					sent[0].Seq != created.UnixMilli() ||
					len(sent[0].Envelopes) != 1 ||
					sent[0].Envelopes[0].DeviceID != "dev_phone" {
					t.Fatalf("initial alerts = %+v", sent)
				}
				time.Sleep(15*time.Minute - time.Second)
				synctest.Wait()
				sent = f.relay.requests()
				if len(sent) != 2 || sent[1].RequestID != pushRequest || sent[1].at.Sub(created) != 30*time.Second {
					t.Fatalf("watched alerts = %+v", sent)
				}
				rows.mu.Lock()
				rows.active = "dev_other"
				rows.mu.Unlock()
				time.Sleep(time.Second)
				synctest.Wait()
				sent = f.relay.requests()
				if len(sent) != 3 || rows.state() != reminderSent {
					t.Fatalf("reminder count = %d, state = %s", len(sent)-2, rows.state())
				}
				reminder := sent[2]
				if reminder.Kind != "needs_you" || reminder.RequestID != credentialCard ||
					reminder.EventID != wantEventID("needs_you", credentialCard+"#1") ||
					reminder.GroupKey != sent[0].GroupKey ||
					reminder.Seq != time.Now().UnixMilli() ||
					!reminder.ExpiresAt.Equal(time.Now().Add(remoteproto.PushDeliveryLifetime)) ||
					len(reminder.Envelopes) != 1 ||
					reminder.Envelopes[0].DeviceID != "dev_other" {
					t.Fatalf("wrong reminder for %s", reminder.RequestID)
				}
				time.Sleep(31 * time.Minute)
				synctest.Wait()
				if len(f.relay.requests()) != 3 {
					t.Fatal("duplicate reminder")
				}
			})
		},
	)
	t.Run(
		"Should replay a reminder after a stop before the send or before its acknowledgement commits",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				rows := f.credentialRequest(time.Now().Add(-15 * time.Minute))
				f.phones.refuse(mobilepush.ErrAccessUnconfirmed)
				_, stop := f.run(t)
				stop()
				if rows.state() != reminderSending || len(f.relay.requests()) != 0 {
					t.Fatal("an unavailable route consumed a reminder")
				}
				first, err := f.credentials.Since(t.Context(), time.Now().Add(-mobilepush.ReplayWindow))
				if err != nil || len(first) != 0 {
					t.Fatalf("withdrawal source produced a duplicate alert: %+v, %v", first, err)
				}
				err = mobilepush.SendReminders(t.Context(), rows, time.Now(), pushComputer, f.settings,
					func(_ context.Context, event mobilepush.Event) error {
						first = append(first, event)
						return mobilepush.ErrAccessUnconfirmed
					})
				if !errors.Is(err, mobilepush.ErrAccessUnconfirmed) || len(first) != 1 || first[0].Attempt != 1 ||
					first[0].RequestID != credentialCard ||
					first[0].Body != "" {
					t.Fatalf("replay = %+v, %v", first, err)
				}
				f.phones.refuse(nil)
				rows.failWrite = true
				_, stop = f.run(t)
				stop()
				if rows.state() != reminderSending || len(f.relay.requests()) != 1 {
					t.Fatal("lost durable reminder before acknowledgement")
				}
				rows.failWrite = false
				time.Sleep(time.Minute)
				f.run(t)
				sent := f.relay.requests()
				if len(sent) != 2 || rows.state() != reminderSent || sent[0].EventID != sent[1].EventID ||
					sent[0].Seq != sent[1].Seq ||
					sent[1].EventID != wantEventID("needs_you", credentialCard+"#1") {
					t.Fatalf("replay = %+v", sent)
				}
			})
		},
	)
	t.Run("Should expire a queued reminder even when the next database read fails", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			created := time.Now().Add(-23*time.Hour - 15*time.Minute)
			rows := f.credentialRequest(created)
			rows.expires = created.Add(72 * time.Hour)
			f.settings.ReminderDelays = []string{"15m"}
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
			emitter, _ := f.run(t)
			rows.mu.Lock()
			rows.failRead = true
			rows.mu.Unlock()
			f.relay.fail(nil)
			time.Sleep(6 * time.Second)
			synctest.Wait()
			if len(f.relay.requests()) != 1 || emitter.Status(t.Context()).Backlog != 0 {
				t.Fatal("the queued retry outlived the original reminder window")
			}
		})
	})
	t.Run("Should renew the window without changing the reminder identity during a long outage", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			start := time.Now()
			rows := f.credentialRequest(start.Add(-15 * time.Minute))
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
			f.run(t)
			time.Sleep(11 * time.Minute)
			synctest.Wait()
			if rows.state() != reminderSending {
				t.Fatal("outage consumed the reminder")
			}
			rows.mu.Lock()
			rows.active = "dev_other"
			rows.mu.Unlock()
			f.relay.fail(nil)
			time.Sleep(time.Minute)
			synctest.Wait()
			sent := f.relay.requests()
			if len(sent) < 2 || rows.state() != reminderSent {
				t.Fatalf("reminder state = %s after %d attempts", rows.state(), len(sent))
			}
			for _, request := range sent {
				if request.EventID != wantEventID("needs_you", credentialCard+"#1") ||
					request.RequestID != credentialCard {
					t.Fatal("retry changed identity")
				}
			}
			last := sent[len(sent)-1]
			if len(last.Envelopes) != 1 || last.Envelopes[0].DeviceID != "dev_other" {
				t.Fatal("the retry used a stale approval key")
			}
			if last.Seq != start.Add(mobilepush.ReplayWindow).UnixMilli() ||
				!last.ExpiresAt.Equal(time.UnixMilli(last.Seq).Add(remoteproto.PushDeliveryLifetime)) {
				t.Fatalf("retry did not renew the window at %d", last.Seq)
			}
		})
	})
	for _, tc := range []struct {
		name             string
		failure          error
		noPhones, retire bool
	}{
		{name: "retire a withdrawal with no linked recipient", noPhones: true, retire: true},
		{name: "retire a withdrawal after a permanent refusal", failure: &mobilepush.RelayError{Status: http.StatusBadRequest}, retire: true},
		{name: "retain a withdrawal while the route is off", failure: mobilepush.ErrRouteOff},
		{name: "retain a withdrawal until access is confirmed", failure: mobilepush.ErrAccessUnconfirmed},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				rows := f.credentialRequest(time.Now())
				rows.row.Withdrawal = true
				if tc.noPhones {
					f.phones.names = nil
				}
				f.relay.fail(tc.failure)
				_, stop := f.run(t)
				stop()
				if rows.deleted != tc.retire || (len(f.relay.requests()) == 0) != tc.noPhones {
					t.Fatalf("withdrawal retired = %v, sends = %d", rows.deleted, len(f.relay.requests()))
				}
			})
		})
	}
	t.Run("Should retry a deletion after restart until the relay accepts the withdrawal", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			rows := f.credentialRequest(time.Now())
			rows.row.Withdrawal = true
			f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
			emitter, stop := f.run(t)
			// Each sweep has a new timestamp but must leave one delivery until the first retry.
			for range 2 {
				time.Sleep(time.Second)
				f.credentials.Notify()
				synctest.Wait()
			}
			if got := len(f.relay.requests()); got != 1 || emitter.Status(t.Context()).Backlog != 1 {
				t.Fatalf("duplicate withdrawal before retry: %d sends", got)
			}

			stop()
			rows.mu.Lock()
			lost := rows.deleted
			rows.mu.Unlock()
			if lost {
				t.Fatal("failed send consumed the withdrawal")
			}
			f.relay.fail(nil)
			f.credentials = mobilepush.NewCredentialSource(rows, time.Now, nil)
			f.run(t)
			rows.mu.Lock()
			accepted := rows.deleted
			rows.mu.Unlock()
			sent := f.relay.requests()
			if !accepted || len(sent) != 2 {
				t.Fatal("relay acceptance did not retire the withdrawal")
			}
			for _, r := range sent {
				if r.EventID != wantEventID("resolved", credentialCard) || !r.Silent ||
					r.Kind != remoteproto.PushKindResolved ||
					r.RequestID != credentialCard {
					t.Fatalf("withdrawal = %+v", r)
				}
			}
		})
	})
	t.Run("Should withdraw a deleted request after its reminder was sent", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			rows := f.credentialRequest(time.Now().Add(-15 * time.Minute))
			f.run(t)
			time.Sleep(mobilepush.ReplayWindow + time.Minute)
			synctest.Wait()
			if rows.state() != reminderSent || len(f.relay.requests()) != 1 {
				t.Fatal("the sent reminder must remain open")
			}
			rows.mu.Lock()
			rows.deleted = true
			rows.mu.Unlock()
			f.credentials.NotifySession(pushSession)
			synctest.Wait()
			sent := f.relay.requests()
			if len(sent) != 2 || sent[1].Kind != remoteproto.PushKindResolved || !sent[1].Silent ||
				sent[1].RequestID != credentialCard || sent[1].SessionID != pushSession ||
				sent[1].WorkspaceID != "ws-1" || len(sent[1].Envelopes) != 2 {
				t.Fatalf("withdrawal = %+v", sent)
			}
			time.Sleep(mobilepush.ReplayWindow + time.Minute)
			synctest.Wait()
			if len(f.relay.requests()) != 2 {
				t.Fatal("repeated withdrawal")
			}
		})
	})
	t.Run(
		"Should cancel the retry and withdraw silently from linked phones including a former approver",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				rows := f.credentialRequest(time.Now().Add(-15 * time.Minute))
				f.relay.fail(&mobilepush.RelayError{Status: http.StatusServiceUnavailable})
				emitter, _ := f.run(t)
				rows.mu.Lock()
				rows.active = "dev_other"
				rows.row.DecidedAt, rows.reminder = time.Now(), reminderDropped
				rows.mu.Unlock()
				f.relay.fail(nil)
				f.credentials.Notify()
				synctest.Wait()
				if got := emitter.Status(t.Context()).Backlog; got != 0 {
					t.Fatalf("pending sends = %d", got)
				}
				time.Sleep(11 * time.Minute)
				synctest.Wait()
				sent := f.relay.requests()
				want := []remoteproto.PushEnvelope{{DeviceID: "dev_phone"}, {DeviceID: "dev_other"}}
				if len(sent) != 2 || sent[1].Kind != "resolved" || !sent[1].Silent ||
					sent[1].RequestID != credentialCard ||
					!slices.Equal(sent[1].Envelopes, want) ||
					rows.state() != reminderDropped {
					t.Fatalf("withdrawal = %+v", sent)
				}
			})
		},
	)
	for _, tc := range []struct {
		name    string
		active  string
		failure error
		want    int
	}{
		{"Should complete a reminder with no recipient", "", nil, 0},
		{"Should complete a permanently refused reminder", "dev_phone", &mobilepush.RelayError{Status: http.StatusBadRequest}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				rows := f.credentialRequest(time.Now().Add(-15 * time.Minute))
				rows.active = tc.active
				f.relay.fail(tc.failure)
				f.run(t)
				time.Sleep(11 * time.Minute)
				synctest.Wait()
				if rows.state() != reminderDropped || len(f.relay.requests()) != tc.want {
					t.Fatalf("state = %s, sends = %d", rows.state(), len(f.relay.requests()))
				}
			})
		})
	}
}

func TestNoticeAlertGroup(t *testing.T) { // UT-024
	t.Run("Should keep a question audible after a notice in the same session", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
		f := newPushFixture()
		requests := &scheduledRequests{}
		f.reminders = requests
		notices := new(noticeQueue)
		notices.add("first", now)
		emitter := notices.restart(f, now)
		if err := emitter.DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		requests.open(pushRequest, now)
		if err := emitter.DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 2 || sent[0].Kind != "notice" || sent[1].Kind != "needs_you" ||
			sent[0].GroupKey == sent[1].GroupKey || sent[1].Silent {
			t.Fatal(sent)
		}
	})
}
