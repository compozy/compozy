package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// Invariant: `agent instance skill-auto-approve on|off` sends exactly one PATCH field,
// skill_auto_approve, prints the resulting state, keeps `-o json` equal to the HTTP payload, and
// surfaces the daemon's operator-only refusal.
// Owning layer: CLI command over a stub daemon.
func TestAgentInstanceSkillAutoApproveCLI(t *testing.T) {
	t.Parallel()
	// The daemon answers with the full contract payload, so -o json must print it unchanged.
	instanceJSON := func(enabled bool) string {
		body, err := json.Marshal(contract.AgentInstanceResponse{Instance: contract.AgentInstancePayload{
			ID: "ainst-test", AgentName: "triage", Label: "triage", ChecksEnabled: true, SkillAutoApprove: enabled,
		}})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	for _, tc := range []struct {
		name, state, output string
		agent, refuse       bool
		want                string
	}{
		{name: "Should turn it on and say so", state: "on", want: "Skill auto-approve is on for triage.\n"},
		{
			name: "Should print the HTTP payload for off with -o json [IT-011]", state: "off", output: "json",
			agent: true, want: instanceJSON(false),
		},
		{name: "Should surface the operator-only refusal for an agent", state: "on", agent: true, refuse: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			patches := 0
			credentials := agentidentity.Credentials{}
			if tc.agent {
				credentials = agentidentity.Credentials{SessionID: "sess-caller", AgentName: "triage"}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case tc.agent && r.Method == http.MethodGet && r.URL.Path == "/api/sessions/"+credentials.SessionID:
					if err := json.NewEncoder(w).Encode(contract.SessionResponse{Session: contract.SessionPayload{
						ID: credentials.SessionID, AgentName: credentials.AgentName,
						ProfileID: store.DefaultProfileID, State: session.StateActive,
					}}); err != nil {
						t.Error(err)
					}
				case r.URL.Path == "/api/agent-instances":
					_, _ = io.WriteString(w, `{"instances":[{"id":"ainst-test","agent_name":"triage"}]}`)
				case r.URL.Path == "/api/agent-instances/ainst-test" && r.Method == http.MethodPatch:
					patches++
					if r.Header.Get(agentidentity.HeaderSessionID) != credentials.SessionID ||
						r.Header.Get(agentidentity.HeaderAgent) != credentials.AgentName {
						t.Error("PATCH did not carry the expected caller identity")
					}
					raw, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					var body map[string]any
					if err := json.Unmarshal(raw, &body); err != nil || len(body) != 1 ||
						body["skill_auto_approve"] != (tc.state == "on") {
						t.Errorf("PATCH body = %s, want only skill_auto_approve", raw)
					}
					if tc.refuse {
						w.WriteHeader(http.StatusForbidden)
						_, _ = io.WriteString(w, `{"code":"skill_auto_approve_operator_only",`+
							`"error":"only an operator can turn on skill auto-approve"}`)
						return
					}
					_, _ = io.WriteString(w, instanceJSON(tc.state == "on"))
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
			args := []string{"agent", "instance", "skill-auto-approve", tc.state, "triage", "--global"}
			if tc.output != "" {
				args = append(args, "-o", tc.output)
			}
			deps := newWorkspaceTestDeps(t, client)
			deps.getenv = func(key string) string {
				switch key {
				case agentidentity.EnvSessionID:
					return credentials.SessionID
				case agentidentity.EnvAgent:
					return credentials.AgentName
				default:
					return ""
				}
			}
			stdout, _, err := executeRootCommand(t, deps, args...)
			if tc.refuse {
				// CLI errors print the daemon's message; the code stays on the structured payload.
				apiErr, ok := errors.AsType[*daemonAPIError](err)
				if patches != 1 || !ok || apiErr.errorPayload().Code != "skill_auto_approve_operator_only" ||
					!strings.Contains(err.Error(), "only an operator") {
					t.Fatalf("error = %v, want skill_auto_approve_operator_only", err)
				}
				return
			}
			if err != nil || patches != 1 {
				t.Fatalf("command err=%v patches=%d, want one PATCH", err, patches)
			}
			if tc.output == "json" {
				var got, want any
				if json.Unmarshal([]byte(stdout), &got) != nil || json.Unmarshal([]byte(tc.want), &want) != nil ||
					!jsonEqual(got, want) {
					t.Fatalf("stdout = %s, want %s", stdout, tc.want)
				}
				return
			}
			if stdout != tc.want {
				t.Fatalf("stdout = %q, want %q", stdout, tc.want)
			}
		})
	}
}

func jsonEqual(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

// Invariant: the human instance view (`agent instance show`, list rows, budget) states checks and
// skill auto-approve, which `-o json` already carries.
func TestAgentInstanceShowSkillAutoApprove(t *testing.T) {
	t.Parallel()
	t.Run("Should print skill auto-approve next to checks", func(t *testing.T) {
		t.Parallel()
		text := instanceText(&contract.AgentInstancePayload{
			ID: "ainst-test", AgentName: "triage", ChecksEnabled: true, SkillAutoApprove: true,
		})
		if !strings.Contains(text, "\nChecks: on\nSkill auto-approve: on\n") {
			t.Fatalf("instanceText() = %q, want checks and skill auto-approve on", text)
		}
	})
}
