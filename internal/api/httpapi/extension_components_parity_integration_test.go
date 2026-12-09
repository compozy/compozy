//go:build integration && !windows

package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcriptblock"
)

func TestExtensionComponentsTransportParity(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should match catalog, preview, and session library over HTTP and UDS [IT-016]",
		func(t *testing.T) {
			t.Parallel()
			h := e2e.StartTranscriptComponentHarness(t, e2e.MockAgentSpec{
				FixturePath:  transportMockFixturePath(t, "permission_env_fixture.json"),
				FixtureAgent: "approver",
				AgentName:    transportApprovalAgentName,
			})
			workspace, err := h.ResolveWorkspace(t.Context(), h.WorkspaceRoot)
			if err != nil {
				t.Fatal(err)
			}
			const componentsPath = "/api/extensions/components"
			query := url.Values{"extension": {e2e.TranscriptFixtureName}, "workspace": {workspace.ID}}
			list := matchingComponentResponses(t, h, http.MethodGet, componentsPath+"?"+query.Encode(), nil)
			var response contract.ExtensionComponentsResponse
			if err := json.Unmarshal(list, &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Components) != 1 || response.Components[0].ID != e2e.TranscriptFixtureID ||
				response.Components[0].Status != contract.ExtensionComponentOK {
				t.Fatalf("component list = %s", list)
			}

			const renderPath = "/api/extensions/components/render"
			preview := matchingComponentResponses(
				t,
				h,
				http.MethodPost,
				renderPath,
				contract.RenderExtensionComponentRequest{
					Component: e2e.TranscriptFixtureID,
					Props:     json.RawMessage(`{"title":"Preview through both transports"}`),
					Workspace: workspace.ID,
				},
			)
			var rendered contract.RenderExtensionComponentResponse
			if err := json.Unmarshal(preview, &rendered); err != nil {
				t.Fatal(err)
			}
			block, err := json.Marshal(rendered.Block)
			if err != nil {
				t.Fatal(err)
			}
			if rendered.Component != e2e.TranscriptFixtureID || rendered.Block.Root.Type != transcriptblock.NodeCard ||
				rendered.Nodes != 2 || rendered.Bytes != len(block) || rendered.Block.Footer != "" {
				t.Fatalf("component preview = %s", preview)
			}

			created, err := h.CreateSession(t.Context(), contract.CreateSessionRequest{
				Workspace: workspace.ID, AgentName: transportApprovalAgentName,
			})
			if err != nil {
				t.Fatal(err)
			}
			library := matchingComponentResponses(t, h, http.MethodGet,
				"/api/sessions/"+url.PathEscape(created.ID)+"/components/library", nil)
			assertComponentLibrary(t, library)
		},
	)
}

func assertComponentLibrary(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var library contract.SessionComponentLibraryResponse
	if err := json.Unmarshal(raw, &library); err != nil {
		t.Fatal(err)
	}
	const fixtureName = "Ext_Fixture_IssueCard"
	args := []string{"id", "title", "status", "assignee"}
	if library.Root != "Card" || len(library.Components) != 1 {
		t.Fatalf("library root and descriptors = %q, %+v", library.Root, library.Components)
	}
	descriptor := library.Components[0]
	if descriptor.ID != e2e.TranscriptFixtureID || descriptor.OpenUIName != fixtureName ||
		descriptor.Title != "Fixture issue" || descriptor.Status != contract.ExtensionComponentOK ||
		descriptor.Live || !slices.Equal(descriptor.Args, args) {
		t.Fatalf("library descriptor = %+v", descriptor)
	}
	var schema struct {
		Defs map[string]struct {
			Properties json.RawMessage `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(library.LibrarySchema, &schema); err != nil {
		t.Fatal(err)
	}
	const ordered = `{"id":{"type":"string"},"title":{"type":"string"},"status":{"type":"string"},"assignee":{"type":"string"}}`
	if len(schema.Defs[library.Root].Properties) == 0 || string(schema.Defs[fixtureName].Properties) != ordered {
		t.Fatalf("library root or ordered argument schema is wrong: %s", library.LibrarySchema)
	}
}

func matchingComponentResponses(
	t *testing.T, h *e2e.RuntimeHarness, method, path string, request any,
) json.RawMessage {
	t.Helper()
	var body []byte
	if request != nil {
		var err error
		body, err = json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
	}
	httpReply := mustHTTPRequest(t, h.HTTPClient, method, h.HTTPURL(path), body, nil)
	httpResponse := readAndCloseHTTPBody(t, httpReply)
	udsReply := mustHTTPRequest(t, h.UDSClient, method, h.UDSURL(path), body, nil)
	udsResponse := readAndCloseHTTPBody(t, udsReply)
	if httpReply.StatusCode != http.StatusOK || udsReply.StatusCode != http.StatusOK {
		t.Fatalf("HTTP status %d: %s; UDS status %d: %s",
			httpReply.StatusCode, httpResponse, udsReply.StatusCode, udsResponse)
	}
	if !bytes.Equal(httpResponse, udsResponse) {
		t.Fatalf("HTTP %s differs from UDS %s", httpResponse, udsResponse)
	}
	return httpResponse
}
