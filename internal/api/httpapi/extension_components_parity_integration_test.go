//go:build integration && !windows

package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcriptblock"
)

func TestExtensionComponentsTransportParity(t *testing.T) {
	t.Parallel()
	t.Run("Should list and preview the same component over HTTP and UDS", func(t *testing.T) {
		t.Parallel()
		h := e2e.StartTranscriptComponentHarness(t)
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
	})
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
