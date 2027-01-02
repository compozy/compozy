// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	fallbackInput  = "input.txt"
	fallbackPrompt = "Delegate the input inspection."
	fallbackTask   = "Inspect the captured input."
	fallbackResult = "Input inspection complete."
	fallbackWake   = "Received the inspection result."
)

func configureFallbackAgent(t *testing.T, home string) {
	t.Helper()
	input, err := json.Marshal(map[string]any{
		"task":      fallbackTask,
		"title":     "Inspection",
		"isolation": "worktree",
		"files":     []string{fallbackInput},
		"mode":      "async",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fallback.json")
	writeOperatorAgentFixture(t, path,
		acpmock.TurnFixture{Name: "delegate", Match: acpmock.TurnMatch{UserText: fallbackPrompt}, Steps: []acpmock.Step{
			{Kind: acpmock.StepKindNativeToolCall, ToolID: toolspkg.ToolIDSubagentDelegate.String(),
				ToolCallID: "inspect-input", RawInput: input},
			{Kind: acpmock.StepKindAssistant, Text: "Inspection delegated."},
		}},
		acpmock.TurnFixture{Name: "inspect", Match: acpmock.TurnMatch{UserTextContains: fallbackTask},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: fallbackResult}}},
		acpmock.TurnFixture{Name: "wake", Match: acpmock.TurnMatch{TurnSource: "synthetic"},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: fallbackWake}}},
	)
	registerComputerACP(t, home, acpmock.RegisterOptions{
		FixturePath:     path,
		FixtureAgent:    operatorTaskAgent,
		AgentName:       computerFixtureAgent,
		ProviderName:    acpmock.ProviderName,
		DiagnosticsPath: filepath.Join(home, "fallback.jsonl"),
	})
	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	target, err := config.ResolveConfigWriteTarget(paths, "", config.WriteScopeUser, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.EditConfigOverlay(paths, "", target, func(editor *config.OverlayEditor) error {
		return editor.SetValue([]string{"limits", "max_concurrent_agents"}, int64(1))
	}); err != nil {
		t.Fatal(err)
	}
}

// IT-010: the target has the input but the source loses its receipt before it sends start.
func automaticSubagentFallback(t *testing.T) {
	t.Parallel()
	received := make(chan int, 1)
	fail := make(chan struct{})
	release := sync.OnceFunc(func() { close(fail) })
	defer release()
	var starts, probes atomic.Int32
	opts := placementLabOptions()
	opts.seedGitignore = "/" + fallbackInput + "\n"
	opts.sourceACP = func(home string) { configureFallbackAgent(t, home) }
	lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case contract.HostCapacityPath:
				probes.Add(1)
			case delegation.PeerPath + "start":
				starts.Add(1)
			case delegation.PeerPath + "payload":
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				select {
				case received <- rec.Code:
				case <-r.Context().Done():
					return
				}
				select {
				case <-fail:
					w.WriteHeader(http.StatusServiceUnavailable)
				case <-r.Context().Done():
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	}, opts)
	lab.source.uds(
		t,
		http.MethodPatch,
		contract.ComputersPath+"/local",
		contract.PatchLocalComputerRequest{
			LoadBalancing:       new(true),
			LoadBalancingWeight: new(100),
			DistributeSubagents: new(true),
		},
	).expect(t, http.StatusOK, "distribute_subagents")
	lab.source.uds(t, http.MethodPatch, computerAPI(lab.targetID), contract.PatchComputerRequest{Weight: new(50)}).
		expect(t, http.StatusOK, "load_balancing_weight")
	lab.source.uds(t, http.MethodPatch, contract.HostLimitsPath,
		contract.PatchHostLimitsRequest{AutomaticLimit: new(1)}).expect(t, http.StatusOK, `"max_concurrent_agents":1`)
	lab.target.uds(t, http.MethodPatch, contract.HostLimitsPath,
		contract.PatchHostLimitsRequest{AutomaticLimit: new(2)}).expect(t, http.StatusOK, "configured")
	input := filepath.Join(lab.sourceProject, fallbackInput)
	if err := os.WriteFile(input, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := lab.session(t, "Input inspection")
	id := delegateFallbackInput(t, lab, parent)
	code := waitMoveFixture(t, received, "the target to store the input")
	if code != http.StatusOK || probes.Load() == 0 {
		t.Fatalf("payload HTTP %d, target capacity probes %d", code, probes.Load())
	}
	lab.target.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, http.StatusOK, `"occupied":1`)
	testutil.Eventually(t, "parent turn ends before transfer failure", 10*time.Second, func() bool {
		return lab.sourcePromptIdle(parent)
	})
	// Another real turn takes the slot that the parent just released.
	freeSlot := sync.OnceFunc(holdReachTurn(t, lab.source, makeFixtureSession(t, lab.source, "")))
	defer freeSlot()
	if err := os.WriteFile(input, []byte("changed after delegation"), 0o600); err != nil {
		t.Fatal(err)
	}
	release()
	path := "/api/workspaces/" + lab.sourceWorkspace + "/subagents/" + id
	testutil.Eventually(t, "the local queue owns the accepted row", 15*time.Second, func() bool {
		reply := lab.source.uds(t, http.MethodGet, path, nil)
		reply.expect(t, http.StatusOK, id)
		row := authJSON[contract.SubagentPayload](t, reply)
		if row.Status != store.SubagentStatusQueued || row.ChildSessionID != nil {
			t.Fatalf("subagent changed before capacity returned: %s", reply.body)
		}
		if row.Computer != nil || row.Placement == nil || row.Placement.Reason != "all_full" {
			return false
		}
		// Dispatch cancels the remote attempt only after local queue admission returns.
		return fallbackOccupancy(t, lab.target) == 0 && fallbackOccupancy(t, lab.source) == 1
	})
	freeSlot()
	assertFallbackResult(t, lab, parent, id)
	if starts.Load() != 0 {
		t.Fatalf("remote starts = %d", starts.Load())
	}
}

