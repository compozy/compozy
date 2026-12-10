//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/cmdpalette"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestNativeSessionPanels(t *testing.T) {
	t.Parallel()
	t.Run("Should return the canonical list and read results [IT-023]", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{ID: "lead", ProfileID: store.DefaultProfileID, WorkspaceID: "workspace",
			Annotation: &store.SessionAnnotation{Namespace: "swarm", Kind: "lead"}}
		sessions := &nativeCmdPaletteSessionStub{info: info}
		service := sessionpanel.New(sessions.Status,
			func(string, cmdpalette.ProfileLens) ([]sessionpanel.Contribution, error) {
				return []sessionpanel.Contribution{{
					Extension: "swarm", Healthy: true,
					Manifest: protocol.SessionPanelManifest{
						ID: "main", Title: "Swarm", Icon: "network",
						Source: protocol.PanelSource{Tool: "ext__swarm__read"},
						Activation: &protocol.PanelActivation{Annotation: protocol.PanelAnnotationMatch{
							Namespace: "swarm", Kinds: []string{"lead"},
						}},
					},
				}}, nil
			}, nil, nativePanelToolFixture{}, nil, nil)
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Sessions: sessions, SessionPanels: func() *sessionpanel.Service { return service },
			Workspaces: &nativeCmdPaletteWorkspaceStub{resolved: map[string]string{"workspace": "workspace"}},
		}}
		bindings := native.sessionPanelBindings()
		scope := toolspkg.Scope{WorkspaceID: "workspace", ProfileID: store.DefaultProfileID}
		list, err := bindings[toolspkg.ToolIDSessionPanelList].call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionPanelList, Input: json.RawMessage(`{"session_id":"lead"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		var panels sessionpanel.PanelListResponse
		if err := json.Unmarshal(list.Structured, &panels); err != nil || len(panels.Panels) != 1 ||
			panels.Panels[0].ID != "ext.swarm.main" {
			t.Fatalf("list = %s, %v", list.Structured, err)
		}
		read, err := bindings[toolspkg.ToolIDSessionPanelRead].call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionPanelRead,
			Input: json.RawMessage(
				`{"session_id":"lead","panel":"ext.swarm.main","tab":"messages","after":120,"limit":50}`,
			),
		})
		if err != nil {
			t.Fatal(err)
		}
		var panel sessionpanel.PanelReadResponse
		if err := json.Unmarshal(read.Structured, &panel); err != nil || panel.Tree == nil ||
			panel.Revision == "" || panel.Text != "Messages" || !panel.More {
			t.Fatalf("read = %s, %v", read.Structured, err)
		}
	})
}

type nativePanelToolFixture struct{ toolspkg.Registry }

func (nativePanelToolFixture) Call(
	_ context.Context, _ toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return toolspkg.ToolResult{Structured: json.RawMessage(
		`{"tree":{"blocks":[{"type":"empty","text":"Messages"}]},"more":true}`,
	)}, nil
}
