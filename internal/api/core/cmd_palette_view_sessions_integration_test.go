//go:build integration

package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/gin-gonic/gin"
)

func TestCmdPaletteViewSessionBackpressure(t *testing.T) {
	t.Parallel()
	t.Run("Should close a stalled legacy stream after overflow [IT-027]", func(t *testing.T) {
		t.Parallel()
		testCmdPaletteViewSessionBackpressure(t, false)
	})
	t.Run("Should keep a stalled resync stream subscribed after overflow [IT-027]", func(t *testing.T) {
		t.Parallel()
		testCmdPaletteViewSessionBackpressure(t, true)
	})
}

func testCmdPaletteViewSessionBackpressure(t *testing.T, resync bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	service := newViewTransportService(t)
	handlers := newCmdPaletteHandlers(service, nil)
	engine := gin.New()
	engine.POST("/api/cmd-palette/views/:id/open", handlers.OpenCmdPaletteViewSession)
	engine.GET("/api/cmd-palette/view-sessions/:session/stream", handlers.StreamCmdPaletteViewSession)
	opened := openViewTransport(t, ctx, engine, resync)
	t.Cleanup(func() {
		if err := service.CloseClientSessions(
			context.WithoutCancel(t.Context()), opened.ProfileLens, "workspace-canonical", "transport-test-client",
		); err != nil {
			t.Errorf("close client views: %v", err)
		}
	})

	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	path := "/api/cmd-palette/view-sessions/" + opened.ViewSession + "/stream?token=" + opened.StreamToken
	request := httptest.NewRequestWithContext(streamCtx, http.MethodGet, path, http.NoBody)
	writer := &pausedViewStream{
		ResponseRecorder: httptest.NewRecorder(),
		ctx:              streamCtx,
		ready:            make(chan struct{}),
		resume:           make(chan struct{}),
		flushes:          make(chan string, 103),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		engine.ServeHTTP(writer, request)
	}()
	awaitViewStream(t, ctx, writer.ready)

	extension := cmdpalette.SessionToken{ViewSession: opened.ViewSession, Extension: "notes"}
	for revision := 1; revision <= 100; revision++ {
		publishTransportFrame(t, ctx, service, extension, revision)
	}
	close(writer.resume)
	if replay := writer.readFrame(streamCtx, t); replay.Revision != "initial" || replay.Resync {
		t.Fatalf("replay = %+v, want unmarked initial frame", replay)
	}
	if resync {
		if latest := writer.readFrame(streamCtx, t); latest.Revision != "100" || !latest.Resync {
			t.Fatalf("overflow frame = %+v, want marked revision 100", latest)
		}
		publishTransportFrame(t, ctx, service, extension, 101)
		if next := writer.readFrame(streamCtx, t); next.Revision != "101" || next.Resync {
			t.Fatalf("frame after overflow = %+v, want ordinary revision 101", next)
		}
		stopStream()
	}
	awaitViewStream(t, ctx, done)
	if writer.Code != http.StatusOK || !strings.Contains(writer.Body.String(), "event: cmd_palette.view.frame") {
		t.Fatalf("stream status = %d, body = %q", writer.Code, writer.Body)
	}
	if !resync {
		for revision := 1; revision <= 16; revision++ {
			frame := writer.readFrame(streamCtx, t)
			if frame.Revision != fmt.Sprint(revision) || frame.Resync {
				t.Fatalf("legacy overflow frame = %+v, want ordinary revision %d", frame, revision)
			}
		}
		if len(writer.flushes) != 0 {
			t.Fatal("legacy stream delivered frames after its buffer overflowed")
		}
	}
}

