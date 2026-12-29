// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package push_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
)

// The phone and the cloud remain online while the computer loses its connection.
type reminderTransport struct {
	*outboxFixture
	before, after bool
	requests      []remoteproto.PushRelayRequest
}

func (r *reminderTransport) Identity() (remoteproto.ComputerID, string) {
	return r.computer.ID, "Studio"
}
func (r *reminderTransport) Recipients(context.Context, time.Time) ([]mobilepush.Recipient, error) {
	return []mobilepush.Recipient{{DeviceID: outboxPhone}}, nil
}
func (r *reminderTransport) Phones(context.Context) (map[remoteproto.DeviceID]string, error) {
	return map[remoteproto.DeviceID]string{outboxPhone: "Phone"}, nil
}
func (r *reminderTransport) Outcome(ctx context.Context, id string) (remoteproto.PushOutcome, error) {
	return r.service.Outcome(ctx, r.computer, id)
}

func (r *reminderTransport) Send(
	ctx context.Context,
	req remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	r.requests = append(r.requests, req)
	if r.before {
		return remoteproto.PushRelayResult{}, context.Canceled
	}
	result, err := r.service.Relay(ctx, r.computer, req)
	if err == nil && r.after {
		// The connection closed before the computer could read the receipt.
		return remoteproto.PushRelayResult{}, nil
	}
	return result, err
}

func TestRequestReminderRestart(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should deliver each notice once across both restart boundaries and withdraw an answered question [IT-007]",
		func(t *testing.T) {
			t.Parallel()
			r := &reminderTransport{outboxFixture: newOutboxFixture(t)}
			now := func() time.Time { return r.now }
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			open := func() *globaldb.GlobalDB {
				t.Helper()
				db, err := globaldb.OpenGlobalDB(ctx, path, globaldb.WithClock(now))
				if err != nil {
					t.Fatal(err)
				}
				return db
			}
			db := open()
			defer func() {
				if err := db.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			}()
			if err := db.InsertWorkspace(
				ctx,
				workspace.Workspace{ID: "ws-1", Name: "Test", RootDir: t.TempDir(), CreatedAt: r.now, UpdatedAt: r.now},
			); err != nil {
				t.Fatal(err)
			}
			if err := db.RegisterSession(ctx, &store.SessionInfo{
				ID:            "session-1",
				Name:          "Plan",
				ProfileID:     store.DefaultProfileID,
				WorkspaceID:   "ws-1",
				AgentName:     "coder",
				RuntimeStatus: store.SessionRuntimeUnbound,
				SessionType:   "user",
				State:         "active",
				CreatedAt:     r.now,
				UpdatedAt:     r.now,
			}); err != nil {
				t.Fatal(err)
			}
			const question = "question-1"
			if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
				InteractionID:     question,
				SessionID:         "session-1",
				Kind:              store.PendingInteractionKindClarify,
				ProviderRequestID: "provider-1",
				Title:             "Which branch?",
				Payload:           store.PendingInteractionPayload{Mode: "nonblocking"},
				CreatedAt:         r.now,
			}); err != nil {
				t.Fatal(err)
			}
			dispatch := func() error {
				emitter := mobilepush.NewEmitter(
					mobilepush.Options{
						Eligibility: r,
						Relay:       r,
						Reminders:   db,
						Now:         now,
						Config:      config.DefaultRemoteConfig().Push,
					},
				)
				return emitter.DispatchReminders(ctx)
			}
			restart := func() {
				t.Helper()
				if err := db.Close(ctx); err != nil {
					t.Fatal(err)
				}
				r.now = r.now.Add(time.Second)
				db = open()
			}
			start := r.now
			var sent []string
			for step, delay := range []time.Duration{0, 15 * time.Minute, 4 * time.Hour} {
				r.now = start.Add(delay)
				r.requests = nil
				r.before, r.after = true, false
				if err := dispatch(); !errors.Is(err, context.Canceled) {
					t.Fatalf("step %d before relay = %v", step, err)
				}
				r.deliver(t)
				r.expectSent(t, sent...)
				restart()
				r.before, r.after = false, true
				if err := dispatch(); err == nil {
					t.Fatalf("step %d accepted an empty receipt", step)
				}
				restart()
				r.after = false
				if err := dispatch(); err != nil {
					t.Fatal(err)
				}
				if len(r.requests) != 3 {
					t.Fatalf("step %d sent %d attempts", step, len(r.requests))
				}
				id := r.requests[0].EventID
				if id == "" || slices.Contains(sent, id) {
					t.Fatalf("invalid step %d identity %q", step, id)
				}
				for _, req := range r.requests {
					if req.EventID != id || req.Kind != remoteproto.PushKindNeedsYou || req.RequestID != question {
						t.Fatalf("step %d changed identity or target", step)
					}
				}
				sent = append(sent, id)
				r.deliver(t)
				r.expectSent(t, sent...)
				restart()
				if err := dispatch(); err != nil || len(r.requests) != 3 {
					t.Fatalf("step %d repeated after confirmation, error = %v", step, err)
				}
			}
			if _, err := db.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
				InteractionID: question,
				Status:        store.PendingInteractionStatusResolved,
				Resolution:    "main",
				ResolvedBy:    "operator",
				At:            r.now,
			}); err != nil {
				t.Fatal(err)
			}
			r.requests = nil
			if err := dispatch(); err != nil {
				t.Fatal(err)
			}
			if len(r.requests) != 1 || r.requests[0].Kind != remoteproto.PushKindResolved ||
				r.requests[0].RequestID != question ||
				!r.requests[0].Silent {
				t.Fatal("missing silent withdrawal")
			}
			r.deliver(t)
			r.expectSent(t, append(sent, r.requests[0].EventID)...)
		},
	)
}
