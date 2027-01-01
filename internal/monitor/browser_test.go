package monitor

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type pinnedTabs struct {
	events chan BrowserEvent
	pins   atomic.Int32
}

func (p *pinnedTabs) SubscribeBrowser(context.Context, Spec) (<-chan BrowserEvent, func(), error) {
	p.pins.Add(1)
	return p.events, func() { p.pins.Add(-1) }, nil
}

func browserSpec() Spec {
	return Spec{Kind: KindBrowser, SessionID: "owner", WorkspaceID: "ws", ProfileID: "profile", BrowserTabID: "brw_123",
		Until: UntilHTTPError, StatusMin: 500, Description: "Watch checkout"}
}

func TestBrowserMonitors(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should reuse an identical watch and release every pin after cancellation or refused admission [UT-035]",
		func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tabs := &pinnedTabs{events: make(chan BrowserEvent)}
				service := newTestService(t, nil, &recordingWaker{})
				WithBrowserSource(tabs)(service)
				spec := browserSpec()
				first, err := service.Create(t.Context(), spec)
				if err != nil {
					t.Fatal(err)
				}
				retry, err := service.Create(t.Context(), spec)
				if err != nil || !retry.Reused || retry.ID != first.ID || tabs.pins.Load() != 1 {
					t.Fatalf("retry = %+v, error = %v", retry, err)
				}
				for i := 1; i < MaxActivePerBrowser; i++ {
					spec.StatusMin++
					if m, err := service.Create(t.Context(), spec); err != nil || m.Reused {
						t.Fatalf("distinct status = %+v, error = %v", m, err)
					}
				}
				spec.SessionID = "another-owner"
				if _, err := service.Create(
					t.Context(),
					spec,
				); !errors.Is(err, ErrLimit) ||
					tabs.pins.Load() != MaxActivePerBrowser {
					t.Fatalf("cap error = %v, pins = %d", err, tabs.pins.Load())
				}
				for _, m := range service.List("owner") {
					if _, err := service.Cancel("owner", m.ID); err != nil {
						t.Fatal(err)
					}
				}
				synctest.Wait()
				if tabs.pins.Load() != 0 {
					t.Fatal("tab is still pinned")
				}
			})
		},
	)
	for _, tc := range []struct {
		condition, pattern, reason string
		event                      BrowserEvent
	}{
		{UntilHTTPError, "", ReasonMatch, BrowserEvent{Condition: UntilHTTPError, Status: 500}},
		{UntilConsoleError, "", ReasonMatch, BrowserEvent{Condition: UntilConsoleError, Value: "sensitive"}},
		{UntilURLMatch, "checkout", ReasonMatch, BrowserEvent{Condition: UntilURLMatch, Value: "https://example.org/checkout?token=sensitive"}},
		{UntilTextMatch, "checkout", ReasonMatch, BrowserEvent{Condition: UntilTextMatch, Value: "checkout sensitive"}},
		{UntilTextMatch, "checkout", ReasonBrowserClosed, BrowserEvent{Condition: ReasonBrowserClosed, CloseReason: "closed_by_user"}},
	} {
		t.Run("Should wake once without page data on "+tc.event.Condition, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tabs := &pinnedTabs{events: make(chan BrowserEvent, 2)}
				waker := &recordingWaker{}
				service := newTestService(t, nil, waker)
				WithBrowserSource(tabs)(service)
				spec := browserSpec()
				spec.Until, spec.Pattern = tc.condition, tc.pattern
				if spec.Until != UntilHTTPError {
					spec.StatusMin = 0
				}
				if _, err := service.Create(t.Context(), spec); err != nil {
					t.Fatal(err)
				}
				tabs.events <- BrowserEvent{Condition: UntilHTTPError, Status: 499}
				synctest.Wait()
				if len(waker.notifications()) != 0 || tabs.pins.Load() != 1 {
					t.Fatal("nonmatching event ended the watch")
				}
				tabs.events <- tc.event
				synctest.Wait()
				got := waker.notifications()
				if len(got) != 1 || got[0].Monitor.SessionID != "owner" || got[0].Outcome.Reason != tc.reason ||
					got[0].Outcome.CloseReason != tc.event.CloseReason ||
					tc.event.CloseReason != "" &&
						!strings.Contains(got[0].Message(), "<close-reason>closed_by_user</close-reason>") ||
					got[0].Outcome.Output != "" ||
					strings.Contains(got[0].Message(), "sensitive") ||
					!strings.Contains(got[0].Message(), spec.BrowserTabID) ||
					tabs.pins.Load() != 0 {
					t.Fatalf("wake = %+v, pins = %d", got, tabs.pins.Load())
				}
			})
		})
	}
	t.Run("Should wake the owner on restart without restoring the old page", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			store, owners, waker := newMemoryStore(), &fakeOwners{}, &recordingWaker{}
			service := newDurableService(t, store, owners, nil, waker)
			tabs := &pinnedTabs{events: make(chan BrowserEvent)}
			WithBrowserSource(tabs)(service)
			m, err := service.Create(t.Context(), browserSpec())
			if err != nil {
				t.Fatal(err)
			}
			restartService(t, service, store, owners, nil, waker, m.SessionID)
			synctest.Wait()
			got := waker.notifications()
			if len(got) != 1 || got[0].Outcome.Reason != ReasonDaemonRestarted ||
				got[0].Monitor.ID != m.ID ||
				got[0].Monitor.StatusMin != 500 ||
				tabs.pins.Load() != 0 {
				t.Fatalf("restart wake = %+v", got)
			}
			for _, message := range []string{got[0].Message(), got[0].CompactMessage()} {
				if !strings.Contains(message, "dormant") || !strings.Contains(message, "reopen") {
					t.Fatalf("missing dormant tab instructions in %q", message)
				}
			}
		})
	})
	t.Run("Should unpin on timeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tabs := &pinnedTabs{events: make(chan BrowserEvent)}
			waker := &recordingWaker{}
			service := newTestService(t, nil, waker)
			WithBrowserSource(tabs)(service)
			spec := browserSpec()
			spec.Timeout = time.Second
			if _, err := service.Create(t.Context(), spec); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			time.Sleep(time.Second)
			synctest.Wait()
			if got := waker.notifications(); len(got) != 1 || got[0].Outcome.Reason != ReasonTimeout ||
				tabs.pins.Load() != 0 {
				t.Fatalf("timeout wake = %+v", got)
			}
		})
	})
}
