//go:build integration

package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

func TestBrowserProtectedFill(t *testing.T) {
	t.Parallel()
	t.Run("Should verify the actual Chromium receiver before reading the secret", func(t *testing.T) {
		t.Parallel()
		m, a, db := chromiumService(t)
		ctx := t.Context()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!doctype html><input id="redirect" onfocus="document.querySelector('#target').focus()">
 <input id="target" oninput="document.querySelector('output').textContent=this.value"><output></output>`)
		}))
		defer server.Close()
		_, fixture, _, req, _ := vaultSetup()
		fixture.policy.ProfileID = a.ProfileID
		fixture.policy.WorkspaceID = a.WorkspaceID
		fixture.policy.AllowedOrigins = []string{server.URL}
		m.cfg.Login.Policy = VaultPolicy{Store: fixture}
		m.cfg.Login.Reader = fixture
		m.cfg.Login.RestoreValue = fixture.RestoreValue
		tab, err := m.Open(ctx, a, OpenRequest{URL: server.URL})
		requireOK(t, err)
		req.Selector = "#redirect"
		_, err = m.Act(ctx, a, tab.TabID, req)
		requireCode(t, err, ErrorCodeSecretOriginMismatch)
		if fixture.reads != 0 {
			t.Fatal("The redirected input caused a Vault read.")
		}
		req.Selector = "#target"
		_, err = m.Act(ctx, a, tab.TabID, req)
		requireOK(t, err)
		if fixture.reads != 1 {
			t.Fatal("The authorized field did not receive one fill.")
		}
		_, err = m.Evaluate(
			ctx,
			a,
			tab.TabID,
			EvaluateRequest{Expression: "btoa(document.querySelector('#target').value)"},
		)
		requireCode(t, err, ErrorCodeTabTaintedEvaluateDenied)
		live, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		page, err := live.metadata(ctx)
		requireOK(t, err)
		if strings.Contains(page.VisibleText, "fixture value") || !strings.Contains(page.VisibleText, redacted) {
			t.Fatal("The reflected value was not masked.")
		}
		row, err := sqlcgen.New(db.DB()).
			GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ID: tab.TabID, ProfileID: a.ProfileID})
		requireOK(t, err)
		if row.VaultTainted != 1 {
			t.Fatal("The profile did not persist taint.")
		}
		requireOK(t, m.closeMatching(ctx, func(t *liveTab) bool { return t.id == tab.TabID }, false))
		requireOK(t, m.RestoreWorkspace(ctx, a, map[string]bool{tab.TabID: true}, nil))
		restored, err := m.lookup(ctx, a, tab.TabID)
		requireOK(t, err)
		if !restored.snapshot().VaultTainted || restored.values.Scrub("fixture value") != redacted {
			t.Fatal("The restored tab lost its protection.")
		}
	})
}
