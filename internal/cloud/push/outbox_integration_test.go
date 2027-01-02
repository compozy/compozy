// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package push_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/compozy/compozy/internal/cloud/push"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	outboxAccount = "acc_push"
	otherAccount  = "acc_other"
	outboxPhone   = remoteproto.DeviceID("dev_phone")
	outboxGroup   = "group-1"
)

// pushProvider records every message and answers with result.
type pushProvider struct {
	mu         sync.Mutex
	result     push.Result
	sent       []push.Message
	beforeSend func(context.Context, push.Message)
}

func (p *pushProvider) Send(ctx context.Context, message push.Message) push.Result {
	p.mu.Lock()
	result := p.result
	p.mu.Unlock()
	if result.Code == "access_token_failed" {
		return result
	}
	if message.BeginDispatch != nil {
		if err := message.BeginDispatch(ctx); err != nil {
			return push.Result{DispatchError: err}
		}
	}
	if p.beforeSend != nil {
		p.beforeSend(ctx, message)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, message)
	return result
}

func (p *pushProvider) answer(result push.Result) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.result = result
}

func (p *pushProvider) events() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	events := make([]string, 0, len(p.sent))
	for _, message := range p.sent {
		events = append(events, message.EventID)
	}
	return events
}

// outboxFixture has one phone and one computer. No background worker runs, so each test decides when to send.
type outboxFixture struct {
	db       *remotetest.Database
	store    *store.Store
	service  *push.Service
	provider *pushProvider
	computer store.ControlComputer
	phone    outboxRegistration
	now      time.Time
	free     bool
}