func openViewTransport(
	t *testing.T, ctx context.Context, engine *gin.Engine, resync bool,
) contract.CmdPaletteViewSessionOpenResponse {
	t.Helper()
	body := `{"workspace":"alpha"}`
	if resync {
		body = `{"workspace":"alpha","capabilities":["resync"]}`
	}
	request := httptest.NewRequestWithContext(
		ctx, http.MethodPost, "/api/cmd-palette/views/ext.notes.browser/open", strings.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Compozy-Client-Token", "transport-test-token")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	var opened contract.CmdPaletteViewSessionOpenResponse
	if response.Code != http.StatusOK {
		t.Fatalf("open status = %d, body = %q", response.Code, response.Body)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.ViewSession == "" || opened.StreamToken == "" || opened.FirstFrame.Payload == nil {
		t.Fatalf("open result = %+v, want authenticated view session and initial payload", opened)
	}
	return opened
}

func publishTransportFrame(
	t *testing.T, ctx context.Context, service *cmdpalette.Service, token cmdpalette.SessionToken, revision int,
) {
	t.Helper()
	frame := cmdpalette.ViewFrame{
		ViewSession: token.ViewSession, Revision: fmt.Sprint(revision), Payload: transportViewPayload(),
	}
	if err := service.PublishFrame(ctx, token, frame); err != nil {
		t.Fatalf("publish revision %d: %v", revision, err)
	}
}

type pausedViewStream struct {
	*httptest.ResponseRecorder
	ctx     context.Context
	ready   chan struct{}
	resume  chan struct{}
	flushes chan string
	offset  int
}

var _ http.Flusher = (*pausedViewStream)(nil)

func (w *pausedViewStream) Flush() {
	if !w.Flushed {
		close(w.ready)
		select {
		case <-w.resume:
		case <-w.ctx.Done():
		}
	}
	w.ResponseRecorder.Flush()
	if w.Body.Len() == w.offset {
		return
	}
	select {
	case w.flushes <- string(w.Body.Bytes()[w.offset:]):
		w.offset = w.Body.Len()
	case <-w.ctx.Done():
	}
}

func awaitViewStream(t *testing.T, ctx context.Context, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatalf("view stream synchronization: %v", ctx.Err())
	}
}

func (w *pausedViewStream) readFrame(ctx context.Context, t *testing.T) cmdpalette.ViewFrame {
	t.Helper()
	for {
		select {
		case chunk := <-w.flushes:
			records := testutil.ParseSSE(t, chunk)
			if len(records) == 0 {
				continue
			}
			if len(records) != 1 || records[0].Event != "cmd_palette.view.frame" {
				t.Fatalf("unexpected view stream records: %+v", records)
			}
			var frame cmdpalette.ViewFrame
			testutil.DecodeSSEData(t, records[0], &frame)
			if frame.ViewSession == "" {
				t.Fatal("view frame has no session")
			}
			return frame
		case <-ctx.Done():
			t.Fatalf("read view stream frame: %v", ctx.Err())
		}
	}
}

func newViewTransportService(t *testing.T) *cmdpalette.Service {
	t.Helper()
	fixture := viewTransportFixture{}
	service, err := cmdpalette.NewRegistry(
		[]cmdpalette.ProviderRegistration{{
			Source: cmdpalette.Source{Kind: cmdpalette.SourceKindExtension, Extension: "notes"}, Provider: fixture,
		}},
		fixture, nil, fixture,
		cmdpalette.WithViewProviders([]cmdpalette.ViewProviderRegistration{{
			Descriptor: cmdpalette.ViewDescriptor{
				ID:        "ext.notes.browser",
				Title:     "Notes",
				Kind:      cmdpalette.ViewKindList,
				Program:   true,
				Extension: "notes",
			},
			Provider: fixture,
		}}),
		cmdpalette.WithViewProgramProvider(fixture),
	)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

type viewTransportFixture struct{}

func (viewTransportFixture) ProvideCommands(
	context.Context,
	cmdpalette.CatalogRequest,
) ([]cmdpalette.Descriptor, error) {
	return nil, nil
}

func (viewTransportFixture) AttachedClients(context.Context, cmdpalette.ProfileLens, cmdpalette.WorkspaceID) (
	[]cmdpalette.Client, error,
) {
	return []cmdpalette.Client{{ID: "transport-test-client"}}, nil
}

func (f viewTransportFixture) Clients(
	ctx context.Context,
	lens cmdpalette.ProfileLens,
	workspace cmdpalette.WorkspaceID,
) (
	[]cmdpalette.Client, error,
) {
	return f.AttachedClients(ctx, lens, workspace)
}

func (viewTransportFixture) Context(
	context.Context,
	cmdpalette.ProfileLens,
	cmdpalette.WorkspaceID,
	cmdpalette.ClientID,
) (
	cmdpalette.ContextSnapshot, error,
) {
	return cmdpalette.ContextSnapshot{}, errors.New("unexpected client context request")
}

func (viewTransportFixture) Authorize(
	_ context.Context,
	_ cmdpalette.ProfileLens,
	workspace cmdpalette.WorkspaceID,
	client cmdpalette.ClientID,
	token string,
) error {
	if workspace != "workspace-canonical" || client != "transport-test-client" || token != "transport-test-token" {
		return cmdpalette.ErrClientUnauthorized
	}
	return nil
}

func (viewTransportFixture) ExecuteAction(
	context.Context,
	cmdpalette.ExecutionRequest,
) (cmdpalette.ExecutionResult, error) {
	return cmdpalette.ExecutionResult{}, errors.New("unexpected palette action")
}

func (viewTransportFixture) OpenSource(context.Context, cmdpalette.ProfileLens, cmdpalette.WorkspaceID, string) (
	cmdpalette.ViewPayload, error,
) {
	return cmdpalette.ViewPayload{}, errors.New("unexpected declarative view")
}

func (viewTransportFixture) OpenProgram(_ context.Context, _ string, request cmdpalette.ViewOpenRequest) (
	cmdpalette.ViewFrame, uint64, error,
) {
	return cmdpalette.ViewFrame{
		ViewSession: request.ViewSession, Revision: "initial", Payload: transportViewPayload(),
	}, 1, nil
}

func (viewTransportFixture) HandleProgramEvent(
	context.Context, cmdpalette.ProfileLens, cmdpalette.WorkspaceID, string, cmdpalette.ViewEvent,
) (*cmdpalette.ViewFrame, error) {
	return nil, errors.New("unexpected view event")
}

func (viewTransportFixture) CloseProgram(
	context.Context, cmdpalette.ProfileLens, cmdpalette.WorkspaceID, string, cmdpalette.ViewCloseRequest,
) error {
	return nil
}

func transportViewPayload() *cmdpalette.ViewPayload {
	return &cmdpalette.ViewPayload{
		View: cmdpalette.ViewContractVersion, Empty: &cmdpalette.EmptyState{Title: "No notes"},
	}
}
