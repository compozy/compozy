package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

type mediaSessionLookup struct{ SessionManager }

type appliedBrowserAction struct {
	core.BrowserService
	calls int
}

func (s *appliedBrowserAction) Execute(_ context.Context, _ browser.Actor, op, id string, _ []byte) (any, error) {
	s.calls++
	if op != "act" || id != "tab" {
		return nil, &browser.Error{Code: browser.ErrorCodeInvalidRequest}
	}
	return browser.UnrecordedResult{
		Result:  browser.ActResult{TabID: id, Action: "click", OK: true, Outcome: "applied_unrecorded"},
		Warning: browser.JournalWarning{Code: "applied_unrecorded"},
	}, nil
}

func (mediaSessionLookup) Status(context.Context, string) (*session.Info, error) {
	return &session.Info{ID: "sess_test", ProfileID: "p", WorkspaceID: "ws"}, nil
}

func TestBrowserMediaAttachments(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve an applied action and its nonretryable warning in the native result", func(t *testing.T) {
		t.Parallel()
		service := new(appliedBrowserAction)
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{Browser: func() core.BrowserService { return service }}}
		scope := tools.Scope{Operator: true, ProfileID: "profile", WorkspaceID: "workspace"}
		got, err := n.browserCall(t.Context(), scope, tools.CallRequest{
			ToolID: tools.ToolIDBrowserAct,
			Input:  json.RawMessage(`{"tab_id":"tab","action":"click","selector":"button"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			browser.ActResult
			Warning struct {
				Code      string `json:"code"`
				Retryable *bool  `json:"retryable"`
			} `json:"journal_warning"`
		}
		if err := json.Unmarshal(got.Structured, &payload); err != nil {
			t.Fatal(err)
		}
		if service.calls != 1 || !payload.OK || payload.Outcome != "applied_unrecorded" ||
			payload.Warning.Code != "applied_unrecorded" || payload.Warning.Retryable == nil || *payload.Warning.Retryable {
			t.Fatalf("calls = %d, result = %s", service.calls, got.Structured)
		}
	})
	t.Run("Should prohibit a retry when a browser action can have an effect", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			code                       browser.ErrorCode
			phase                      string
			mutating, committed, retry bool
		}{
			{browser.ErrorCodePermissionDenied, "validate", true, false, false},
			{browser.ErrorCodeStaleRef, "execute", true, false, true},
			{browser.ErrorCodeControlHuman, "execute", true, false, false},
			{browser.ErrorCodeTabLimitReached, "execute", true, false, false},
			{browser.ErrorCodeNoFileChooser, "execute", true, false, false},
			{browser.ErrorCodeProfileRuntimeConflict, "execute", true, false, false},
			{browser.ErrorCodeLoginRemovalPending, "execute", true, false, false},
			{browser.ErrorCodeSecretOriginMismatch, "execute", true, false, false},
			{browser.ErrorCodeTimeout, "execute", true, true, false},
			{browser.ErrorCodeTimeout, "execute", false, false, true},
			{browser.ErrorCodeControlLost, "execute", true, true, false},
			{"browser_failed", "result", true, true, false},
		} {
			original := &browser.Error{Code: tc.code}
			id := tools.ToolIDBrowserAct
			if !tc.mutating {
				id = tools.ToolIDBrowserGet
			}
			err := core.NativeToolError(id, browserNativeError(id, tc.phase, original))
			got := core.ToolErrorResponseForError(err, core.StatusForToolError(err), true).Error
			if got.Code != tools.ErrorCode(tc.code) || got.Retryable != tc.retry || got.PartialResult == nil ||
				original.Retryable != nil || original.EffectMayHaveCommitted != nil {
				t.Fatalf("failure for %s = %+v", tc.code, got)
			}
			details, err := json.Marshal(got.Details)
			if err != nil {
				t.Fatal(err)
			}
			for _, data := range [][]byte{details, got.PartialResult.Structured} {
				var result browser.Error
				if err := json.Unmarshal(data, &result); err != nil {
					t.Fatal(err)
				}
				if result.Phase != tc.phase || result.Retryable == nil || *result.Retryable != tc.retry ||
					result.EffectMayHaveCommitted == nil || *result.EffectMayHaveCommitted != tc.committed {
					t.Fatalf("failure for %s = %s", tc.code, data)
				}
			}
		}
	})
	t.Run("Should store one content-addressed PNG only in its target session scope", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		store, err := attachments.OpenFilesystemAttachmentStore(ctx, attachments.FilesystemStoreConfig{
			Root:      t.TempDir(),
			Retention: attachments.AttachmentRetention{MaxAge: time.Hour, MaxCount: 10, MaxBytes: 1 << 20},
			Limits:    attachments.StoreLimits{MaxFileBytes: 1 << 20, AllowedMIME: []string{"image/png"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{sessions: mediaSessionLookup{}, sessionAttachments: store}
		cfg := browser.ServiceConfig{}
		state.configureMedia(&cfg)
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
			t.Fatal(err)
		}
		put := func(p, ws, id string) (string, error) {
			return cfg.Media.Attachments.StorePNG(ctx, p, ws, id, "annotation.png", buf.Bytes())
		}
		for _, scope := range [][3]string{{"p", "other", "sess_test"}, {"other", "ws", "sess_test"}, {"p", "ws", "sess_other"}} {
			if _, err := put(scope[0], scope[1], scope[2]); err == nil {
				t.Fatalf("accepted scope %v", scope)
			}
		}
		id, err := put("p", "ws", "sess_test")
		if err != nil {
			t.Fatal(err)
		}
		again, err := put("p", "ws", "sess_test")
		if err != nil || id != again || !strings.HasPrefix(id, "att_") {
			t.Fatalf("attachment IDs %q, %q, error %v", id, again, err)
		}
		meta, err := store.Stat(ctx, "ws", "sess_test", id)
		if err != nil || meta.MIMEType != "image/png" || meta.Width != 8 {
			t.Fatalf("metadata = %+v, error %v", meta, err)
		}
	})
}
