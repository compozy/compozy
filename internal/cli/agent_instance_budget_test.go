package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
)

func TestAgentInstanceBudgetCLI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		flags    []string
		previous contract.AgentInstanceDailyBudgetLimits
		want     contract.AgentInstanceDailyBudgetInput
		wantErr  string
	}{
		{name: "Should configure two independent ceilings atomically", flags: []string{"--tokens", "100", "--usd", "1.25"},
			previous: contract.AgentInstanceDailyBudgetLimits{USD: new(float64(1.25))},
			want:     contract.AgentInstanceDailyBudgetInput{Tokens: new(int64(100)), USD: new(float64(1.25))}},
		{name: "Should set a Global token cap with USD off", flags: []string{"--tokens", "20000000", "--usd", "off"},
			previous: contract.AgentInstanceDailyBudgetLimits{Tokens: new(int64(50)), USD: new(float64(1.25))},
			want:     contract.AgentInstanceDailyBudgetInput{Tokens: new(int64(20_000_000))}},
		{name: "Should clear all ceilings", flags: []string{"--clear"},
			previous: contract.AgentInstanceDailyBudgetLimits{Tokens: new(int64(50)), USD: new(float64(1.25))}},
		{name: "Should reject missing change", wantErr: "specify both --tokens and --usd"},
		{name: "Should reject partial stale update", flags: []string{"--tokens", "100"}, wantErr: "specify both --tokens and --usd"},
		{name: "Should reject negative token cap", flags: []string{"--tokens", "-2", "--usd", "off"}, wantErr: "non-negative"},
		{name: "Should reject unknown USD", flags: []string{"--usd", "abc", "--tokens", "off"}, wantErr: "invalid USD"},
		{name: "Should reject clear with updates", flags: []string{"--clear", "--usd", "1"}, wantErr: "cannot combine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			patches := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/agent-instances":
					if _, err := io.WriteString(
						w,
						`{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`,
					); err != nil {
						t.Error(err)
					}
				case "/api/agent-instances/ainst-test":
					if r.Method == http.MethodPatch {
						patches++
						var request contract.AgentInstanceUpdateRequest
						if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
							t.Error(err)
						}
						if request.DailyBudget == nil || !reflect.DeepEqual(*request.DailyBudget, tc.want) {
							t.Errorf("daily budget request=%+v, want %+v", request.DailyBudget, tc.want)
						}
					}
					body, err := json.Marshal(contract.AgentInstanceResponse{Instance: contract.AgentInstancePayload{
						ID: "ainst-test", AgentName: "triage", DailyBudget: &tc.previous,
					}})
					if err != nil {
						t.Error(err)
					}
					if _, err := w.Write(body); err != nil {
						t.Error(err)
					}
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			args := append([]string{"agent", "instance", "budget", "triage", "--global"}, tc.flags...)
			_, _, err = executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error=%v, want %q", err, tc.wantErr)
				}
				if patches != 0 {
					t.Fatalf("invalid budget request mutated instance %d times", patches)
				}
				return
			}
			if err != nil || patches != 1 {
				t.Fatalf("budget command err=%v patches=%d, want one PATCH", err, patches)
			}
		})
	}
}

func TestAgentInstanceMonthlyBudgetCLI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		args           []string
		path, fragment string
	}{
		{"Should replace monthly limits for an agent", []string{"triage", "--global", "--monthly-usd", "20"}, "/api/agent-instances/ainst-test", "at least $12.4 estimated USD"},
		{"Should resume all agents in a profile", []string{"resume", "--all-agents"}, "/api/agent-instances/monthly-budget/resume", "Autonomous work resumed"},
		{"Should refuse mixed limits", []string{"ainst-test", "--usd", "3", "--monthly-usd", "20"}, "", "separate commands"},
		{"Should refuse a negative limit", []string{"ainst-test", "--monthly-tokens", "-1"}, "", "nonnegative"},
		{"Should refuse a nonfinite limit before workspace discovery", []string{"triage", "--monthly-usd", "NaN"}, "", "finite and nonnegative"},
		{"Should refuse mixed limits even with an explicit zero", []string{"triage", "--clear", "--monthly-tokens", "0"}, "", "separate commands"},
		{"Should refuse a global resume with an agent name", []string{"ainst-test", "--all-agents"}, "", "budget resume"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mutated := false
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/profiles":
						res.Body.WriteString(`[{"name":"default","state":"active"}]`)
					case "/api/agent-instances":
						res.Body.WriteString(`{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`)
					case tc.path:
						mutated = true
						if r.Method == http.MethodPatch {
							var change contract.AgentInstanceUpdateRequest
							if err := json.NewDecoder(r.Body).
								Decode(&change); err != nil || change.DailyBudget != nil || change.MonthlyBudget == nil || change.MonthlyBudget.USD != 20 ||
								change.MonthlyBudget.Tokens != 0 {
								t.Fatalf("monthly change %+v %v", change, err)
							}
							res.Body.WriteString(
								`{"instance":{"id":"ainst-test","monthly_budget":{"usd":20,"month":"2027-01","used_usd":12.4,"has_unpriced_usage":true}}}`,
							)
						} else if r.Method == http.MethodPost {
							res.Body.WriteString(
								`{"global_monthly_budget":{"usd":100,"month":"2027-01","resumed":true}}`,
							)
						} else {
							t.Fatalf("unexpected %s", r.Method)
						}
					default:
						t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
					}
					return res.Result(), nil
				})},
			}
			args := append([]string{"agent", "instance", "budget"}, tc.args...)
			out, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if tc.path == "" {
				if err == nil || mutated || !strings.Contains(err.Error(), tc.fragment) {
					t.Fatalf("invalid monthly request err=%v changed=%t", err, mutated)
				}
			} else if err != nil || !mutated || !strings.Contains(out, tc.fragment) {
				t.Fatalf("monthly output %q err=%v", out, err)
			}
		})
	}
}
