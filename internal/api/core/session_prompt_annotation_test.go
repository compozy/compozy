package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

func TestCoreBrowserAnnotationDispatch(t *testing.T) {
	for _, action := range []string{"prompt", "steer"} {
		t.Run("Should admit annotation-only "+action+" input and count each crop once", func(t *testing.T) {
			// The handler fixture sets the process-wide Gin mode.
			var items []session.PromptBrowserAnnotation
			var refs []session.AttachmentMeta
			result := session.SendPromptResult{Status: "queued", MessageID: "feedback", QueueEntryID: "queue-id"}
			manager := &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{ID: id, WorkspaceID: "ws-workspace"}, nil
				},
				SendPromptFn: func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
					items, refs = opts.BrowserAnnotations, opts.Attachments
					return result, nil
				},
				SteerFn: func(_ context.Context, _ string, opts session.SteerPromptOpts) (session.SendPromptResult, error) {
					items, refs = opts.BrowserAnnotations, opts.Attachments
					return result, nil
				},
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			fixture.Handlers.Config.Session.Attachments.MaxFilesPerPrompt = 1
			fixture.Engine.POST("/workspaces/:workspace_id/sessions/:session_id/"+action, func(c *gin.Context) {
				if action == "prompt" {
					if dispatch, ok := fixture.Handlers.DispatchSessionPrompt(c); ok {
						fixture.Handlers.RespondPromptV1(c, dispatch)
					}
					return
				}
				if outcome, ok := fixture.Handlers.DispatchSessionSteer(c); ok {
					core.RespondPromptResult(c, outcome, false)
				}
			})
			id := "att_" + strings.Repeat("a", 64)
			path := "/workspaces/ws-workspace/sessions/sess-1/" + action
			send := func(first, second string, expect int) {
				t.Helper()
				payload, err := json.Marshal(map[string]any{
					"message_id": "feedback", "idempotency_key": "feedback-key",
					"browser_annotations": []contract.PromptBrowserAnnotation{
						{
							Kind:         "browser-annotation",
							ID:           "a",
							TabID:        "tab",
							Comment:      "Review this",
							AttachmentID: first,
						},
						{Kind: "browser-annotation", ID: "b", TabID: "tab", AttachmentID: second},
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				response := performRequest(t, fixture.Engine, http.MethodPost, path, payload)
				if response.Code != expect || response.Body.Len() == 0 {
					t.Fatalf("status=%d, body=%s", response.Code, response.Body.String())
				}
				if expect == http.StatusAccepted {
					var body contract.SendPromptResultResponse
					if err := json.Unmarshal(
						response.Body.Bytes(),
						&body,
					); err != nil ||
						body.Prompt.MessageID != "feedback" {
						t.Fatalf("response = %+v, %v", body, err)
					}
				} else if !strings.Contains(response.Body.String(), "error") {
					t.Fatalf("error = %s", response.Body.String())
				}
			}
			send("", "", http.StatusAccepted)
			if len(items) != 2 || items[0].Comment != "Review this" || len(refs) != 0 {
				t.Fatalf("text fallback = %+v, %+v", items, refs)
			}
			send(id, id, http.StatusAccepted)
			if len(items) != 2 || items[1].AttachmentID != id || len(refs) != 1 || refs[0].ID != id {
				t.Fatalf("linked crops = %+v, %+v", items, refs)
			}
			send(id, "att_"+strings.Repeat("b", 64), http.StatusBadRequest)
			send("invalid", "", http.StatusBadRequest)
		})
	}
}
