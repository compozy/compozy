package cmdpalette

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
)

func testPanelViewFrameLimit(t *testing.T) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
		service, client, stream := openRateLimitedPanel(t, program)
		defer func() {
			if err := service.CloseSession(context.WithoutCancel(t.Context()), client, "test_complete"); err != nil {
				t.Errorf("close view session: %v", err)
			}
		}()
		_, frames, cancel, err := service.SubscribeSessionFrames(t.Context(), stream)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		extension := SessionToken{ViewSession: client.ViewSession, Extension: "notes"}

		publish := func(frame ViewFrame, wantDelay time.Duration) ViewFrame {
			t.Helper()
			start := time.Now()
			if err := service.PublishFrame(t.Context(), extension, frame); err != nil {
				t.Fatalf("publish %s: %v", frame.Revision, err)
			}
			if delay := time.Since(start); delay != wantDelay {
				t.Fatalf("publish %s took %v, want %v", frame.Revision, delay, wantDelay)
			}
			return readTransportTestFrame(t, frames)
		}

		first := publish(
			panelTitlePatch(client.ViewSession, "vr_1", "vr_2", `"earlier messages"`),
			100*time.Millisecond,
		)
		latest := publish(
			panelTitlePatch(client.ViewSession, "vr_2", "vr_3", `"filtered messages"`),
			100*time.Millisecond,
		)
		if latest.Patch == nil || latest.Patch.From != first.Revision || latest.Patch.To != latest.Revision ||
			len(latest.Patch.Ops) != 1 || string(latest.Patch.Ops[0].Value) != `"filtered messages"` {
			t.Fatalf("subscriber received %+v after %q, want the latest patch", latest, first.Revision)
		}
		if err := service.AdmitEvent(t.Context(), client, ViewEvent{
			Handler: ViewEventResync, Revision: latest.Revision, Seq: 1,
		}); err != nil {
			t.Fatalf("admit resync: %v", err)
		}
		call := <-program.events
		recovery := publish(testPanelViewFrame(client.ViewSession, "vr_4", call.event.Generation, call.event.Seq), 0)
		if recovery.Payload == nil || recovery.Payload.Panel == nil {
			t.Fatalf("subscriber received %+v, want the full recovery tree", recovery)
		}
		publish(
			testPanelViewFrame(client.ViewSession, "vr_5", call.event.Generation, call.event.Seq),
			100*time.Millisecond,
		)
		assertCanceledPanelFrame(t, service, extension, frames, call.event)
	})
}

func panelTitlePatch(sessionID, from, to, value string) ViewFrame {
	return ViewFrame{
		ViewSession: sessionID, Revision: to,
		Patch: &ViewPatch{ViewID: "swarm", From: from, To: to, Ops: []PatchOp{
			{Op: "replace", Path: "/blocks/0/title", Value: json.RawMessage(value)},
		}},
	}
}

func openRateLimitedPanel(t *testing.T, program *panelViewProgramStub) (*Service, SessionToken, SessionToken) {
	t.Helper()
	return openTestPanel(t, program, "workspace-a")
}

