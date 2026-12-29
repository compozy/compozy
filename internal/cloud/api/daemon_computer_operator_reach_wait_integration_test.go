// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"encoding/json/v2"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestDaemonComputerAgentWaits(t *testing.T) {
	t.Parallel()
	t.Run("Should wait over 45 seconds through the tunnel and wake A when B stops (IT-009)", func(t *testing.T) {
		t.Parallel()
		arrived := make(chan struct{})
		notify := sync.OnceFunc(func() { close(arrived) })
		setup := reachSetup{longWait: true}
		b := setup.start(
			t,
			config.PermissionModeApproveAll,
			config.PermissionModeApproveAll,
			false,
			func(r *http.Request) {
				if r.URL.Path == computerInvokePath(toolspkg.ToolIDSessionWait) {
					notify()
				}
			},
		)
		release := holdReachTurn(t, b.controller, b.source)
		watch := b.createReachMonitor(monitor.KindSession, map[string]any{
			"target_session_ids": []string{
				b.target,
			},
			"states": []string{monitor.TargetStateStopped},
			"until":  monitor.UntilAny,
		})
		until := []string{string(session.BadgeStopped)}
		finish := b.beginCall(b.source, toolspkg.ToolIDSessionWait, map[string]any{
			"session_id": b.target, "until": until, "timeout_ms": 75000,
		}, 85*time.Second)
		testutil.Receive(t, "the tunnel delivers session_wait to B", 8*time.Second, arrived)

		// B must stay active for the full local deadline. Its stop then resolves the longer remote wait.
		host := b.host
		host.udsClient = &http.Client{Transport: host.udsClient.Transport, Timeout: 60 * time.Second}
		local := host.uds(t, http.MethodPost, "/api/workspaces/@user/sessions/"+b.target+"/wait",
			contract.SessionWaitRequest{Until: until, TimeoutMS: 46000})
		local.expect(t, http.StatusOK, b.target)
		if got := authJSON[contract.SessionWaitResponse](t, local); got.Outcome != string(session.WaitResultTimeout) {
			t.Fatalf("B settled before the local wait deadline: %+v", got)
		}
		stopReachSession(t, b.host, b.target)
		var remote contract.SessionWaitResponse
		b.forwarded(finish(), toolspkg.ToolIDSessionWait, &remote)
		if remote.SessionID != b.target || remote.Outcome != string(session.WaitResultStateReached) ||
			remote.State != string(session.BadgeStopped) || remote.WaitedMS <= 45000 {
			t.Fatalf("unexpected long wait result: %+v", remote)
		}
		release()
		b.assertMonitorWake(watch, monitor.ReasonConditionMet, b.target)
	})

	t.Run("Should wake A when the monitored terminal on B exits (IT-009)", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the terminal fixture uses a Unix FIFO")
		}
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		project := prepareOperatorProject(t, t.TempDir())
		fifo := prepareOperatorTerminalReplay(t, project)
		workspace := registerOperatorWorkspace(t, b.host, project)
		release := holdReachTurn(t, b.controller, b.source)
		reply := b.call(b.source, toolspkg.ToolIDTerminalExec, map[string]any{
			"workspace": workspace,
			"command":   "sh",
			"args":      []string{"-c", "read line < resume && printf ok"},
			"yield_ms":  250,
		})
		var running contract.TerminalExecResponse
		b.forwarded(reply, toolspkg.ToolIDTerminalExec, &running)
		if !running.StillRunning || running.TerminalID == nil || *running.TerminalID == "" {
			t.Fatalf("B did not return a running terminal: %+v", running)
		}
		id := string(*running.TerminalID)
		watch := b.createReachMonitor(
			monitor.KindTerminal,
			map[string]any{"terminal_id": id, "until": monitor.UntilExit},
		)
		release()
		releaseOperatorTerminalReplay(t, fifo)
		b.assertMonitorWake(watch, monitor.ReasonExit, id)
	})
}

func (b *reachBridge) createReachMonitor(kind monitor.Kind, input map[string]any) monitor.Monitor {
	t := b.t
	t.Helper()
	input["kind"] = kind
	input["description"] = "ok remote " + string(kind)
	before := b.arrivals.Load()
	reply := b.call(b.source, toolspkg.ToolIDMonitorCreate, input)
	reply.expect(t, http.StatusOK, "monitor_id")
	var result struct {
		Monitor monitor.Monitor `json:"monitor"`
	}
	if err := json.Unmarshal(authJSON[contract.ToolInvokeResponse](t, reply).Result.Structured, &result); err != nil {
		t.Fatal(err)
	}
	watch := result.Monitor
	if b.arrivals.Load() != before || watch.ID == "" || watch.Status != monitor.StatusActive ||
		watch.Kind != kind || watch.SessionID != b.source || watch.ComputerID != string(b.computer) {
		t.Fatalf("expected an active monitor on A for B: %+v", watch)
	}
	return watch
}

func (b *reachBridge) assertMonitorWake(watch monitor.Monitor, reason, target string) {
	t := b.t
	t.Helper()
	record := reachPrompt(t, b.controller, b.source, watch.ID)
	meta := record.PromptMeta.Synthetic
	if meta == nil || meta.Kind != acp.PromptSyntheticKindMonitor || meta.WakeEventID != watch.ID ||
		meta.Reason != "monitor_"+reason || meta.Summary != watch.Description ||
		!strings.Contains(record.Prompt, target) || !strings.Contains(record.Prompt, string(b.computer)) {
		t.Fatalf("unexpected monitor wake on A: %+v, prompt: %s", meta, record.Prompt)
	}
}
