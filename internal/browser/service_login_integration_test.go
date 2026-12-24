//go:build integration

package browser

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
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
		row, err := db.GetBrowserTab(ctx, a.ProfileID, tab.TabID)
		requireOK(t, err)
		if !row.VaultTainted {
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

func TestStreamDuringProtectedFill(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	m, a, _ := chromiumService(t)
	release := make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		fmt.Fprint(w, `<!doctype html><style>body{background:white}</style><input id="target"><img src="/slow">`)
	}))
	defer site.Close()
	defer close(release)
	_, fixture, _, req, _ := vaultSetup()
	fixture.policy.ProfileID = a.ProfileID
	fixture.policy.WorkspaceID = a.WorkspaceID
	fixture.policy.AllowedOrigins = []string{site.URL}
	m.cfg.Login.Policy = VaultPolicy{Store: fixture}
	m.cfg.Login.Reader = fixture
	m.cfg.Login.RestoreValue = fixture.RestoreValue
	v, err := m.Open(ctx, a, OpenRequest{})
	requireOK(t, err)
	human := Actor{
		Kind:        ActorHuman,
		ID:          "operator",
		IsOperator:  true,
		ProfileID:   a.ProfileID,
		WorkspaceID: a.WorkspaceID,
	}
	ticket, err := m.MintAttachTicket(ctx, human, AttachBinding{a.ProfileID, a.WorkspaceID, v.TabID, AttachOperate})
	requireOK(t, err)
	s, err := m.Attach(ctx, human, v.TabID, ticket.Token, wire.NewFrameWindow(nil))
	requireOK(t, err)
	defer func() { requireOK(t, s.Close(ctx)) }()
	_, _, err = s.CaptureDelay(ctx)
	requireOK(t, err)
	_, err = m.Navigate(ctx, a, v.TabID, NavigateRequest{URL: site.URL, Readiness: "domcontentloaded"})
	requireOK(t, err)
	req.Selector = "#target"
	_, err = m.Act(ctx, a, v.TabID, req)
	requireOK(t, err)
	if !s.tab.snapshot().Loading || !s.tab.snapshot().VaultTainted {
		t.Fatal("missing taint during load")
	}
	requireOK(t, s.tab.until(ctx, func() (bool, error) {
		_, active, err := s.CaptureDelay(ctx)
		if err != nil || !active {
			return false, err
		}
		messages, err := s.Next(ctx, time.Now())
		for _, message := range messages {
			if !message.Binary || len(message.Data) == 0 {
				continue
			}
			img, err := jpeg.Decode(bytes.NewReader(message.Data))
			if err != nil {
				return false, err
			}
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					r, g, b, _ := img.At(x, y).RGBA()
					if r|g|b != 0 {
						t.Fatalf("page pixel at %d,%d", x, y)
					}
				}
			}
			return true, nil
		}
		return false, err
	}))
}