func openTestPanel(t *testing.T, program *panelViewProgramStub, partition WorkspaceID) (
	*Service, SessionToken, SessionToken,
) {
	t.Helper()
	service := testProgramViewService(t, testProgramViewClients("client-a"), program)
	opened, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: testProfileLens, Workspace: partition, Client: "client-a", AttachmentToken: "token-a",
		View: "swarm", Capabilities: []string{ViewCapabilityResync},
		Panel: &BoundPanelView{
			Extension: "notes",
			Session:   extensionprotocol.PanelSessionContext{ID: "sess-panel", Workspace: "workspace-a"},
			Accept: func(previous *extensionprotocol.Panel, frame ViewFrame) (*extensionprotocol.Panel, error) {
				if frame.Patch != nil {
					return ApplyPanelPatch(previous, *frame.Patch)
				}
				return frame.Payload.Panel, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := SessionToken{ViewSession: opened.Token.ViewSession, AttachmentToken: "token-a"}
	return service, client, opened.Token
}

func testPanelViewWorkspaceInvalidation(t *testing.T) {
	t.Helper()
	program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
	service, _, stream := openTestPanel(t, program, "global")
	_, frames, cancel, err := service.SubscribeSessionFrames(t.Context(), stream)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if err := service.InvalidateInstance(t.Context(), testProfileLens, "global", "notes", 0); err != nil {
		t.Fatal(err)
	}
	select {
	case _, open := <-frames:
		if !open {
			t.Fatal("desktop partition invalidated a project provider view")
		}
	default:
	}
	if err := service.InvalidateInstance(t.Context(), testProfileLens, "workspace-a", "notes", 0); err != nil {
		t.Fatal(err)
	}
	if _, open := <-frames; open {
		t.Fatal("the provider invalidation left its view stream open")
	}
}

func testPanelInstanceProfileInvalidation(t *testing.T) {
	t.Helper()
	program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
	service, _, healthy := openTestPanel(t, program, "global")
	other := ScopedProfileLens("01ARZ3NDEKTSV4RRFFQ69G5FAV", "work")
	service.viewSessionMu.Lock()
	healthyPanel := service.viewSessions[healthy.ViewSession].panel
	service.viewSessionMu.Unlock()
	failed, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: other, Workspace: "global", Client: "client-a", AttachmentToken: "token-a",
		View: "swarm", Panel: healthyPanel,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, unsubscribe, err := service.SubscribeSessionFrames(t.Context(), healthy)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if err := service.InvalidateInstance(t.Context(), other, "workspace-a", "notes", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := service.SubscribeSessionFrames(t.Context(), failed.Token); !errors.Is(err, ErrViewSessionGone) {
		t.Fatalf("failed profile view is still live: %v", err)
	}
	_, _, second, err := service.SubscribeSessionFrames(t.Context(), healthy)
	if err != nil {
		t.Fatalf("healthy profile stream closed: %v", err)
	}
	defer second()
}

func testPanelViewIdle(t *testing.T) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
		service, _, stream := openTestPanel(t, program, "global")
		_, _, cancel, err := service.SubscribeSessionFrames(t.Context(), stream)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(liveViewIdle)
		synctest.Wait()
		_, _, other, err := service.SubscribeSessionFrames(t.Context(), stream)
		if err != nil {
			t.Fatalf("active stream expired: %v", err)
		}
		other()
		cancel()
		time.Sleep(liveViewIdle)
		synctest.Wait()
		if _, _, _, err := service.SubscribeSessionFrames(t.Context(), stream); !errors.Is(err, ErrViewSessionGone) {
			t.Fatalf("disconnected panel subscription: %v, want gone", err)
		}
		abandonedService, _, abandoned := openTestPanel(t, program, "global")
		time.Sleep(liveViewIdle)
		synctest.Wait()
		// A successful open without any stream also needs the grace period.
		_, _, _, err = abandonedService.SubscribeSessionFrames(t.Context(), abandoned)
		if !errors.Is(err, ErrViewSessionGone) {
			t.Fatalf("abandoned panel subscription: %v, want gone", err)
		}
	})
}

func testPanelReopenExtendsIdleAndResumesEvents(t *testing.T) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
		service, client, stream := openTestPanel(t, program, "global")
		defer func() {
			if err := service.CloseSession(context.WithoutCancel(t.Context()), client, "test_complete"); err != nil {
				t.Errorf("close reopened view: %v", err)
			}
		}()
		service.viewSessionMu.Lock()
		view := service.viewSessions[client.ViewSession]
		view.lastSeq = 7
		request := ViewSessionOpenRequest{ProfileLens: testProfileLens, Workspace: "global", Client: "client-a",
			AttachmentToken: "token-a", View: "swarm", Panel: view.panel}
		service.viewSessionMu.Unlock()
		time.Sleep(liveViewIdle - time.Second)
		reopened, err := service.OpenSession(t.Context(), request)
		if err != nil || reopened.Token.ViewSession != client.ViewSession || reopened.LastEventSeq != 7 {
			t.Fatalf("replayed panel = %+v, %v", reopened, err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		_, _, unsubscribe, err := service.SubscribeSessionFrames(t.Context(), stream)
		if err != nil {
			t.Fatalf("replayed panel expired before it subscribed: %v", err)
		}
		defer unsubscribe()
		if err := service.AdmitEvent(t.Context(), client, ViewEvent{
			Handler: ViewEventVisibility, Args: []any{true}, Seq: reopened.LastEventSeq + 1,
			Revision: reopened.FirstFrame.Revision,
		}); err != nil {
			t.Fatalf("first event after reload = %v", err)
		}
	})
}