func newOutboxFixture(t *testing.T) *outboxFixture {
	t.Helper()
	db := remotetest.NewDatabase(t)
	db.Migrate(t)
	cloud, err := store.Open(t.Context(), db.Config(t, "push"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cloud.Close)
	f := &outboxFixture{
		db: db, store: cloud, provider: &pushProvider{result: push.Result{Accepted: true, Code: "apns-1"}},
		now: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC),
	}
	f.service = f.newService()
	db.SeedAccount(t, outboxAccount)
	f.phone = f.newPhone(t, outboxAccount, outboxPhone)
	f.register(t, f.phone)
	db.SeedControlComputer(t, outboxAccount, "cmp_push", f.now)
	db.Exec(t, `INSERT INTO %s.tunnels (computer_id, hostname, state, created_at)
		VALUES ('cmp_push', 'push.compozy.run', 'active', $1)`, f.now)
	if f.computer, err = cloud.ControlComputer(t.Context(), "cmp_push"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *outboxFixture) newService() *push.Service {
	return push.New(f.store, push.Config{
		Now: func() time.Time { return f.now }, APNs: f.provider, FCM: f.provider,
		Entitled: func(context.Context, *store.Queries, string, time.Time) (bool, error) { return !f.free, nil },
	})
}

// outboxRegistration is one phone and the body of its registration.
type outboxRegistration struct {
	principal push.Principal
	input     remoteproto.PushRegistration
}

func (f *outboxFixture) newPhone(t *testing.T, account string, id remoteproto.DeviceID) outboxRegistration {
	t.Helper()
	device := f.db.SeedControlDevice(t, account, id, false, remotetest.NewSigner(t, "push"), f.now)
	f.db.Exec(t, "UPDATE %s.devices SET kind = 'mobile' WHERE id = $1", string(id))
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := remoteproto.NewPushKey(private.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	attestation, err := remoteproto.BuildPushAttestation(device.Key, key, id, f.now)
	if err != nil {
		t.Fatal(err)
	}
	return outboxRegistration{
		principal: push.Principal{AccountID: account, DeviceID: id, JKT: device.JKT, SessionID: "ds_" + string(id)},
		input: remoteproto.PushRegistration{
			Platform: remoteproto.PushPlatformAPNs, Environment: remoteproto.PushEnvironmentSandbox,
			Token: "token-" + string(id), PushAttestation: attestation,
		},
	}
}

func (f *outboxFixture) register(t *testing.T, phone outboxRegistration) {
	t.Helper()
	if err := f.service.Register(t.Context(), phone.principal, phone.input); err != nil {
		t.Fatalf("Register(%s) = %v", phone.principal.DeviceID, err)
	}
}

// removeScopes takes every scope of the phone on the relaying computer away.
func (f *outboxFixture) removeScopes(t *testing.T) {
	t.Helper()
	if _, err := f.store.SetControlDeviceScopes(t.Context(), outboxPhone, f.computer.ID, nil); err != nil {
		t.Fatal(err)
	}
}

func (f *outboxFixture) turnRemoteAccessOff(t *testing.T) {
	t.Helper()
	f.db.Exec(t, "UPDATE %s.computers SET remote_enabled = false WHERE id = $1", string(f.computer.ID))
}

func (f *outboxFixture) limitComputer(t *testing.T) {
	t.Helper()
	f.db.Exec(t, "UPDATE %s.computers SET plan_limited = true WHERE id = $1", string(f.computer.ID))
}

// turnHostedRouteOff leaves the tunnel row that the hosted route setting leaves in the cloud.
func (f *outboxFixture) turnHostedRouteOff(t *testing.T) {
	t.Helper()
	f.db.Exec(t, "UPDATE %s.tunnels SET state = 'deleted' WHERE computer_id = $1", string(f.computer.ID))
}

func (f *outboxFixture) epoch(t *testing.T, account string) int {
	t.Helper()
	return f.count(t, "SELECT security_epoch FROM %s.accounts WHERE id = $1", account)
}

// notification builds an event whose ID, request, and order come from name and seq.
func notification(kind, name string, seq int64) remoteproto.PushRelayRequest {
	envelope := remoteproto.PushEnvelope{DeviceID: outboxPhone, Fallback: remoteproto.PushFallbackNamed}
	if kind == remoteproto.PushKindResolved {
		envelope.Fallback = ""
	}
	return remoteproto.PushRelayRequest{
		EventID: kind + "-" + name, Kind: kind, SessionID: "ses_1", WorkspaceID: "wks_1", RequestID: "request-" + name,
		GroupKey: outboxGroup, Seq: seq, Envelopes: []remoteproto.PushEnvelope{envelope},
	}
}

func (f *outboxFixture) relay(t *testing.T, input remoteproto.PushRelayRequest, state, reason string) {
	t.Helper()
	result, err := f.service.Relay(t.Context(), f.computer, input)
	if err != nil {
		t.Fatalf("Relay(%s) = %v", input.EventID, err)
	}
	want := []remoteproto.PushDeviceResult{{DeviceID: outboxPhone, State: state, Reason: reason}}
	if !slices.Equal(result.Results, want) {
		t.Fatalf("Relay(%s) = %+v, want %+v", input.EventID, result.Results, want)
	}
}

func (f *outboxFixture) deliver(t *testing.T) {
	t.Helper()
	if _, err := f.service.DeliverDue(t.Context()); err != nil {
		t.Fatalf("DeliverDue() = %v", err)
	}
}

func (f *outboxFixture) expectOutcome(t *testing.T, eventID, state, reason string) {
	t.Helper()
	outcome, err := f.service.Outcome(t.Context(), f.computer, eventID)
	if err != nil {
		t.Fatal(err)
	}
	if len(outcome.Results) != 1 || outcome.Results[0].State != state || outcome.Results[0].Reason != reason {
		t.Fatalf("Outcome(%s) = %+v, want one %s %q", eventID, outcome.Results, state, reason)
	}
}

func (f *outboxFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := f.db.Pool.QueryRow(t.Context(), fmt.Sprintf(query, f.db.Schema), args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func (f *outboxFixture) expectSent(t *testing.T, want ...string) {
	t.Helper()
	if got := f.provider.events(); !slices.Equal(got, want) {
		t.Fatalf("sent events = %v, want %v", got, want)
	}
}

// Business Rule 33: the outbox sends each event once, and never an alert that is already obsolete.
func TestPushOutbox(t *testing.T) {
	t.Parallel()
	const (
		needsYou = remoteproto.PushKindNeedsYou
		resolved = remoteproto.PushKindResolved
		queued   = remoteproto.PushStateQueued
		accepted = remoteproto.PushStateProviderAccepted
		dropped  = remoteproto.PushStateDropped
	)

	t.Run(
		"Should store one row per event and phone and return its final state on a repeat [IT-028]",
		func(t *testing.T) {
			t.Parallel()
			f := newOutboxFixture(t)
			alert := notification(needsYou, "a", 1)
			f.relay(t, alert, queued, "")
			f.relay(t, alert, queued, "")
			if rows := f.count(t, "SELECT count(*) FROM %s.push_outbox"); rows != 1 {
				t.Fatalf("outbox rows = %d, want 1", rows)
			}
			f.deliver(t)
			f.relay(t, alert, accepted, "")
			f.deliver(t)
			f.expectSent(t, alert.EventID)
			if kept := f.count(t, "SELECT count(*) FROM %s.push_outbox WHERE payload IS NOT NULL"); kept != 0 {
				t.Fatalf("%d finished rows still hold a payload", kept)
			}
		},
	)

	t.Run("Should deliver two credential alerts for one card and deduplicate a renewed reminder", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		alert := notification(needsYou, "original", f.now.UnixMilli())
		alert.RequestID = "crq_card"
		f.relay(t, alert, queued, "")
		f.deliver(t)
		f.now = f.now.Add(30 * time.Minute)
		reminder := notification(needsYou, "reminder", f.now.UnixMilli())
		reminder.RequestID = alert.RequestID
		f.relay(t, reminder, queued, "")
		f.deliver(t)
		f.now = f.now.Add(11 * time.Minute)
		reminder.Seq = f.now.UnixMilli()
		f.relay(t, reminder, accepted, "")
		f.deliver(t)
		f.expectSent(t, alert.EventID, reminder.EventID)
		for _, message := range f.provider.sent {
			if message.RequestID != alert.RequestID || message.Kind != needsYou {
				t.Fatalf("wrong card for %s", message.EventID)
			}
		}
		answer := notification(resolved, "resolution", f.now.UnixMilli())
		answer.RequestID, answer.Silent = alert.RequestID, true
		f.relay(t, answer, queued, "")
		f.deliver(t)
		f.expectSent(t, alert.EventID, reminder.EventID, answer.EventID)
		late := reminder
		late.EventID = "late"
		f.relay(t, late, dropped, remoteproto.PushReasonResolved)
	})

	t.Run("Should route a reminder without a request and replace an older alert", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		alert := notification(needsYou, "a", 1)
		reminder := notification(remoteproto.PushKindReminder, "b", 2)
		reminder.RequestID = ""
		f.relay(t, alert, queued, "")
		f.relay(t, reminder, queued, "")
		f.deliver(t)
		f.expectSent(t, reminder.EventID)
		f.expectOutcome(t, alert.EventID, dropped, remoteproto.PushReasonSuperseded)
		f.db.Exec(t, "UPDATE %s.push_registrations SET needs_you = false")
		reminder.EventID = "next-reminder"
		f.relay(t, reminder, dropped, remoteproto.PushReasonKindDisabled)
	})

	for _, tc := range []struct {
		name           string
		kind           string
		lifetime, want time.Duration
	}{
		{"old computer", needsYou, 0, push.OutboxLifetime},
		{"permission", needsYou, 5 * time.Minute, 5 * time.Minute},
		{"long request", needsYou, 48 * time.Hour, 24 * time.Hour},
		{"answer", resolved, 2 * time.Hour, 2 * time.Hour},
	} {
		t.Run("Should bound provider delivery for "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newOutboxFixture(t)
			alert := notification(tc.kind, "a", 1)
			if tc.lifetime != 0 {
				alert.ExpiresAt = f.now.Add(tc.lifetime)
			}
			f.relay(t, alert, queued, "")
			f.deliver(t)
			f.expectSent(t, alert.EventID)
			if got := f.provider.sent[0].ExpiresAt; !got.Equal(f.now.Add(tc.want)) {
				t.Fatalf("deadline = %s, want now + %s", got, tc.want)
			}
		})
	}

	t.Run("Should drop the alert when the request expired before delivery", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		alert := notification(needsYou, "a", 1)
		alert.ExpiresAt = f.now.Add(time.Minute)
		f.relay(t, alert, queued, "")
		f.now = alert.ExpiresAt
		f.deliver(t)
		f.expectSent(t)
		f.expectOutcome(t, alert.EventID, dropped, remoteproto.PushReasonExpired)
	})

	t.Run("Should replace a queued alert with a newer one of the same group [IT-028]", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		older, newer := notification(needsYou, "a", 1), notification(needsYou, "b", 2)
		f.relay(t, older, queued, "")
		f.relay(t, newer, queued, "")
		f.expectOutcome(t, older.EventID, dropped, remoteproto.PushReasonSuperseded)
		f.deliver(t)
		f.expectSent(t, newer.EventID)
	})

	t.Run("Should deliver the second request after the first one is answered [IT-028]", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		first, second := notification(needsYou, "a", 1), notification(needsYou, "b", 2)
		answer := notification(resolved, "a", 3)
		f.relay(t, first, queued, "")
		f.relay(t, second, queued, "")
		f.relay(t, answer, queued, "")
		f.deliver(t)
		f.expectOutcome(t, second.EventID, accepted, "")
		f.expectOutcome(t, answer.EventID, accepted, "")
		if slices.Contains(f.provider.events(), first.EventID) {
			t.Fatal("the answered request was sent to the phone")
		}
	})

	t.Run("Should drop an alert that arrives after its answer [IT-028]", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		late, other := notification(needsYou, "a", 1), notification(needsYou, "b", 2)
		f.relay(t, notification(resolved, "a", 3), queued, "")
		f.relay(t, late, dropped, remoteproto.PushReasonResolved)
		f.relay(t, other, queued, "")
		f.deliver(t)
		f.expectOutcome(t, other.EventID, accepted, "")
		if slices.Contains(f.provider.events(), late.EventID) {
			t.Fatal("the late alert was sent to the phone")
		}
	})

	t.Run("Should drop a relay for a revoked phone [IT-028]", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.db.Exec(t, "UPDATE %s.devices SET revoked_at = $2 WHERE id = $1", string(outboxPhone), f.now)
		f.relay(t, notification(needsYou, "a", 1), dropped, remoteproto.PushReasonDeviceRevoked)
		f.deliver(t)
		f.expectSent(t)
	})

	// Business Rule 27: the computer can relay from an older snapshot, so the cloud checks the current state.
	for _, test := range []struct {
		name string
		end  func(*outboxFixture, *testing.T)
	}{
		{"the phone loses its scopes", (*outboxFixture).removeScopes},
		{"the owner turns remote access off", (*outboxFixture).turnRemoteAccessOff},
		{"the plan limits the computer", (*outboxFixture).limitComputer},
		{"the owner turns the hosted route off", (*outboxFixture).turnHostedRouteOff},
	} {
		t.Run("Should drop a relay after "+test.name, func(t *testing.T) {
			t.Parallel()
			f := newOutboxFixture(t)
			test.end(f, t)
			f.relay(t, notification(needsYou, "a", 1), dropped, remoteproto.PushReasonNotEligible)
			f.deliver(t)
			f.expectSent(t)
		})
	}

	t.Run("Should refuse readable text in place of an encrypted preview", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		input := notification(needsYou, "a", 1)
		input.Envelopes[0] = remoteproto.PushEnvelope{DeviceID: outboxPhone, JWE: "Run make deploy?"}
		if _, err := f.service.Relay(t.Context(), f.computer, input); !errors.Is(err, push.ErrInvalidInput) {
			t.Fatalf("Relay() = %v, want invalid_request", err)
		}
		if rows := f.count(t, "SELECT count(*) FROM %s.push_outbox"); rows != 0 {
			t.Fatalf("outbox rows = %d, want 0", rows)
		}
	})

	t.Run("Should let two workers send each row once and skip a locked row [IT-028]", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		const total = 30
		want := make([]string, 0, total)
		for index := range total {
			input := notification(needsYou, fmt.Sprintf("%02d", index), int64(index+1))
			input.GroupKey = fmt.Sprintf("group-%02d", index)
			f.relay(t, input, queued, "")
			want = append(want, input.EventID)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		lock, err := f.db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := lock.Rollback(context.WithoutCancel(ctx)); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
				t.Errorf("release the locked row: %v", err)
			}
		}()
		if _, err := lock.Exec(ctx, fmt.Sprintf(
			"SELECT id FROM %s.push_outbox WHERE event_id = $1 FOR UPDATE", f.db.Schema), want[0]); err != nil {
			t.Fatal(err)
		}
		drain := func(service *push.Service) error {
			for {
				if claimed, err := service.DeliverDue(ctx); err != nil || claimed == 0 {
					return err
				}
			}
		}
		workers := []*push.Service{f.service, f.newService()}
		failures := make([]error, len(workers))
		var group sync.WaitGroup
		for index, worker := range workers {
			group.Go(func() { failures[index] = drain(worker) })
		}
		group.Wait()
		if err := errors.Join(failures...); err != nil {
			t.Fatalf("workers did not pass the locked row: %v", err)
		}
		sent := f.provider.events()
		slices.Sort(sent)
		if !slices.Equal(sent, want[1:]) {
			t.Fatalf("sent %d events %v, want every unlocked row once", len(sent), sent)
		}
		if err := lock.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if err := drain(f.service); err != nil {
			t.Fatal(err)
		}
		if sent := f.provider.events(); len(sent) != total || sent[total-1] != want[0] {
			t.Fatalf("released row was not sent once: %d events", len(sent))
		}
	})

	t.Run("Should retry a temporary failure and drop the alert after 10 minutes", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.provider.answer(push.Result{Retry: true, Code: "503"})
		alert := notification(needsYou, "a", 1)
		f.relay(t, alert, queued, "")
		f.deliver(t)
		f.deliver(t)
		f.expectSent(t, alert.EventID)
		f.now = f.now.Add(5 * time.Second)
		f.deliver(t)
		f.expectSent(t, alert.EventID, alert.EventID)
		f.expectOutcome(t, alert.EventID, queued, "")

		f.now = f.now.Add(push.OutboxLifetime)
		if err := f.service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.expectOutcome(t, alert.EventID, dropped, remoteproto.PushReasonExpired)
		f.deliver(t)
		f.expectSent(t, alert.EventID, alert.EventID)
	})

	for _, test := range []struct {
		name, reason string
		end          func(*testing.T, *outboxFixture)
	}{
		{"the computer is unlinked", remoteproto.PushReasonNotEligible, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			if err := f.store.UnlinkControlComputer(t.Context(), f.computer, f.now); err != nil {
				t.Fatal(err)
			}
		}},
		{"the account is suspended", remoteproto.PushReasonNotEligible, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.db.Exec(t, "UPDATE %s.accounts SET state = 'suspended', suspended_at = $2 WHERE id = $1",
				outboxAccount, f.now)
		}},
		{"the phone loses its scopes", remoteproto.PushReasonNotEligible, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.removeScopes(t)
		}},
		{"the owner turns remote access off", remoteproto.PushReasonNotEligible, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.turnRemoteAccessOff(t)
		}},
		{"the plan limits the computer", remoteproto.PushReasonNotEligible, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.limitComputer(t)
		}},
		{"the owner turns the hosted route off", remoteproto.PushReasonNotEligible, func(
			t *testing.T, f *outboxFixture,
		) {
			t.Helper()
			f.turnHostedRouteOff(t)
		}},
		{"the plan ends", remoteproto.PushReasonPlanRequired, func(_ *testing.T, f *outboxFixture) {
			f.free = true
		}},
		{"the owner turns the kind off", remoteproto.PushReasonKindDisabled, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.db.Exec(t, "UPDATE %s.push_registrations SET needs_you = false")
		}},
		{"the owner mutes the computer", remoteproto.PushReasonComputerMuted, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.db.Exec(t, "UPDATE %s.push_registrations SET muted_computers = ARRAY[$1::text]", string(f.computer.ID))
		}},
	} {
		t.Run("Should drop a retry after "+test.name, func(t *testing.T) {
			// Business Rule 27: the cloud checks the access again before each send.
			t.Parallel()
			f := newOutboxFixture(t)
			f.provider.answer(push.Result{Retry: true, Code: "503"})
			alert := notification(needsYou, "a", 1)
			f.relay(t, alert, queued, "")
			f.deliver(t)
			f.expectSent(t, alert.EventID)
			f.provider.answer(push.Result{Accepted: true})

			test.end(t, f)
			f.now = f.now.Add(5 * time.Second)
			f.deliver(t)
			f.expectSent(t, alert.EventID)
			f.expectOutcome(t, alert.EventID, dropped, test.reason)
			if kept := f.count(t, "SELECT count(*) FROM %s.push_outbox WHERE payload IS NOT NULL"); kept != 0 {
				t.Fatalf("%d dropped rows still hold a payload", kept)
			}
		})
	}

	t.Run("Should forget a token that the push service rejects as unregistered", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		epoch := f.epoch(t, outboxAccount)
		f.provider.answer(push.Result{Unregistered: true, Code: "Unregistered"})
		alert := notification(needsYou, "a", 1)
		f.relay(t, alert, queued, "")
		f.deliver(t)
		outcome, err := f.service.Outcome(t.Context(), f.computer, alert.EventID)
		if err != nil {
			t.Fatal(err)
		}
		want := []remoteproto.PushDeviceOutcome{{
			DeviceID: outboxPhone, State: remoteproto.PushStateProviderRejected, ProviderCode: "Unregistered",
			Platform: remoteproto.PushPlatformAPNs,
		}}
		if !slices.Equal(outcome.Results, want) {
			t.Fatalf("Outcome() = %+v, want %+v", outcome.Results, want)
		}
		if next := f.epoch(t, outboxAccount); next != epoch+1 {
			t.Fatalf("security epoch = %d, want %d without the lost attestation", next, epoch+1)
		}
		f.relay(t, notification(needsYou, "b", 2), dropped, remoteproto.PushReasonNotRegistered)
	})

	t.Run("Should report an alert as not configured while the cloud has no push credentials", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.service = push.New(f.store, push.Config{
			Now:      func() time.Time { return f.now },
			Entitled: func(context.Context, *store.Queries, string, time.Time) (bool, error) { return true, nil },
		})
		alert := notification(needsYou, "a", 1)
		f.relay(t, alert, queued, "")
		f.deliver(t)
		outcome, err := f.service.Outcome(t.Context(), f.computer, alert.EventID)
		if err != nil {
			t.Fatal(err)
		}
		want := []remoteproto.PushDeviceOutcome{{
			DeviceID: outboxPhone, State: remoteproto.PushStateProviderRejected, ProviderCode: "not_configured",
			Platform: remoteproto.PushPlatformAPNs,
		}}
		if !slices.Equal(outcome.Results, want) {
			t.Fatalf("Outcome() = %+v, want %+v", outcome.Results, want)
		}
		if phones := f.count(t, "SELECT count(*) FROM %s.push_registrations"); phones != 1 {
			t.Fatalf("push registrations = %d, want the phone to stay registered", phones)
		}
	})

	for _, test := range []struct {
		name string
		want error
		end  func(*testing.T, *outboxFixture)
	}{
		{"the phone signs out", push.ErrUnauthorized, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			if err := f.store.Transaction(t.Context(), func(q *store.Queries) error {
				if err := q.RevokeDeviceSessions(t.Context(), string(outboxPhone), f.now); err != nil {
					return err
				}
				return q.SignOutDevice(t.Context(), outboxAccount, outboxPhone, f.now)
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{"the account is suspended", push.ErrAccountSuspended, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.db.Exec(t, "UPDATE %s.accounts SET state = 'suspended'")
			f.db.Exec(t, "DELETE FROM %s.push_registrations")
		}},
		{"the account deletion starts", push.ErrAccountDeleting, func(t *testing.T, f *outboxFixture) {
			t.Helper()
			f.db.Exec(t, "UPDATE %s.accounts SET state = 'deleting'")
			f.db.Exec(t, "DELETE FROM %s.push_registrations")
		}},
	} {
		t.Run("Should refuse a registration that authenticated before "+test.name, func(t *testing.T) {
			// Business Rule 6 and Invariant 17: a late request must not restore a deleted registration.
			t.Parallel()
			f := newOutboxFixture(t)
			test.end(t, f)
			if err := f.service.Register(t.Context(), f.phone.principal, f.phone.input); !errors.Is(err, test.want) {
				t.Fatalf("Register() = %v, want %v", err, test.want)
			}
			if kept := f.count(t, "SELECT count(*) FROM %s.push_registrations"); kept != 0 {
				t.Fatalf("%d push registrations came back", kept)
			}
		})
	}

	t.Run("Should move a token to the account that registers it last", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.db.SeedAccount(t, otherAccount)
		waiting := notification(needsYou, "a", 1)
		f.relay(t, waiting, queued, "")
		// The sign-out from the first account failed, so its registration still holds this phone's token.
		phone := f.newPhone(t, otherAccount, "dev_same_phone")
		phone.input.Token = "token-" + string(outboxPhone)
		previous, next := f.epoch(t, outboxAccount), f.epoch(t, otherAccount)
		f.register(t, phone)
		f.register(t, phone)

		if left := f.count(t, "SELECT count(*) FROM %s.push_registrations WHERE device_id = $1",
			string(outboxPhone)); left != 0 {
			t.Fatal("the first account still holds the phone's token")
		}
		if held := f.count(t, "SELECT count(*) FROM %s.push_registrations WHERE device_id = $1 AND token = $2",
			string(phone.principal.DeviceID), phone.input.Token); held != 1 {
			t.Fatal("the second account does not hold the phone's token")
		}
		if got := f.epoch(t, outboxAccount); got != previous+1 {
			t.Fatalf("security epoch of the first account = %d, want %d", got, previous+1)
		}
		if got := f.epoch(t, otherAccount); got != next+1 {
			t.Fatalf("security epoch of the second account = %d, want %d", got, next+1)
		}
		f.deliver(t)
		f.expectOutcome(t, waiting.EventID, dropped, remoteproto.PushReasonNotRegistered)
		f.relay(t, notification(needsYou, "b", 2), dropped, remoteproto.PushReasonNotRegistered)
		f.expectSent(t)
	})

	t.Run("Should let two accounts swap tokens at the same time", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.db.SeedAccount(t, otherAccount)
		phones := []outboxRegistration{
			f.newPhone(t, outboxAccount, "dev_swap_a"), f.newPhone(t, otherAccount, "dev_swap_b"),
		}
		for _, phone := range phones {
			f.register(t, phone)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		for range 10 {
			phones[0].input.Token, phones[1].input.Token = phones[1].input.Token, phones[0].input.Token
			failures := make([]error, len(phones))
			var group sync.WaitGroup
			for index, phone := range phones {
				group.Go(func() { failures[index] = f.service.Register(ctx, phone.principal, phone.input) })
			}
			group.Wait()
			if err := errors.Join(failures...); err != nil {
				t.Fatalf("swap tokens: %v", err)
			}
			for _, phone := range phones {
				if held := f.count(t, "SELECT count(*) FROM %s.push_registrations WHERE device_id = $1 AND token = $2",
					string(phone.principal.DeviceID), phone.input.Token); held != 1 {
					t.Fatalf("%s lost its new token", phone.principal.DeviceID)
				}
			}
		}
	})
}

