//go:build integration

package udsapi

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/gin-gonic/gin"
)

// Invariant: HTTP and UDS expose identical history pages and content-free revisions.
// Owner: shared case routes; suite: TestUDSTransportCaseAccessMatchesHTTP.
func TestCaseHistoryTransports(t *testing.T) {
	t.Parallel()
	socketDir := t.TempDir()
	t.Run("Should page selected attempts and stream revisions over both transports", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "cases.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.DB().
			ExecContext(t.Context(), `INSERT INTO cases(id,profile_id,origin_kind,title,opened_at,updated_at) VALUES ('history',?,'synthetic','History','2026-01-01T00:00:00Z','2026-01-01T03:00:00Z')`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		for i := range 128 {
			if _, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO case_attempts(id,case_id,kind,profile_id,agent_name,last_status,started_at,ended_at) VALUES (?,'history','pick',?,'Triage','completed',?,?)`, fmt.Sprintf("attempt-%03d", i), store.DefaultProfileID, fmt.Sprintf("2026-01-01T%02d:%02d:00Z", i/60, i%60), fmt.Sprintf("2026-01-01T%02d:%02d:30Z", i/60, i%60)); err != nil {
				t.Fatal(err)
			}
		}
		manager := &stubSessionManager{}
		homePaths := newTestHomePaths(t)
		handlers := newTestHandlers(t, manager, stubObserver{}, homePaths)
		handlers.SessionCatalog = db
		udsEngine := newTestRouter(t, handlers)
		httpEngine := gin.New()
		cfg := testConfigForTest(homePaths)
		cfg.HTTP.Host = "127.0.0.1"
		if _, err := httpapi.New(
			httpapi.WithEngine(httpEngine),
			httpapi.WithHomePaths(homePaths),
			httpapi.WithConfig(&cfg),
			httpapi.WithHost(cfg.HTTP.Host),
			httpapi.WithSessionManager(manager),
			httpapi.WithSessionCatalog(db),
			httpapi.WithObserver(stubObserver{}),
			httpapi.WithWorkspaceResolver(handlers.Workspaces),
			httpapi.WithNow(handlers.Now),
		); err != nil {
			t.Fatal(err)
		}
		httpServer := httptest.NewServer(httpEngine)
		t.Cleanup(httpServer.Close)
		socket := filepath.Join(socketDir, "api.sock")
		listener, err := net.Listen("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		udsServer := &http.Server{Handler: udsEngine, ReadHeaderTimeout: time.Second}
		done := make(chan error, 1)
		go func() { done <- udsServer.Serve(listener) }()
		t.Cleanup(func() {
			if err := udsServer.Close(); err != nil {
				t.Error(err)
			}
			if err := <-done; err != http.ErrServerClosed {
				t.Error(err)
			}
		})
		transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}
		t.Cleanup(transport.CloseIdleConnections)
		udsClient := &http.Client{Transport: transport, Timeout: 5 * time.Second}
		for index, client := range []struct {
			http *http.Client
			base string
		}{{httpServer.Client(), httpServer.URL}, {udsClient, "http://unix"}} {
			read := func(path string, target any) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, client.base+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				response, err := client.http.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				if err != nil {
					t.Fatal(err)
				}
				if response.StatusCode != 200 {
					t.Fatalf("status=%d body=%s", response.StatusCode, body)
				}
				if err := json.Unmarshal(body, target); err != nil {
					t.Fatal(err)
				}
			}
			var detail cases.Case
			read("/api/cases/history?attempt_id=attempt-047", &detail)
			step := detail.Steps[1]
			seen := map[string]bool{}
			cursor := ""
			for {
				var page cases.AttemptsPage
				read(
					"/api/cases/history/attempts?step_id="+url.QueryEscape(
						step.ID,
					)+"&attempt_id=attempt-047&cursor="+url.QueryEscape(
						cursor,
					),
					&page,
				)
				if page.Total != 128 {
					t.Fatalf("total=%d", page.Total)
				}
				for _, a := range page.Attempts {
					if seen[a.ID] {
						t.Fatalf("duplicate %s", a.ID)
					}
					seen[a.ID] = true
				}
				cursor = page.NextCursor
				if cursor == "" {
					break
				}
			}
			if len(seen) != 128 {
				t.Fatalf("read %d attempts", len(seen))
			}
			var events cases.EventsPage
			read("/api/cases/history/events?kind=returned&from=end&limit=2", &events)
			// Each earlier transport left one statement and one withdrawal in the history.
			if events.Total != 128 || events.TotalUnfiltered != 256+2*index || len(events.Events) != 2 ||
				events.Events[1].AttemptID != "attempt-127" {
				t.Fatalf("events=%+v", events)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, client.base+"/api/cases/stream", nil)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			response, err := client.http.Do(req)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			if response.StatusCode != 200 {
				cancel()
				if err := response.Body.Close(); err != nil {
					t.Error(err)
				}
				t.Fatalf("stream status=%d", response.StatusCode)
			}
			if _, err := db.DB().
				ExecContext(t.Context(), `UPDATE cases SET revision=revision+1 WHERE id='history'`); err != nil {
				cancel()
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				t.Fatal(err)
			}
			scanner := bufio.NewScanner(response.Body)
			payload := ""
			for scanner.Scan() {
				if data, ok := strings.CutPrefix(scanner.Text(), "data:"); ok {
					payload = strings.TrimSpace(data)
					break
				}
			}
			if err := response.Body.Close(); err != nil {
				t.Error(err)
			}
			cancel()
			var changed map[string]jsontext.Value
			if err := json.Unmarshal([]byte(payload), &changed); err != nil {
				t.Fatal(err)
			}
			if len(changed) != 2 || string(changed["case_id"]) != `"history"` || len(changed["revision"]) == 0 {
				t.Fatalf("stream payload=%s", payload)
			}
			// The operator states and withdraws over each transport. An agent cannot use this door [IT-040 IT-034].
			write := func(method, body, agentName string, want int, query ...string) string {
				t.Helper()
				req, err := http.NewRequestWithContext(
					t.Context(),
					method,
					client.base+"/api/cases/history/outcome"+strings.Join(query, ""),
					strings.NewReader(body),
				)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				if agentName != "" {
					req.Header.Set(agentidentity.HeaderAgent, agentName)
				}
				response, err := client.http.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				answer, err := io.ReadAll(response.Body)
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				if err != nil {
					t.Fatal(err)
				}
				if response.StatusCode != want {
					t.Fatalf("%s status=%d want=%d body=%s", method, response.StatusCode, want, answer)
				}
				return string(answer)
			}
			statement := `{"kind":"resolved","note":"Confirmed"}`
			if refused := write(http.MethodPost, statement, "coder", http.StatusForbidden); !strings.Contains(
				refused, "case_outcome_operator_only",
			) {
				t.Fatalf("refusal=%s", refused)
			}
			write(http.MethodDelete, "", "coder", http.StatusForbidden)
			// A statement belongs to one profile.
			write(http.MethodPost, statement, "", http.StatusBadRequest, "?all_profiles=true")
			write(http.MethodPost, statement, "", http.StatusCreated)
			write(http.MethodPost, statement, "", http.StatusOK)
			var stated cases.Case
			read("/api/cases/history", &stated)
			if stated.State != "resolved" || stated.Outcome == nil || stated.Outcome.StatedBy != "operator" {
				t.Fatalf("state=%s outcome=%+v", stated.State, stated.Outcome)
			}
			if answer := write(
				http.MethodDelete,
				"",
				"",
				http.StatusOK,
			); !strings.Contains(
				answer,
				`"withdrawn":true`,
			) {
				t.Fatalf("withdraw=%s", answer)
			}
		}
	})
}