// Invariant: two mounted hosts for one panel can each start their event
// sequence and closing one does not close the other host's transport.
func testIndependentPanelHosts(t *testing.T) {
	t.Helper()
	program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
	service, _, legacy := openTestPanel(t, program, "global")
	panel := *service.viewSessions[legacy.ViewSession].panel
	open := func(hostID string) (SessionToken, ViewSessionOpenResult) {
		t.Helper()
		bound := panel
		bound.HostID = hostID
		result, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
			ProfileLens: testProfileLens, Workspace: "global", Client: "client-a",
			AttachmentToken: "token-a", View: "swarm", Capabilities: []string{ViewCapabilityResync}, Panel: &bound,
		})
		if err != nil {
			t.Fatal(err)
		}
		return SessionToken{ViewSession: result.Token.ViewSession, AttachmentToken: "token-a"}, result
	}
	first, left := open("split-left")
	second, right := open("split-right")
	defer func() {
		if err := service.CloseSession(context.WithoutCancel(t.Context()), second, "test_complete"); err != nil {
			t.Error(err)
		}
	}()
	if first.ViewSession == second.ViewSession {
		t.Fatal("two panel hosts replayed a shared view")
	}
	for _, host := range []struct {
		token    *SessionToken
		revision string
	}{{&first, left.FirstFrame.Revision}, {&second, right.FirstFrame.Revision}} {
		if err := service.AdmitEvent(t.Context(), *host.token, ViewEvent{
			Handler: ViewEventVisibility, Args: []any{true}, Seq: 1, Revision: host.revision,
		}); err != nil {
			t.Fatalf("host could not send its first event: %v", err)
		}
	}
	_, frames, unsubscribe, err := service.SubscribeSessionFrames(t.Context(), right.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	if err := service.CloseSession(t.Context(), first, "host_unmounted"); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-frames:
		if !ok {
			t.Fatal("closing one panel host closed the other stream")
		}
	default:
	}
}

