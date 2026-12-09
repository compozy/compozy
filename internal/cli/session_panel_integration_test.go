//go:build integration

package cli

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/sessionpanel"
)

func TestSessionPanelCLI(t *testing.T) {
	t.Parallel()
	t.Run("Should exit 1 with a structured panel-not-found response [IT-023]", func(t *testing.T) {
		t.Parallel()
		client := missingSessionPanelClient{profileAwareStubClient: newDefaultProfileTestClient(&stubClient{})}
		deps := newTestDeps(t, client)
		args := []string{"session", "panel", "read", "lead", "ext.missing.panel", "-o", "json"}
		_, _, err := executeRootCommand(t, deps, args...)
		if err == nil {
			t.Fatal("expected the missing panel error")
		}
		var stderr bytes.Buffer
		if code := writeExecutionError(&stderr, args, err); code != 1 ||
			!strings.Contains(stderr.String(), `"code":"panel_not_found"`) {
			t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
		}
	})
}

type missingSessionPanelClient struct{ *profileAwareStubClient }

func (missingSessionPanelClient) ListSessionPanels(
	context.Context, string,
) (sessionpanel.PanelListResponse, error) {
	return sessionpanel.PanelListResponse{}, fmt.Errorf("unexpected panel list")
}

func (missingSessionPanelClient) ReadSessionPanel(
	_ context.Context, id, panel string, _ sessionpanel.PanelReadQuery,
) (sessionpanel.PanelReadResponse, error) {
	body := fmt.Appendf(nil, `{"error":{"code":"panel_not_found","message":%q}}`,
		fmt.Sprintf("session %s has no panel %q", id, panel))
	return sessionpanel.PanelReadResponse{}, readAPIErrorBody(404, "404 Not Found", body)
}