// IT-025 covers the Cloud half of notice delivery. The daemon decides when to send a summary.
func TestPushNotices(t *testing.T) {
	t.Parallel()
	const (
		queued   = remoteproto.PushStateQueued
		dropped  = remoteproto.PushStateDropped
		accepted = remoteproto.PushStateProviderAccepted
	)
	notice := func(name string, seq int64) remoteproto.PushRelayRequest {
		input := notification(remoteproto.PushKindNotice, name, seq)
		input.RequestID = ""
		return input
	}
	t.Run("Should require explicit consent at registration and again before delivery", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.relay(t, notice("old", 1), dropped, remoteproto.PushReasonKindDisabled)
		phone := f.phone
		phone.input.Prefs = &remoteproto.PushPrefs{NeedsYou: true, Notices: true}
		f.register(t, phone)
		waiting := notice("waiting", 2)
		f.relay(t, waiting, queued, "")
		phone.input.Prefs.Notices = false
		f.register(t, phone)
		f.deliver(t)
		f.expectOutcome(t, waiting.EventID, dropped, remoteproto.PushReasonKindDisabled)
		phone.input.Prefs.Notices = true
		phone.input.Prefs.MutedComputers = []remoteproto.ComputerID{f.computer.ID}
		f.register(t, phone)
		f.relay(t, notice("muted", 3), dropped, remoteproto.PushReasonComputerMuted)
		phone.input.Prefs.MutedComputers = nil
		f.register(t, phone)
		f.register(t, f.phone)
		f.relay(t, notice("downgrade", 4), dropped, remoteproto.PushReasonKindDisabled)
		f.expectSent(t)
	})

	t.Run("Should distinguish an expired send from an expired wait after restart", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.phone.input.Prefs = &remoteproto.PushPrefs{Notices: true}
		f.register(t, f.phone)
		sending, waiting := notice("sending", 1), notice("waiting", 2)
		f.relay(t, sending, queued, "")
		rows, err := f.store.ClaimPushOutbox(t.Context(), f.now, f.now.Add(30*time.Second), 1)
		if err != nil || len(rows) != 1 {
			t.Fatalf("claim = %d, err = %v", len(rows), err)
		}
		// Lose the process after acceptance, before it can record the result.
		if err := f.store.BeginNoticeDispatch(t.Context(), rows[0].ID, rows[0].Attempts); err != nil {
			t.Fatal(err)
		}
		if !f.provider.Send(t.Context(), push.Message{EventID: rows[0].EventID}).Accepted {
			t.Fatal("provider refused the notice")
		}
		f.relay(t, waiting, queued, "")
		f.now = f.now.Add(push.OutboxLifetime + time.Minute)
		f.service = f.newService()
		if err := f.service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(25 * time.Hour)
		f.expectOutcome(t, sending.EventID, dropped, remoteproto.PushReasonDeliveryUnknown)
		f.expectOutcome(t, waiting.EventID, dropped, remoteproto.PushReasonExpired)
		f.relay(t, sending, dropped, remoteproto.PushReasonDeliveryUnknown)
		f.deliver(t)
		f.expectSent(t, sending.EventID)
	})

	for _, tc := range []struct {
		name       string
		uncertain  bool
		atDeadline bool
	}{
		{name: "Should count a token failure before dispatch after restart"},
		{name: "Should remember a possible send before a token failure", uncertain: true},
		{name: "Should count a token failure at the retry deadline", atDeadline: true},
		{name: "Should remember a possible send at the retry deadline", uncertain: true, atDeadline: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newOutboxFixture(t)
			f.phone.input.Platform = remoteproto.PushPlatformFCM
			f.phone.input.Prefs = &remoteproto.PushPrefs{Notices: true}
			f.register(t, f.phone)
			alert := notice("token", 1)
			f.relay(t, alert, queued, "")
			created := f.now
			want := remoteproto.PushReasonExpired
			if tc.uncertain {
				f.provider.answer(push.Result{Retry: true, Code: "network"})
				f.deliver(t)
				f.expectSent(t, alert.EventID)
				f.now = f.now.Add(time.Minute)
				want = remoteproto.PushReasonDeliveryUnknown
			}
			if tc.atDeadline {
				f.now = created.Add(push.OutboxLifetime - time.Second)
			}
			f.provider.answer(push.Result{Retry: true, Code: "access_token_failed"})
			f.deliver(t)
			if !tc.atDeadline {
				f.expectOutcome(t, alert.EventID, queued, "")
				f.now = created.Add(push.OutboxLifetime + time.Minute)
				f.service = f.newService()
				if err := f.service.Sweep(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			f.expectOutcome(t, alert.EventID, dropped, want)
			f.relay(t, alert, dropped, want)
		})
	}

	t.Run("Should defer a notice across workers until the request enters retry backoff", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.phone.input.Prefs = &remoteproto.PushPrefs{NeedsYou: true, Notices: true}
		f.register(t, f.phone)
		request := notification(remoteproto.PushKindNeedsYou, "approval", 1)
		alert := notice("report", 2)
		f.relay(t, alert, queued, "")
		f.relay(t, request, queued, "")
		started, release := make(chan struct{}), make(chan struct{})
		f.provider.answer(push.Result{Retry: true, Code: "503"})
		f.provider.beforeSend = func(ctx context.Context, msg push.Message) {
			if msg.Kind == remoteproto.PushKindNeedsYou {
				close(started)
				select {
				case <-ctx.Done():
				case <-release:
				}
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var first int
		var firstErr error
		var workers sync.WaitGroup
		workers.Go(func() { first, firstErr = f.service.DeliverDue(ctx) })
		select {
		case <-started:
		case <-ctx.Done():
			workers.Wait()
			t.Fatalf("request never started: %v", firstErr)
		}
		second, err := f.newService().DeliverDue(ctx)
		close(release)
		workers.Wait()
		if first != 1 || second != 0 || firstErr != nil || err != nil {
			t.Fatalf("claims = %d, %d, errors = %v, %v", first, second, firstErr, err)
		}
		f.expectSent(t, request.EventID)
		f.provider.answer(push.Result{Accepted: true})
		f.deliver(t)
		f.expectSent(t, request.EventID, alert.EventID)
		f.expectOutcome(t, request.EventID, queued, "")
		f.expectOutcome(t, alert.EventID, accepted, "")
	})

	t.Run("Should replace only earlier revisions and retain a content-free receipt for 30 days", func(t *testing.T) {
		t.Parallel()
		f := newOutboxFixture(t)
		f.phone.input.Prefs = &remoteproto.PushPrefs{NeedsYou: true, Notices: true}
		f.register(t, f.phone)
		request := notification(remoteproto.PushKindNeedsYou, "question", 1)
		first, next := notice("first", 2), notice("next", 3)
		f.relay(t, request, queued, "")
		f.relay(t, first, queued, "")
		f.relay(t, next, queued, "")
		f.expectOutcome(t, first.EventID, dropped, remoteproto.PushReasonSuperseded)
		f.expectOutcome(t, request.EventID, queued, "")
		f.deliver(t)
		f.expectOutcome(t, request.EventID, accepted, "")
		f.expectOutcome(t, next.EventID, queued, "")
		f.deliver(t)
		f.expectSent(t, request.EventID, next.EventID)
		f.expectOutcome(t, next.EventID, accepted, "")
		if len(f.provider.sent) != 2 || f.provider.sent[0].GroupKey == f.provider.sent[1].GroupKey {
			t.Fatalf("expected two different collapse groups, got %v", f.provider.events())
		}
		f.now = f.now.Add(30*24*time.Hour - time.Minute)
		if err := f.service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.expectOutcome(t, next.EventID, accepted, "")
		f.relay(t, next, accepted, "")
		f.deliver(t)
		if rows := f.count(
			t,
			"SELECT count(*) FROM %s.push_outbox WHERE payload IS NOT NULL OR kind <> 'notice'",
		); rows != 0 {
			t.Fatalf("unexpected payload or expired request in %d rows", rows)
		}
		if len(f.provider.events()) != 2 {
			t.Fatal("outcome or retry sent another alert")
		}
		f.now = f.now.Add(time.Minute)
		if err := f.service.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		if rows := f.count(t, "SELECT count(*) FROM %s.push_outbox"); rows != 0 {
			t.Fatalf("expired receipts = %d", rows)
		}
	})
}