// Invariant: a controller that reaches this daemon through its remote bridge has no client
// attachment, so its panel view belongs to the remote device. Only that device controls the view.
func testRemoteDevicePanelOwner(t *testing.T) {
	t.Helper()
	program := &panelViewProgramStub{viewProgramProviderStub: newViewProgramProviderStub()}
	service, client, local := openTestPanel(t, program, "global")
	panel := *service.viewSessions[local.ViewSession].panel
	open := func(owner ViewSessionOwner) (ViewSessionOpenResult, error) {
		t.Helper()
		bound := panel
		return service.OpenSession(t.Context(), ViewSessionOpenRequest{
			ProfileLens: testProfileLens, Workspace: "workspace-a", View: "swarm",
			Capabilities: []string{ViewCapabilityResync}, Panel: &bound, Owner: owner,
		})
	}
	device := RemoteDeviceViewOwner("device-a")
	opened, err := open(device)
	if err != nil {
		t.Fatalf("remote device open = %v", err)
	}
	if opened.Token.ViewSession == local.ViewSession {
		t.Fatal("the remote device reused the attached client's panel view")
	}
	if _, err := open(RemoteDeviceViewOwner("")); !errors.Is(err, ErrViewSessionForbidden) {
		t.Fatalf("open without a device = %v, want forbidden", err)
	}
	if _, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: testProfileLens, Workspace: "workspace-a", View: "swarm", Owner: device,
	}); !errors.Is(err, ErrViewSessionForbidden) {
		t.Fatalf("remote device palette view = %v, want forbidden", err)
	}
	replayed, err := open(device)
	if err != nil || replayed.Token.ViewSession != opened.Token.ViewSession {
		t.Fatalf("same device reopen = %+v, %v; want the open view", replayed.Token, err)
	}
	other, err := open(RemoteDeviceViewOwner("device-b"))
	if err != nil || other.Token.ViewSession == opened.Token.ViewSession {
		t.Fatalf("other device open = %+v, %v; want its own view", other.Token, err)
	}
	localized := panel
	localized.Host.Capabilities = []string{ViewCapabilityResync, ViewCapabilityPortuguese}
	translated, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: testProfileLens, Workspace: "workspace-a", View: "swarm",
		Capabilities: localized.Host.Capabilities, Panel: &localized, Owner: device,
	})
	if err != nil || translated.Token.ViewSession == opened.Token.ViewSession {
		t.Fatalf("translated panel open = %+v, %v, want a separate view", translated.Token, err)
	}
	secondHost := panel
	secondHost.HostID = "controller-tab-b"
	tab, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: testProfileLens, Workspace: "workspace-a", View: "swarm",
		Capabilities: []string{ViewCapabilityResync}, Panel: &secondHost, Owner: device,
	})
	if err != nil || tab.Token.ViewSession == opened.Token.ViewSession {
		t.Fatalf("second host of the device = %+v, %v; want its own view", tab.Token, err)
	}
	stream := opened.Token
	stream.Owner = RemoteDeviceViewOwner("device-b")
	if _, _, _, err := service.SubscribeSessionFrames(t.Context(), stream); !errors.Is(err, ErrViewSessionForbidden) {
		t.Fatalf("stream from another device = %v, want forbidden", err)
	}
	stream.Owner = device
	_, _, unsubscribe, err := service.SubscribeSessionFrames(t.Context(), stream)
	if err != nil {
		t.Fatalf("owner stream = %v", err)
	}
	unsubscribe()
	event := ViewEvent{Handler: ViewEventVisibility, Args: []any{true}, Seq: 1, Revision: opened.FirstFrame.Revision}
	owned := SessionToken{ViewSession: opened.Token.ViewSession, Owner: device}
	for _, intruder := range []SessionToken{
		{ViewSession: opened.Token.ViewSession, Owner: RemoteDeviceViewOwner("device-b")},
		{ViewSession: opened.Token.ViewSession, AttachmentToken: client.AttachmentToken,
			Owner: ViewSessionOwner{Kind: ViewOwnerPaletteClient}},
	} {
		if err := service.AdmitEvent(t.Context(), intruder, event); !errors.Is(err, ErrViewSessionForbidden) {
			t.Fatalf("event from %+v = %v, want forbidden", intruder.Owner, err)
		}
		if err := service.CloseSession(t.Context(), intruder, "intruder"); !errors.Is(err, ErrViewSessionForbidden) {
			t.Fatalf("close from %+v = %v, want forbidden", intruder.Owner, err)
		}
	}
	remoteOnLocal := SessionToken{ViewSession: local.ViewSession, Owner: device}
	if err := service.AdmitEvent(t.Context(), remoteOnLocal, event); !errors.Is(err, ErrViewSessionForbidden) {
		t.Fatalf("remote device event on a client view = %v, want forbidden", err)
	}
	stream = local
	stream.Owner = device
	if _, _, _, err := service.SubscribeSessionFrames(t.Context(), stream); !errors.Is(err, ErrViewSessionForbidden) {
		t.Fatalf("remote device stream on a client view = %v, want forbidden", err)
	}
	if err := service.AdmitEvent(t.Context(), owned, event); err != nil {
		t.Fatalf("owner event = %v", err)
	}
	otherOwned := SessionToken{ViewSession: other.Token.ViewSession, Owner: RemoteDeviceViewOwner("device-b")}
	tabOwned := SessionToken{ViewSession: tab.Token.ViewSession, Owner: device}
	translatedOwned := SessionToken{ViewSession: translated.Token.ViewSession, Owner: device}
	for _, token := range []SessionToken{owned, otherOwned, tabOwned, translatedOwned} {
		if err := service.CloseSession(t.Context(), token, "host_unmounted"); err != nil {
			t.Fatalf("owner close = %v", err)
		}
	}
	if _, _, _, err := service.SubscribeSessionFrames(t.Context(), opened.Token); !errors.Is(err, ErrViewSessionGone) {
		t.Fatalf("closed remote view subscription = %v, want gone", err)
	}
	if err := service.CloseSession(context.WithoutCancel(t.Context()), client, "test_complete"); err != nil {
		t.Errorf("close client view: %v", err)
	}
}

func assertCanceledPanelFrame(
	t *testing.T, service *Service, extension SessionToken, frames <-chan ViewFrame, event ViewEvent,
) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		frame := testPanelViewFrame(extension.ViewSession, "vr_6", event.Generation, event.Seq)
		result <- service.PublishFrame(ctx, extension, frame)
	}()
	synctest.Wait()
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled publish returned %v", err)
	}
	select {
	case frame := <-frames:
		t.Fatalf("subscriber received canceled frame %+v", frame)
	default:
	}
}