func fallbackOccupancy(t *testing.T, host daemonAccountFixture) int {
	t.Helper()
	reply := host.uds(t, http.MethodGet, contract.HostResourcesPath, nil)
	reply.expect(t, http.StatusOK, "occupied")
	return authJSON[contract.HostResourcesResponse](t, reply).Agents.Occupied
}

func delegateFallbackInput(t *testing.T, lab moveDaemonLab, parent string) string {
	t.Helper()
	response := moveFixtureSubmitPrompt(t, lab, parent, fallbackPrompt)
	if _, err := io.Copy(io.Discard, response.Body); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("parent prompt: HTTP %d, %v", response.StatusCode, err)
	}
	reply := lab.source.uds(t, http.MethodGet, moveFixtureTranscriptPath(lab.sourceWorkspace, parent), nil)
	reply.expect(t, http.StatusOK, "entries")
	for _, entry := range authJSON[contract.SessionTranscriptResponse](t, reply).Entries {
		for _, part := range entry.Message.Parts {
			if part.ToolCallID != "inspect-input" || part.State != "output-available" {
				continue
			}
			var result struct {
				Raw struct {
					Row contract.SubagentPayload `json:"raw_output"`
				} `json:"raw"`
			}
			if err := json.Unmarshal(part.Output, &result); err != nil {
				t.Fatal(err)
			}
			row := result.Raw.Row
			if row.SubagentID == "" || row.ParentSessionID != parent || row.Status != store.SubagentStatusQueued ||
				row.Placement == nil || row.Placement.Reason != "local_full" ||
				row.Computer == nil || row.Computer.ID != string(lab.targetID) || row.ChildSessionID != nil {
				t.Fatalf("unexpected remote reservation: %s", part.Output)
			}
			return row.SubagentID
		}
	}
	t.Fatal("the native delegate call did not return a reservation")
	return ""
}

func assertFallbackResult(t *testing.T, lab moveDaemonLab, parent, id string) {
	t.Helper()
	path := "/api/workspaces/" + lab.sourceWorkspace + "/sessions/" + parent + "/subagents"
	var row contract.SubagentPayload
	testutil.Eventually(t, "the same delegation settles locally", 30*time.Second, func() bool {
		reply := lab.source.uds(t, http.MethodGet, path, nil)
		reply.expect(t, http.StatusOK, "subagents")
		page := authJSON[contract.SubagentListPayload](t, reply)
		if len(page.Subagents) != 1 || page.Subagents[0].SubagentID != id {
			t.Fatalf("expected one delegation %s, got %s", id, reply.body)
		}
		row = page.Subagents[0]
		return row.SettledAt != nil
	})
	if row.Status != store.SubagentStatusCompleted || row.Computer != nil || row.ChildSessionID == nil ||
		row.Worktree == nil || row.Result == nil || strings.TrimSpace(*row.Result) != fallbackResult {
		t.Fatalf("local settlement: %+v", row)
	}
	data, err := os.ReadFile(filepath.Join(row.Worktree.Path, fallbackInput))
	if err != nil || string(data) != "original" {
		t.Fatalf("child input %q, error %v", data, err)
	}
	waitMoveFixtureTranscript(t, lab.source, lab.sourceWorkspace, parent, fallbackWake)
	testutil.Eventually(t, "both computers release all slots", 10*time.Second, func() bool {
		return fallbackOccupancy(t, lab.source) == 0 && fallbackOccupancy(t, lab.target) == 0
	})
	assertFallbackPrompts(t, lab.sourceHome, parent, id, *row.ChildSessionID)
}

func assertFallbackPrompts(t *testing.T, home, parent, id, child string) {
	t.Helper()
	records, err := acpmock.ReadDiagnostics(filepath.Join(home, "fallback.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var children, wakes int
	for _, record := range acpmock.PromptDiagnostics(records) {
		switch record.TurnName {
		case "inspect":
			children++
			if record.CompozySessionID != child || !strings.Contains(record.Prompt, fallbackTask) {
				t.Fatalf("unexpected child prompt for %s", record.CompozySessionID)
			}
		case "wake":
			wakes++
			if record.CompozySessionID != parent || !strings.Contains(record.Prompt, id) {
				t.Fatalf("unexpected wake for %s", record.CompozySessionID)
			}
		}
	}
	if children != 1 || wakes != 1 {
		t.Fatalf("child prompts = %d, parent wakes = %d", children, wakes)
	}
}
