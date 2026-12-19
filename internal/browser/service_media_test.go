package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

type mediaPage struct {
	servicePage
	body          string
	closedStreams int
	resolved      chan string
}

func (p *mediaPage) Call(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
	switch method {
	case "Page.getFrameTree":
		return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"main"}}}`), out)
	case "Fetch.takeResponseBodyAsStream":
		return json.Unmarshal([]byte(`{"stream":"handle"}`), out)
	case "IO.read":
		return json.Unmarshal(
			[]byte(`{"base64Encoded":true,"eof":true,"data":"`+base64.StdEncoding.EncodeToString([]byte(p.body))+`"}`),
			out,
		)
	case "IO.close":
		p.closedStreams++
	case "Fetch.fulfillRequest", "Fetch.failRequest":
		if p.resolved != nil {
			p.resolved <- method
			return nil
		}
	}
	return p.servicePage.Call(ctx, sid, epoch, method, params, out)
}

func TestBrowserMediaEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should follow the operator theme only with System appearance", func(t *testing.T) {
		t.Parallel()
		var schemes []string
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, _ any) error {
			if method != "Emulation.setEmulatedMedia" {
				t.Fatalf("unexpected method %s", method)
			}
			args, ok := params.(map[string]any)
			if !ok {
				t.Fatal(params)
			}
			features, ok := args["features"].([]map[string]string)
			if !ok || len(features) != 1 || features[0][fieldName] != "prefers-color-scheme" {
				t.Fatal(params)
			}
			schemes = append(schemes, features[0][fieldValue])
			return nil
		}}
		s := testInputStream(t, AttachOperate, page)
		s.tab.hub.viewers[s.viewer] = struct{}{}
		s.tab.info.Scale = 1
		s.tab.info.ColorScheme = systemColorScheme
		for _, theme := range []string{"dark", "light"} {
			requireOK(
				t,
				s.setDisplay(t.Context(), displayRequest{DPR: 1, CSSWidth: 1280, CSSHeight: 800, Theme: theme}),
			)
		}
		requireOK(t, s.tab.setAppearance(t.Context(), 1, "dark", nil))
		requireOK(t, s.setDisplay(t.Context(), displayRequest{DPR: 1, CSSWidth: 1280, CSSHeight: 800, Theme: "dark"}))
		if strings.Join(schemes, ",") != "dark,light,dark" {
			t.Fatal(schemes)
		}
	})
	t.Run("Should finish input after the dialog answer cancels its caller", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		tab := &liveTab{control: NewSessionControl(fenceDriver{}), hub: &StreamHub{}}
		tab.media.life = t.Context()
		tab.info.PendingDialog = &Dialog{Type: "confirm"}
		tab.deferDialogRelease("", 1, cdpDispatchKeyEvent, map[string]any{fieldType: cdpKeyDown, fieldKey: "Enter"})
		var released bool
		tab.driver = mockPage{call: func(work context.Context, _ string, epoch uint64, method string, _, _ any) error {
			if method == "Page.handleJavaScriptDialog" {
				_, err := tab.mediaEvent(work, CDPEvent{Method: "Page.javascriptDialogClosed", Params: []byte("{}")})
				cancel()
				return err
			}
			_, bounded := work.Deadline()
			released = method == cdpDispatchKeyEvent && epoch == 1 && bounded
			return work.Err()
		}}
		requireOK(t, tab.answerDialog(ctx, Actor{Kind: ActorHuman}, 1, DialogAnswer{Accept: true}))
		if !released {
			t.Fatal("The page did not receive the pending key release within a bounded cleanup.")
		}
	})
	t.Run("Should drain held inputs after a failed dialog release", func(t *testing.T) {
		t.Parallel()
		var drained uint64
		tab := &liveTab{control: NewSessionControl(fenceDriver{fence: func(ctx context.Context, epoch uint64) error {
			drained = epoch
			return ctx.Err()
		}})}
		tab.media.life = t.Context()
		tab.driver = &servicePage{fail: cdpDispatchKeyEvent}
		tab.info.PendingDialog = &Dialog{Type: "confirm"}
		tab.deferDialogRelease("", 1, cdpDispatchKeyEvent, map[string]any{fieldType: cdpKeyDown, fieldKey: "Enter"})
		if err := tab.answerDialog(
			t.Context(),
			Actor{Kind: ActorHuman},
			1,
			DialogAnswer{},
		); err == nil ||
			drained != 2 {
			t.Fatalf("dialog release error = %v, drain epoch = %d", err, drained)
		}
	})
	t.Run("Should continue attachment responses for all subresources", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"Image", "Media", "Stylesheet", "Font", "Script", "XHR", "Fetch", "Other", ""} {
			page := new(servicePage)
			tab := &liveTab{driver: page}
			params := `{"requestId":"asset","resourceType":"` + kind + `","responseStatusCode":200,` +
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment; filename=asset.avif"},` +
				`{"name":"Content-Type","value":"application/octet-stream"}]}`
			handled, err := tab.mediaResponse(t.Context(), CDPEvent{Params: json.RawMessage(params)})
			requireOK(t, err)
			if !handled || len(page.methods) != 1 || page.methods[0] != "Fetch.continueRequest" {
				t.Fatalf("resource %q, handled = %t, calls = %v", kind, handled, page.methods)
			}
		}
	})
	t.Run("Should handle dialogs during a download and abort the stream once on close", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		life, stop := context.WithCancel(ctx)
		defer stop()
		reading := make(chan struct{})
		var closed, failed, fulfilled int
		page := mockPage{
			PageDriver: new(servicePage),
			call: func(ctx context.Context, _ string, _ uint64, method string, _, out any) error {
				switch method {
				case "Fetch.takeResponseBodyAsStream":
					return json.Unmarshal([]byte(`{"stream":"slow"}`), out)
				case "IO.read":
					close(reading)
					<-ctx.Done()
					return ctx.Err()
				case "IO.close":
					closed++
				case "Fetch.failRequest":
					failed++
				case "Fetch.fulfillRequest":
					fulfilled++
				}
				return nil
			},
		}
		tab := &liveTab{driver: page, control: NewSessionControl(page)}
		tab.hub = NewStreamHub("p", "ws", "tab", NewAttachTickets(), tab.control)
		tab.profile.Ephemeral = true
		tab.media.life = life
		tab.cancel = stop
		requireOK(t, tab.handle(life, ServiceConfig{}, CDPEvent{Method: cdpFetchRequestPaused, Params: []byte(
			`{"requestId":"file","resourceType":"Document","responseStatusCode":200,` +
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment"}]}`,
		)}))
		select {
		case <-reading:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		requireOK(t, tab.handle(life, ServiceConfig{}, CDPEvent{
			Method: "Page.javascriptDialogOpening", Params: []byte(`{"type":"alert","message":"Ready"}`),
		}))
		if tab.snapshot().PendingDialog == nil || ctx.Err() != nil {
			t.Fatal("The download blocked the dialog.")
		}
		requireOK(t, tab.stopDriver(ctx))
		if closed != 1 || failed != 1 || fulfilled != 0 || tab.media.download != nil {
			t.Fatalf("closed = %d, failed = %d, fulfilled = %d", closed, failed, fulfilled)
		}
	})
	t.Run("Should invalidate a verified PDF on navigation and revoke a private download on close", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := &mediaPage{resolved: make(chan string, 2)}
		waitForDownload := func() {
			t.Helper()
			select {
			case method := <-page.resolved:
				if method != "Fetch.fulfillRequest" {
					t.Fatalf("response = %s", method)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("The browser did not resolve the download.")
			}
		}
		m := NewService(
			ServiceConfig{OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }},
		)
		defer func() { requireOK(t, m.Shutdown(ctx)) }()
		a := Actor{Kind: ActorHuman, ID: "operator", WorkspaceID: "ws", ProfileID: "profile", IsOperator: true}
		tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
		requireOK(t, err)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		event := func(method, params string) {
			t.Helper()
			requireOK(t, live.handle(ctx, m.cfg, CDPEvent{Method: method, Params: json.RawMessage(params)}))
		}
		page.body = "%PDF-1.4"
		event(
			"Fetch.requestPaused",
			`{"requestId":"child","resourceType":"Document","frameId":"child","responseStatusCode":200,`+
				`"responseHeaders":[{"name":"Content-Type","value":"application/pdf"}]}`,
		)
		if live.media.pdf.id != "" || page.closedStreams != 0 {
			t.Fatal("A child frame supplied the main PDF.")
		}
		event(
			"Fetch.requestPaused",
			`{"requestId":"pdf","resourceType":"Document","frameId":"main","responseStatusCode":200,"request":{"url":"https://example.com/receipt.pdf"},`+
				`"responseHeaders":[{"name":"Content-Type","value":"application/pdf"}]}`,
		)
		waitForDownload()
		window := wire.NewFrameWindow(nil)
		requireOK(t, live.replayMedia(&Viewer{window: window}))
		messages, err := window.Flush(time.Now())
		requireOK(t, err)
		if len(messages) != 1 {
			t.Fatalf("replayed notices = %d", len(messages))
		}
		var notice mediaNotice
		requireOK(t, json.Unmarshal(messages[0].Data, &notice))
		if notice.Name != "receipt.pdf" || notice.DocumentID != live.media.pdf.id {
			t.Fatalf("replayed receipt = %+v", notice)
		}
		id := notice.DocumentID
		doc, err := m.PDF(ctx, a, tab.TabID, id)
		requireOK(t, err)
		data, err := io.ReadAll(doc.Content)
		requireOK(t, err)
		if string(data) != page.body || doc.ContentSecurityPolicy != "sandbox" {
			t.Fatalf("unexpected PDF %q", data)
		}
		event("Page.frameNavigated", `{"frame":{"id":"main","url":"https://example.com"}}`)
		_, err = m.PDF(ctx, a, tab.TabID, id)
		requireCode(t, err, ErrorCodePermissionDenied)
		page.body = "private"
		event(
			"Fetch.requestPaused",
			`{"requestId":"file","resourceType":"Document","frameId":"child","responseStatusCode":200,`+
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment; filename=note.txt"}]}`,
		)
		waitForDownload()
		f, err := m.Download(ctx, a, tab.TabID, live.media.latest.DownloadID)
		requireOK(t, err)
		defer func() { requireOK(t, f.Body.Close()) }()
		if page.closedStreams != 2 || f.Bytes != 7 || f.Filename != "note.txt" {
			t.Fatalf("streams = %d, file = %+v", page.closedStreams, f)
		}
		requireOK(t, m.Close(ctx, a, tab.TabID))
		if _, err := io.ReadAll(f.Body); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("private download after close = %v", err)
		}
	})
	t.Run("Should reject excess files before publishing a staged upload", func(t *testing.T) {
		t.Parallel()
		staged := 0
		next := func() (UploadFile, error) {
			return UploadFile{Name: "data", Size: -1, Content: strings.NewReader("value")}, nil
		}
		err := streamUploadFiles(t.Context(), true, next, func(fn string, _ ...string) error {
			if fn == finishUploadFile {
				staged++
			}
			return nil
		})
		requireCode(t, err, ErrorCodeResultTooLarge)
		if staged != MaxUploadFiles {
			t.Fatalf("staged files = %d", staged)
		}
	})
	t.Run(
		"Should reject a forged target and clear the annotation when the operating viewer disconnects",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m := NewService(
				ServiceConfig{
					OpenPage: func(context.Context, headless.Profile) (PageDriver, error) { return new(mediaPage), nil },
				},
			)
			defer func() { requireOK(t, m.Shutdown(ctx)) }()
			a := Actor{Kind: ActorHuman, ID: "operator", WorkspaceID: "ws", ProfileID: "profile", IsOperator: true}
			tab, err := m.Open(ctx, a, OpenRequest{Ephemeral: true})
			requireOK(t, err)
			s, err := m.StartAnnotation(ctx, a, tab.TabID)
			requireOK(t, err)
			input, err := json.Marshal(
				MediaPreview{
					Session:  s.ID,
					TargetID: "other",
					Property: "color",
					Value:    "red",
				},
			)
			requireOK(t, err)
			_, err = m.Execute(ctx, a, "style-preview", tab.TabID, input)
			requireCode(t, err, ErrorCodeStaleRef)
			input, err = json.Marshal(
				MediaCommit{Session: s.ID, TargetSession: "session"},
			)
			requireOK(t, err)
			_, err = m.Execute(ctx, a, "annotation-commit", tab.TabID, input)
			requireCode(t, err, ErrorCodeIncognitoPersistenceDenied)
			live, err := m.lookup(ctx, a, tab.TabID)
			requireOK(t, err)
			requireOK(t, live.disconnectMedia(&Viewer{mode: AttachOperate, actor: a}))
			if live.snapshot().Control.Annotating {
				t.Fatal("The disconnected viewer retained the annotation lock.")
			}
		},
	)
}
