package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func TestAutomationCheckCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ args, route, response, want string }{
		{"jobs precheck test j", "POST /api/automation/jobs/j/precheck/test", `{"result":"no_change","checked":"file"}`, "no_change"},
		{"triggers templates", "GET /api/automation/trigger-templates", `{"templates":[{"id":"file.changed"}]}`, "file.changed"},
		{"jobs discarded list j", "GET /api/automation/jobs/j/discarded", `{"events":[{"id":"job-event"}]}`, "job-event"},
		{"triggers discarded list t", "GET /api/automation/triggers/t/discarded", `{"events":[{"id":"trigger-event"}]}`, "trigger-event"},
		{"discarded run d", "POST /api/automation/discarded/d/run", `{"run":{"id":"run-d"}}`, "run-d"},
	} {
		t.Run("Should route "+tc.args, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Method + " " + r.URL.Path; got != tc.route {
					t.Errorf("route = %q, want %q", got, tc.route)
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := io.WriteString(w, tc.response); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			deps := newDefaultProfileTestDeps(t, &stubClient{automationCheckClient: testDaemonHTTPClient(t, server)})
			out, _, err := executeRootCommand(t, deps, strings.Fields("automation "+tc.args+" -o json")...)
			if err != nil || !strings.Contains(out, tc.want) {
				t.Fatalf("output = %q, err = %v", out, err)
			}
		})
	}
	t.Run("Should read a precheck file and retain its filter", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "check.json")
		data := []byte(
			`{"kind":"file","with":{"path":"README.md"},"filter":[{"field":"path","op":"contains","value":["readme"]}]}`,
		)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		var request AutomationJobUpdateRequest
		deps := newDefaultProfileTestDeps(
			t,
			&stubClient{
				updateAutomationJobFn: func(_ context.Context, _ string, req AutomationJobUpdateRequest) (JobRecord, error) {
					request = req
					return sampleAutomationJobRecord(), nil
				},
			},
		)
		_, _, err := executeRootCommand(
			t,
			deps,
			"automation",
			"jobs",
			"update",
			"j",
			"--precheck-file",
			path,
			"-o",
			"json",
		)
		if err != nil || request.Precheck == nil || request.Precheck.Kind != "file" ||
			len(request.Precheck.Filter) != 1 {
			t.Fatalf("precheck = %+v, err = %v", request.Precheck, err)
		}
	})
	t.Run("Should create a template without an event and preserve repeated filter rules", func(t *testing.T) {
		t.Parallel()
		var request AutomationTriggerCreateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			},
			createAutomationTriggerFn: func(_ context.Context, req AutomationTriggerCreateRequest) (TriggerRecord, error) {
				request = req
				return sampleAutomationTriggerRecord(), nil
			},
		})
		config := `{"repo":"acme/docs"}`
		_, _, err := executeRootCommand(t, deps, "automation", "triggers", "create", "--name", "issues",
			"--scope", "workspace", "--workspace", "alpha", "--agent", "coder", "--prompt", "Review",
			"--template", "github.issue_opened", "--template-config", config,
			"--filter-rule", "title contains app crash", "--filter-rule", "author in alice, bob", "-o", "json")
		if err != nil || request.TemplateID != "github.issue_opened" || string(request.TemplateConfig) != config ||
			len(request.FilterRules) != 2 ||
			request.FilterRules[0].Value[0] != "app crash" ||
			strings.Join(request.FilterRules[1].Value, "/") != "alice/bob" {
			t.Fatalf("trigger = %+v, err = %v", request, err)
		}
	})
}

func TestAutomationCheckLanguage(t *testing.T) {
	for _, tc := range []struct{ locale, result, since string }{{"en", "no change", "Checks since"}, {"pt-BR", "sem alteração", "Verificações desde"}} {
		t.Run("Should explain quiet history in "+tc.locale, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)
			run := RunRecord{PrecheckResult: "no_change", QuietCount: 47, QuietSince: time.Unix(1000, 0)}
			if got := automationRunReason(run); !strings.Contains(got, tc.since) || !strings.Contains(got, "47") {
				t.Fatalf("reason = %s", got)
			}
			bundle := automationPrecheckBundle(contract.AutomationPrecheckResponse{Result: "no_change"})
			if got, err := bundle.human(); err != nil || !strings.Contains(got, tc.result) {
				t.Fatalf("human = %s, err = %v", got, err)
			}
			if got, err := bundle.toon(); err != nil || !strings.Contains(got, "no_change") {
				t.Fatalf("TOON = %s, err = %v", got, err)
			}
		})
	}
}
