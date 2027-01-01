package core

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestAutomationCheckPatches(t *testing.T) {
	t.Parallel()
	// UT-011
	t.Run("Should preserve a precheck and template rules on an old PATCH", func(t *testing.T) {
		t.Parallel()
		old := []byte(`{"enabled":false}`)
		var jobPatch contract.UpdateJobRequest
		var triggerPatch contract.UpdateTriggerRequest
		if err := json.Unmarshal(old, &jobPatch); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(old, &triggerPatch); err != nil {
			t.Fatal(err)
		}
		check := &automationpkg.Precheck{Kind: "file", With: jsontext.Value(`{"path":"README.md"}`)}
		job, err := contract.ApplyAutomationJobPatch(automationpkg.Job{Enabled: true, Precheck: check}, jobPatch)
		if err != nil || job.Enabled || job.Precheck == nil || string(job.Precheck.With) != string(check.With) {
			t.Fatalf("job = %+v, err = %v", job, err)
		}
		trigger := contract.AutomationTriggerFromCreateRequest(contract.CreateTriggerRequest{
			TemplateID: "file.changed", TemplateConfig: check.With,
			FilterRules: []automationpkg.FilterRule{{Field: "path", Op: "contains", Value: []string{"readme"}}},
		})
		next, err := contract.ApplyAutomationTriggerPatch(trigger, triggerPatch)
		if err != nil || next.Enabled || next.Event != "source.changed" || next.TemplateID != "file.changed" ||
			string(next.TemplateConfig) != string(check.With) ||
			len(next.FilterRules) != 1 || next.FilterRules[0].Op != "contains" {
			t.Fatalf("trigger = %+v, err = %v", next, err)
		}
	})
	t.Run("Should distinguish explicit removal from omitted fields", func(t *testing.T) {
		t.Parallel()
		patch := contract.UpdateJobRequest{ClearPrecheck: true}
		job, err := contract.ApplyAutomationJobPatch(
			automationpkg.Job{Precheck: &automationpkg.Precheck{Kind: "http"}},
			patch,
		)
		if err != nil || !patch.HasChanges() || job.Precheck != nil {
			t.Fatalf("job = %+v, err = %v", job, err)
		}
		var rules contract.UpdateTriggerRequest
		if err := json.Unmarshal([]byte(`{"filter_rules":[]}`), &rules); err != nil {
			t.Fatal(err)
		}
		trigger, err := contract.ApplyAutomationTriggerPatch(automationpkg.Trigger{
			Event: "webhook", FilterRules: []automationpkg.FilterRule{{Field: "path", Op: "exists"}},
		}, rules)
		if err != nil || !rules.HasChanges() || len(trigger.FilterRules) != 0 {
			t.Fatalf("trigger = %+v, err = %v", trigger, err)
		}
	})
}

type automationCheckFixture struct {
	event automationpkg.DiscardedEvent
}

func (f automationCheckFixture) GetDiscardedEvent(_ context.Context, id string) (automationpkg.DiscardedEvent, error) {
	if id != f.event.ID {
		return automationpkg.DiscardedEvent{}, automationpkg.ErrDiscardedEventNotFound
	}
	return f.event, nil
}

func (f automationCheckFixture) ListDiscardedEvents(
	_ context.Context,
	job, trigger string,
) ([]automationpkg.DiscardedEvent, error) {
	if job != f.event.JobID || trigger != f.event.TriggerID {
		return nil, automationpkg.ErrDiscardedEventNotFound
	}
	return []automationpkg.DiscardedEvent{f.event}, nil
}
func (f automationCheckFixture) ReplayDiscardedEvent(_ context.Context, id string) (automationpkg.Run, error) {
	return automationpkg.Run{ID: "run-" + id, JobID: f.event.JobID}, nil
}
func (automationCheckFixture) TestPrecheck(_ context.Context, id string) (automationpkg.PrecheckTestResult, error) {
	return automationpkg.PrecheckTestResult{Result: "no_change", Checked: id}, nil
}
func (automationCheckFixture) TriggerTemplates(context.Context) ([]automationpkg.TriggerTemplate, error) {
	return []automationpkg.TriggerTemplate{{ID: "file.changed", Sample: jsontext.Value(`{"path":"README.md"}`)}}, nil
}

