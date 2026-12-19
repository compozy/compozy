package daemon

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
)

type mediaSessionLookup struct{ SessionManager }

func (mediaSessionLookup) Status(context.Context, string) (*session.Info, error) {
	return &session.Info{ID: "sess_test", ProfileID: "p", WorkspaceID: "ws"}, nil
}

func TestBrowserMediaAttachments(t *testing.T) {
	t.Parallel()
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
			{browser.ErrorCodeTimeout, "execute", true, true, false},
			{browser.ErrorCodeTimeout, "execute", false, false, true},
			{browser.ErrorCodeControlLost, "execute", true, true, false},
			{"browser_failed", "result", true, true, false},
		} {
			original := &browser.Error{Code: tc.code}
			got := browserToolFailure(original, tc.phase, tc.mutating)
			if got.Phase != tc.phase || got.Code != tc.code || got.Retryable == nil || *got.Retryable != tc.retry ||
				got.EffectMayHaveCommitted == nil ||
				*got.EffectMayHaveCommitted != tc.committed ||
				original.Retryable != nil {
				t.Fatalf("failure for %s = %+v", tc.code, got)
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
