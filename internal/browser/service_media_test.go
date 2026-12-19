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
	}
	return p.servicePage.Call(ctx, sid, epoch, method, params, out)
}

func TestBrowserMediaEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should invalidate a verified PDF on navigation and revoke a private download on close", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		page := new(mediaPage)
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
			`{"requestId":"file","responseStatusCode":200,`+
				`"responseHeaders":[{"name":"Content-Disposition","value":"attachment; filename=note.txt"}]}`,
		)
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