func TestAutomationCheckAccess(t *testing.T) {
	t.Parallel()
	// IT-011
	t.Run("Should reject agent replay before any event lookup", func(t *testing.T) {
		t.Parallel()
		router := newAutomationCoreTestRouter(t, stubAutomationManager{})
		for _, key := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderShellSession} {
			res := performAutomationCoreRequest(
				t,
				router,
				http.MethodPost,
				"/automation/discarded/d/run",
				nil,
				map[string]string{key: "agent"},
			)
			if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), personOnlyErrorCode) {
				t.Fatalf("replay = %d %s", res.Code, res.Body)
			}
		}
	})
	for _, tc := range []struct{ method, path, contains string }{
		{"GET", "/automation/trigger-templates", "file.changed"},
		{"GET", "/automation/jobs/job/discarded", "path contains readme"},
		{"POST", "/automation/jobs/job/precheck/test", "no_change"},
		{"POST", "/automation/discarded/d/run", "run-d"},
	} {
		t.Run("Should return scoped data for "+tc.path, func(t *testing.T) {
			t.Parallel()
			router := newAutomationCoreTestRouter(t, stubAutomationManager{
				AutomationChecks: automationCheckFixture{
					event: automationpkg.DiscardedEvent{
						ID: "d", JobID: "job", FailedRule: "path contains readme",
						Payload: []byte("secret-body"), Routing: "secret-route", DeliveryID: "secret-delivery",
					},
				},
				GetJobFn: func(_ context.Context, id string) (automationpkg.Job, error) {
					return automationpkg.Job{ID: id, ProfileID: store.DefaultProfileID}, nil
				},
			})
			res := performAutomationCoreRequest(t, router, tc.method, tc.path, nil, nil)
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), tc.contains) ||
				strings.Contains(res.Body.String(), "secret-") || strings.Contains(res.Body.String(), "payload") {
				t.Fatalf("response = %d %s", res.Code, res.Body)
			}
		})
	}
	t.Run("Should hide another project in the same profile before a source read", func(t *testing.T) {
		t.Parallel()
		router := newAutomationCoreTestRouter(t, stubAutomationManager{
			GetJobFn: func(_ context.Context, id string) (automationpkg.Job, error) {
				return automationpkg.Job{
					ID:          id,
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: "ws_bbbbbbbbbbbbbbbb",
				}, nil
			},
		}, withAutomationAgentCaller)
		headers := map[string]string{agentidentity.HeaderSessionID: "managed", agentidentity.HeaderAgent: "coder"}
		for _, route := range []struct{ method, path string }{
			{"GET", "/automation/jobs/job/discarded"}, {"POST", "/automation/jobs/job/precheck/test"},
		} {
			res := performAutomationCoreRequest(t, router, route.method, route.path, nil, headers)
			if res.Code != http.StatusNotFound {
				t.Fatalf("response = %d %s", res.Code, res.Body)
			}
		}
	})
	t.Run("Should hide a foreign owner before a read or replay", func(t *testing.T) {
		t.Parallel()
		router := newAutomationCoreTestRouter(t, stubAutomationManager{
			AutomationChecks: automationCheckFixture{event: automationpkg.DiscardedEvent{ID: "d", JobID: "job"}},
			GetJobFn: func(_ context.Context, id string) (automationpkg.Job, error) {
				return automationpkg.Job{ID: id, ProfileID: "foreign"}, nil
			},
		})
		res := performAutomationCoreRequest(t, router, http.MethodPost, "/automation/jobs/job/precheck/test", nil, nil)
		if res.Code != http.StatusNotFound ||
			!strings.Contains(res.Body.String(), automationpkg.ErrJobNotFound.Error()) {
			t.Fatalf("response = %d %s", res.Code, res.Body)
		}
		replay := func(id string) string {
			t.Helper()
			path := "/automation/discarded/" + id + "/run"
			response := performAutomationCoreRequest(t, router, http.MethodPost, path, nil, nil)
			if response.Code != http.StatusNotFound {
				t.Fatalf("response = %d %s", response.Code, response.Body)
			}
			return response.Body.String()
		}
		if foreign, missing := replay("d"), replay("missing"); foreign != missing {
			t.Fatalf("foreign event returned %s, missing event returned %s", foreign, missing)
		}
	})
}

func TestAutomationPrecheckApproval(t *testing.T) {
	t.Parallel()
	for _, check := range []string{
		`{"kind":"script","with":{"script":"watch","approved_digest":"sha256:abc"}}`,
		`{"kind":"mcp","with":{"tool_id":"read","read_only":true}}`,
		`{"kind":"http","with":{"url":"https://example.org","vault_ref":"vault:token"}}`,
	} {
		t.Run("Should refuse agent approval for "+check, func(t *testing.T) {
			t.Parallel()
			router := newAutomationCoreTestRouter(t, stubAutomationManager{}, withAutomationAgentCaller)
			headers := map[string]string{
				agentidentity.HeaderShellSession: "managed",
				agentidentity.HeaderSessionID:    "managed",
				agentidentity.HeaderAgent:        "coder",
			}
			for _, route := range []struct{ method, path string }{{"POST", "/automation/jobs"}, {"PATCH", "/automation/jobs/job"}} {
				res := performAutomationCoreRequest(
					t,
					router,
					route.method,
					route.path,
					[]byte(`{"precheck":`+check+`}`),
					headers,
				)
				if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), "precheck_not_approved") {
					t.Fatalf("response = %d %s", res.Code, res.Body)
				}
			}
		})
	}
}

func withAutomationAgentCaller(c *BaseHandlerConfig) {
	c.Sessions = sessionManagerStub{status: func(_ context.Context, id string) (*session.Info, error) {
		return &session.Info{
			ID:                   id,
			AgentName:            "coder",
			ProfileID:            store.DefaultProfileID,
			State:                session.StateActive,
			WorkspaceID:          "ws_aaaaaaaaaaaaaaaa",
			EffectivePermissions: "auto",
		}, nil
	}}
}
