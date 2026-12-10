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
	service := testProgramViewService(t, testProgramViewClients("client-a"), program)
	opened, err := service.OpenSession(t.Context(), ViewSessionOpenRequest{
		ProfileLens: testProfileLens, Workspace: "workspace-a", Client: "client-a", AttachmentToken: "token-a",
		View: "swarm", Capabilities: []string{ViewCapabilityResync},
		Panel: &BoundPanelView{
			Extension: "notes",
			Session:   extensionprotocol.PanelSessionContext{ID: "sess-panel"},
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
