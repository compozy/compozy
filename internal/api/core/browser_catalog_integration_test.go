//go:build integration

package core_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser"
)

func TestBrowserCatalogTransports(t *testing.T) {
	t.Parallel()
	t.Run("Should resume across transports and reset on a different workspace or daemon", func(t *testing.T) {
		t.Parallel()
		m := browser.NewService(&browser.ServiceConfig{})
		defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
		origin := browserHTTP(t, m)
		httpClient := &http.Client{Timeout: 5 * time.Second}
		socket := browserSocket(t, m)
		const path = "/api/browsers/catalog-stream?workspace_id="
		read := func(client *http.Client, base, last string, expected ...string) string {
			t.Helper()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base, nil)
			browserCheck(t, err)
			req.Header.Set("Last-Event-ID", last)
			resp, err := client.Do(req)
			browserCheck(t, err)
			defer func() { browserCheck(t, resp.Body.Close()) }()
			if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
				t.Fatal(resp.Status, resp.Header)
			}
			reader := bufio.NewReader(resp.Body)
			var cursor string
			for _, want := range expected {
				id, err := reader.ReadString('\n')
				browserCheck(t, err)
				name, err := reader.ReadString('\n')
				browserCheck(t, err)
				data, err := reader.ReadString('\n')
				browserCheck(t, err)
				blank, err := reader.ReadString('\n')
				browserCheck(t, err)
				if !strings.HasPrefix(id, "id: ") || name != "event: "+want+"\n" || blank != "\n" {
					t.Fatal(id, name, data)
				}
				var body struct {
					Catalog browser.CatalogCursor `json:"catalog"`
				}
				browserCheck(t, json.Unmarshal([]byte(strings.TrimPrefix(data, "data: ")), &body))
				cursor = strings.TrimSpace(strings.TrimPrefix(id, "id: "))
				if body.Catalog.Epoch == "" || cursor == "" {
					t.Fatal(data, cursor)
				}
			}
			return cursor
		}
		first := read(httpClient, origin+path+"ws", "", "ready")
		if got := read(socket, "http://localhost"+path+"ws", first, "ready"); got != first {
			t.Fatal(got, first)
		}
		if got := read(socket, "http://localhost"+path+"other", first, "reset", "ready"); got == first {
			t.Fatal("workspace did not change the cursor")
		}
		restarted := browser.NewService(&browser.ServiceConfig{})
		defer func() { browserCheck(t, restarted.Shutdown(context.WithoutCancel(t.Context()))) }()
		if got := read(httpClient, browserHTTP(t, restarted)+path+"ws", first, "reset", "ready"); got == first {
			t.Fatal("daemon restart did not change the cursor")
		}
	})
}
