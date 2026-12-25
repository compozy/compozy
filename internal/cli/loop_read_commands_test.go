package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

func TestLoopRunReadCommands(t *testing.T) {
	now := time.Date(2026, 8, 20, 18, 52, 0, 0, time.UTC)
	client := loopReadCommandClient(t, now)
	deps := newTestDeps(t, client)
	deps.now = func() time.Time { return now }

	t.Run("Should render the documented why transcript and executable unblocker", func(t *testing.T) {
		stdout, _, err := executeRootCommand(t, deps, "loop", "why", "run-a", "--workspace", "alpha")
		if err != nil {
			t.Fatalf("loop why error = %v", err)
		}
		want := strings.Join([]string{
			`NEEDS YOU · round 1 — Approval "release" waiting 3m`,
			"The gate is asking whether to continue. 4 of 6 steps done in round 1.",
			"Unblock: compozy loop approve run-a --gate release",
			"Watch: compozy loop events run-a --follow",
		}, "\n")
		if strings.TrimSpace(stdout) != want {
			t.Fatalf("loop why output = %q, want %q", strings.TrimSpace(stdout), want)
		}
	})

	t.Run("Should render terminal usage outcome and produced artifacts", func(t *testing.T) {
		stdout, _, err := executeRootCommand(t, deps, "loop", "why", "run-terminal", "--workspace", "alpha")
		if err != nil {
			t.Fatalf("loop why terminal error = %v", err)
		}
		want := strings.Join([]string{
			"DONE · finished " + now.Local().Format("2006-01-02 15:04") + " after 2 rounds (18m12s)",
			"Spent 214k tokens · $0.87 · 38% of budget",
			`Produced: post-final.md (output "saida")`,
		}, "\n")
		if strings.TrimSpace(stdout) != want {
			t.Fatalf("loop why terminal output = %q, want %q", strings.TrimSpace(stdout), want)
		}
	})

	t.Run("Should drain every roster page for run all and preserve recovered attempts", func(t *testing.T) {
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop",
			"nodes",
			"--run",
			"run-a",
			"--all",
			"--state",
			"all",
			"--workspace",
			"alpha",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("loop nodes error = %v", err)
		}
		var page contract.LoopRunNodesResponse
		if err := json.Unmarshal([]byte(stdout), &page); err != nil {
			t.Fatalf("decode roster = %v", err)
		}
		if len(page.Nodes) != 2 || page.Nodes[0].Attempt != 2 ||
			len(page.Nodes[0].Attempts) != 2 || page.Nodes[1].NodeID != "ship" {
			t.Fatalf("roster = %#v", page)
		}
	})

	t.Run("Should render the documented roster transcript", func(t *testing.T) {
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop",
			"nodes",
			"--run",
			"run-a",
			"--all",
			"--state",
			"all",
			"--workspace",
			"alpha",
		)
		if err != nil {
			t.Fatalf("loop nodes human error = %v", err)
		}
		want := strings.Join([]string{
			"ROUND  STEP   STATE      ATTEMPT  DURATION  SESSION",
			"g1     build  succeeded  2        2m31s     session-build",
			"g1     ship   queued     —        —         —",
		}, "\n")
		if strings.TrimSpace(stdout) != want {
			t.Fatalf("loop nodes output = %q, want %q", strings.TrimSpace(stdout), want)
		}
	})

	t.Run("Should render the documented timeline transcript", func(t *testing.T) {
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop",
			"events",
			"run-a",
			"--limit",
			"3",
			"--workspace",
			"alpha",
		)
		if err != nil {
			t.Fatalf("loop events human error = %v", err)
		}
		want := strings.Join([]string{
			"SEQ  ROUND  EVENT",
			"84   g1     step build succeeded",
			`85   g1     approval "release" opened`,
			"86   —      run status: running",
		}, "\n")
		if strings.TrimSpace(stdout) != want {
			t.Fatalf("loop events output = %q, want %q", strings.TrimSpace(stdout), want)
		}
	})

	t.Run("Should render the documented run list envelope and table", func(t *testing.T) {
		stdout, _, err := executeRootCommand(t, deps, "loop", "runs", "--workspace", "alpha", "-o", "json")
		if err != nil {
			t.Fatalf("loop runs JSON error = %v", err)
		}
		var envelope struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
			t.Fatalf("decode loop runs JSON error = %v", err)
		}
		if len(envelope.Items) != 3 || envelope.Items[0]["run_id"] != "run-needs-you" ||
			envelope.Items[0]["id"] != nil || envelope.Items[0]["attention"] == nil ||
			envelope.Items[0]["progress"] == nil {
			t.Fatalf("loop runs JSON = %#v", envelope)
		}

		stdout, _, err = executeRootCommand(t, deps, "loop", "runs", "--workspace", "alpha")
		if err != nil {
			t.Fatalf("loop runs human error = %v", err)
		}
		want := strings.Join([]string{
			"STATUS     PROFILE  LOOP      PROGRESS       STARTED  DURATION",
			"NEEDS YOU  --       review    step 4/6 · r1  18:32    22m   approval (1) · 3m",
			"running    --       assisted  step 2/9 · r1  18:41    13m",
			"done       --       review    —              17:40    18m",
		}, "\n")
		if strings.TrimSpace(stdout) != want {
			t.Fatalf("loop runs output = %q, want %q", strings.TrimSpace(stdout), want)
		}
	})

	t.Run("Should render an unknown run start time as an em dash", func(t *testing.T) {
		t.Parallel()
		row := loopRunSummaryRow(&contract.LoopRunPayload{Status: contract.LoopRunStatusQueued}, deps.now)
		if row[4] != "—" {
			t.Fatalf("queued run STARTED = %q, want em dash", row[4])
		}
	})

	t.Run("Should drain missed pages and durable events committed after the terminal stream frame", func(t *testing.T) {
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"loop",
			"events",
			"run-a",
			"--after",
			"1",
			"--limit",
			"2",
			"--view",
			"all",
			"--follow",
			"--workspace",
			"alpha",
			"-o",
			"jsonl",
		)
		if err != nil {
			t.Fatalf("loop events error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 6 {
			t.Fatalf("timeline lines = %d: %q", len(lines), stdout)
		}
		wantSequences := []int64{2, 3, 4, 6, 7, 8}
		for index, line := range lines {
			var entry looppkg.TimelineEntry
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				t.Fatalf("decode timeline line %d error = %v", index, err)
			}
			wantSequence := wantSequences[index]
			if entry.Seq != wantSequence {
				t.Fatalf("timeline line %d sequence = %d, want %d", index, entry.Seq, wantSequence)
			}
			if entry.Seq == 6 && (entry.Kind != looppkg.RunEventTokenTick || entry.FirstSeq != 5 ||
				entry.Title != "Token usage increased ×2") {
				t.Fatalf("coalesced live entry = %#v", entry)
			}
		}
	})

	t.Run("Should drain a terminal transition committed after a resumed snapshot", func(t *testing.T) {
		t.Parallel()

		terminalBriefingRead := false
		resumeClient := &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopBriefingFn: func(context.Context, string, string) (contract.LoopBriefingResponse, error) {
				terminalBriefingRead = true
				return looppkg.Briefing{RunID: "run-a", Status: looppkg.StatusDone}, nil
			},
			getLoopTimelineFn: func(
				_ context.Context,
				_, _ string,
				query LoopTimelineQuery,
			) (contract.LoopTimelineResponse, error) {
				switch query.After {
				case 1:
					entries := make([]looppkg.TimelineEntry, 0, 5)
					for seq := int64(2); seq <= 6; seq++ {
						entries = append(entries, looppkg.TimelineEntry{
							Seq: seq, Kind: looppkg.RunEventNodeSucceeded,
							Title: "durable prefix", At: now.Add(time.Duration(seq) * time.Second),
						})
					}
					return looppkg.TimelinePage{RunID: "run-a", HeadSeq: 6, Entries: entries}, nil
				case 6:
					if !terminalBriefingRead {
						return contract.LoopTimelineResponse{}, errors.New(
							"terminal briefing fence was not read before the final catch-up",
						)
					}
					return looppkg.TimelinePage{
						RunID: "run-a", HeadSeq: 7,
						Entries: []looppkg.TimelineEntry{{
							Seq: 7, Kind: looppkg.RunEventStatusChanged,
							Title: "run status: done", At: now.Add(7 * time.Second),
						}},
					}, nil
				default:
					return contract.LoopTimelineResponse{}, fmt.Errorf("unexpected timeline after %d", query.After)
				}
			},
			streamLoopEventsFn: func(context.Context, string, string, int64, SSEHandler) error {
				t.Fatal("terminal resumed snapshot unexpectedly opened an SSE stream")
				return nil
			},
		}
		resumeDeps := newTestDeps(t, resumeClient)
		stdout, _, err := executeRootCommand(
			t,
			resumeDeps,
			"loop", "events", "run-a", "--after", "1", "--follow", "--view", "all",
			"--workspace", "alpha", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("resumed loop events error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 6 {
			t.Fatalf("resumed timeline lines = %d: %q", len(lines), stdout)
		}
		for index, line := range lines {
			var entry looppkg.TimelineEntry
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				t.Fatalf("decode resumed timeline line %d error = %v", index, err)
			}
			if want := int64(index + 2); entry.Seq != want {
				t.Fatalf("resumed timeline line %d sequence = %d, want %d", index, entry.Seq, want)
			}
		}
	})

	t.Run("Should drain every page before completing an already terminal follow", func(t *testing.T) {
		t.Parallel()

		terminalClient := &stubClient{
			getWorkspaceFn: resolveTestLoopWorkspace(t),
			getLoopBriefingFn: func(context.Context, string, string) (contract.LoopBriefingResponse, error) {
				return looppkg.Briefing{RunID: "run-a", Status: looppkg.StatusDone}, nil
			},
			getLoopTimelineFn: func(
				_ context.Context,
				_, _ string,
				query LoopTimelineQuery,
			) (contract.LoopTimelineResponse, error) {
				switch query.Cursor {
				case "":
					return looppkg.TimelinePage{
						RunID: "run-a", HeadSeq: 3, NextCursor: "older",
						Entries: []looppkg.TimelineEntry{
							{Seq: 2, Kind: looppkg.RunEventNodeSucceeded, Title: "durable event"},
							{Seq: 3, Kind: looppkg.RunEventStatusChanged, Title: "run status: done"},
						},
					}, nil
				case "older":
					return looppkg.TimelinePage{
						RunID: "run-a", HeadSeq: 3,
						Entries: []looppkg.TimelineEntry{{
							Seq: 1, Kind: looppkg.RunEventGenerationStarted, Title: "round 1 started",
						}},
					}, nil
				default:
					return contract.LoopTimelineResponse{}, fmt.Errorf(
						"unexpected timeline cursor %q",
						query.Cursor,
					)
				}
			},
			streamLoopEventsFn: func(context.Context, string, string, int64, SSEHandler) error {
				t.Fatal("already terminal timeline unexpectedly opened an SSE stream")
				return nil
			},
		}
		terminalDeps := newTestDeps(t, terminalClient)
		stdout, _, err := executeRootCommand(
			t,
			terminalDeps,
			"loop", "events", "run-a", "--follow", "--view", "all",
			"--workspace", "alpha", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("terminal loop events error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 3 {
			t.Fatalf("terminal timeline lines = %d, want 3: %q", len(lines), stdout)
		}
		for index, line := range lines {
			var entry looppkg.TimelineEntry
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				t.Fatalf("decode terminal timeline line %d error = %v", index, err)
			}
			if want := int64(index + 1); entry.Seq != want {
				t.Fatalf("terminal timeline line %d sequence = %d, want %d", index, entry.Seq, want)
			}
		}
	})

	t.Run("Should keep terminal catch-up output as a valid JSON stream", func(t *testing.T) {
		t.Parallel()

		jsonDeps := newTestDeps(t, loopReadCommandClient(t, now))
		jsonDeps.now = func() time.Time { return now }
		stdout, _, err := executeRootCommand(
			t,
			jsonDeps,
			"loop", "events", "run-a", "--after", "1", "--limit", "2", "--follow", "--view", "all",
			"--workspace", "alpha", "-o", "json",
		)
		if err != nil {
			t.Fatalf("resumed loop events JSON error = %v", err)
		}
		decoder := json.NewDecoder(strings.NewReader(stdout))
		var snapshot contract.LoopTimelineResponse
		if err := decoder.Decode(&snapshot); err != nil {
			t.Fatalf("decode initial timeline snapshot error = %v", err)
		}
		if len(snapshot.Entries) != 3 || snapshot.Entries[0].Seq != 2 || snapshot.Entries[2].Seq != 4 {
			t.Fatalf("initial timeline snapshot = %#v", snapshot)
		}
		wantSequences := []int64{6, 7, 8}
		for index, want := range wantSequences {
			var catchUp looppkg.TimelineEntry
			if err := decoder.Decode(&catchUp); err != nil {
				t.Fatalf("decode terminal catch-up %d error = %v", index, err)
			}
			if catchUp.Seq != want {
				t.Fatalf("terminal catch-up %d sequence = %d, want %d", index, catchUp.Seq, want)
			}
		}
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			t.Fatalf("terminal JSON stream trailing decode error = %v, want EOF", err)
		}
	})

	t.Run("Should return the documented beyond-head and roster validation exit codes", func(t *testing.T) {
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			deps,
			"loop",
			"events",
			"run-a",
			"--after",
			"9",
			"--workspace",
			"alpha",
			"-o",
			"jsonl",
		)
		const beyondHead = `{"type":"error","error":{"error":"position 9 is beyond this run's history (head: 8)",` +
			`"code":"command_failed"}}` + "\n"
		if exitCode != 1 || stderr != beyondHead {
			t.Fatalf("loop events exact error = %q", stderr)
		}

		exitCode, _, stderr = executeRootCommandWithExit(
			t,
			deps,
			"loop",
			"nodes",
			"--state",
			"running",
			"--workspace",
			"alpha",
		)
		wantError := "error: --state running requires --run " +
			"(workspace inventory tracks exception states only)\n"
		if exitCode != 2 || stderr != wantError {
			t.Fatalf("loop nodes exact guard = %q", stderr)
		}
		for _, testCase := range []struct {
			name string
			args []string
			want string
		}{
			{
				name: "Should reject all without a run",
				args: []string{"loop", "nodes", "--all", "--state", "waiting", "--workspace", "alpha"},
				want: "error: --all and --generation require --run",
			},
			{
				name: "Should reject generation without a run",
				args: []string{"loop", "nodes", "--generation", "1", "--state", "waiting", "--workspace", "alpha"},
				want: "error: --all and --generation require --run",
			},
			{
				name: "Should require an inventory state",
				args: []string{"loop", "nodes", "--workspace", "alpha"},
				want: "error: --state requires --run or an inventory state",
			},
			{
				name: "Should reject a cursor with complete roster mode",
				args: []string{"loop", "nodes", "--run", "run-a", "--all", "--cursor", "next", "--workspace", "alpha"},
				want: "error: --cursor cannot be combined with --all",
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				exitCode, _, stderr := executeRootCommandWithExit(t, deps, testCase.args...)
				if exitCode != 2 || strings.TrimSpace(stderr) != testCase.want {
					t.Fatalf("%v = exit %d stderr %q, want exit 2 %q", testCase.args, exitCode, stderr, testCase.want)
				}
			})
		}

		exitCode, _, stderr = executeRootCommandWithExit(
			t,
			deps,
			"loop",
			"nodes",
			"--run",
			"run-a",
			"--state",
			"pending",
			"--workspace",
			"alpha",
		)
		if exitCode != 2 || !strings.Contains(
			stderr,
			"all|running|queued|waiting|retrying|paused|quarantined|succeeded|failed|canceled|not_taken",
		) {
			t.Fatalf("loop nodes allowlist = exit %d stderr %q", exitCode, stderr)
		}
		wantAllowlist := `error: invalid --state "pending"; allowed: all|running|queued|waiting|retrying|paused|quarantined|succeeded|failed|canceled|not_taken`
		if strings.TrimSpace(stderr) != wantAllowlist {
			t.Fatalf("loop nodes exact allowlist = %q, want %q", stderr, wantAllowlist)
		}

		for _, testCase := range []struct {
			name string
			args []string
			want string
		}{
			{name: "Should reject inventory limit zero", args: []string{"loop", "nodes", "--state", "waiting", "--limit", "0", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 200"},
			{name: "Should reject inventory limit above maximum", args: []string{"loop", "nodes", "--state", "waiting", "--limit", "201", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 200"},
			{name: "Should reject nodes limit zero", args: []string{"loop", "nodes", "--run", "run-a", "--limit", "0", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 500"},
			{name: "Should reject nodes limit above maximum", args: []string{"loop", "nodes", "--run", "run-a", "--limit", "501", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 500"},
			{name: "Should reject events limit zero", args: []string{"loop", "events", "run-a", "--limit", "0", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 500"},
			{name: "Should reject events limit above maximum", args: []string{"loop", "events", "run-a", "--limit", "501", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 500"},
			{name: "Should reject runs limit zero", args: []string{"loop", "runs", "--limit", "0", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 500"},
			{name: "Should reject runs limit above maximum", args: []string{"loop", "runs", "--limit", "501", "--workspace", "alpha"}, want: "error: --limit must be between 1 and 500"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				exitCode, _, stderr := executeRootCommandWithExit(t, deps, testCase.args...)
				if exitCode != 2 || strings.TrimSpace(stderr) != testCase.want {
					t.Fatalf("%v = exit %d stderr %q, want exit 2 %q", testCase.args, exitCode, stderr, testCase.want)
				}
			})
		}

		t.Run("Should accept the inventory limit maximum", func(t *testing.T) {
			inventoryClient := &stubClient{
				getWorkspaceFn: resolveTestLoopWorkspace(t),
				listLoopNodesFn: func(
					_ context.Context,
					_ string,
					query LoopNodeListQuery,
				) (contract.LoopNodeInventoryResponse, error) {
					if query.State != "waiting" || query.Limit != 200 {
						t.Fatalf("inventory query = %#v", query)
					}
					return contract.LoopNodeInventoryResponse{}, nil
				},
			}
			inventoryDeps := newTestDeps(t, inventoryClient)
			if _, _, err := executeRootCommand(
				t,
				inventoryDeps,
				"loop",
				"nodes",
				"--state",
				"waiting",
				"--limit",
				"200",
				"--workspace",
				"alpha",
			); err != nil {
				t.Fatalf("loop nodes inventory limit 200 error = %v", err)
			}
		})

		exitCode, _, stderr = executeRootCommandWithExit(
			t,
			deps,
			"loop",
			"why",
			"run-missing",
			"--workspace",
			"alpha",
		)
		if exitCode != 1 || stderr != "error: loop run \"run-missing\" not found\n" {
			t.Fatalf("unknown loop run = exit %d stderr %q", exitCode, stderr)
		}
	})
}

func loopReadCommandClient(t *testing.T, now time.Time) *stubClient {
	t.Helper()
	streamCalls := 0
	terminalBriefingRead := false
	return &stubClient{
		getWorkspaceFn: resolveTestLoopWorkspace(t),
		getLoopBriefingFn: func(_ context.Context, _ string, runID string) (contract.LoopBriefingResponse, error) {
			if runID == "run-missing" {
				return contract.LoopBriefingResponse{}, &daemonAPIError{
					statusCode: http.StatusNotFound,
					status:     http.StatusText(http.StatusNotFound),
					payload: contract.ErrorPayload{
						Error:   loopRunNotFoundCode,
						Code:    loopRunNotFoundCode,
						Details: map[string]string{"run_id": runID},
					},
				}
			}
			if runID == "run-terminal" {
				return looppkg.Briefing{
					RunID:    "run-terminal",
					Status:   looppkg.StatusDone,
					Tone:     looppkg.BriefingToneOK,
					Headline: "Finished",
					Outcome: &looppkg.RunOutcome{
						Status: looppkg.StatusDone,
						Cause:  "verified",
						At:     now,
					},
					Artifacts: []looppkg.RunArtifact{{
						Name:         "post-final.md",
						Output:       "saida",
						Availability: looppkg.ArtifactAvailable,
					}},
					Progress: looppkg.StepProgress{Round: 2, StepsDone: 6, StepsTotal: 6},
					Usage: looppkg.RunUsage{
						Tokens: 214500, CostUSD: 0.87, BudgetUsedPct: 38, Duration: "18m12s",
					},
				}, nil
			}
			status := looppkg.StatusRunning
			if streamCalls == 1 {
				status = looppkg.StatusDone
				terminalBriefingRead = true
			}
			return looppkg.Briefing{
				RunID:    "run-a",
				Status:   status,
				Tone:     looppkg.BriefingToneNeedsYou,
				Headline: `Approval "release" waiting 3m`,
				Detail:   "The gate is asking whether to continue. 4 of 6 steps done in round 1.",
				Blockers: []looppkg.Blocker{{
					Kind:      "approval",
					Unblocker: "compozy loop approve run-a --gate release",
				}},
				Progress: looppkg.StepProgress{Round: 1, StepsDone: 4, StepsTotal: 6},
			}, nil
		},
		listLoopRunsFn:     loopReadRunsFixture(now),
		getLoopRunNodesFn:  loopReadRosterFixture(t, now),
		getLoopTimelineFn:  loopReadTimelineFixture(now, &terminalBriefingRead),
		streamLoopEventsFn: loopReadStreamFixture(t, now, &streamCalls),
	}
}

func loopReadRunsFixture(now time.Time) func(
	context.Context,
	string,
	LoopRunListQuery,
) (contract.LoopRunsResponse, error) {
	return func(context.Context, string, LoopRunListQuery) (contract.LoopRunsResponse, error) {
		return contract.LoopRunsResponse{Runs: []contract.LoopRunPayload{
			{
				ID:             "run-needs-you",
				LoopName:       "review",
				Status:         contract.LoopRunStatusRunning,
				StartedAt:      time.Date(2026, 8, 20, 18, 32, 0, 0, time.Local),
				LastProgressAt: time.Date(2026, 8, 20, 18, 54, 0, 0, time.Local),
				Attention: &contract.LoopRunAttention{
					Kind:  "approval",
					Count: 1,
					Since: now.Add(-3 * time.Minute),
				},
				Progress: contract.LoopRunProgress{Round: 1, StepsDone: 4, StepsTotal: 6},
			},
			{
				ID:             "run-active",
				LoopName:       "assisted",
				Status:         contract.LoopRunStatusRunning,
				StartedAt:      time.Date(2026, 8, 20, 18, 41, 0, 0, time.Local),
				LastProgressAt: time.Date(2026, 8, 20, 18, 54, 0, 0, time.Local),
				Progress:       contract.LoopRunProgress{Round: 1, StepsDone: 2, StepsTotal: 9},
			},
			{
				ID:             "run-done",
				LoopName:       "review",
				Status:         contract.LoopRunStatusDone,
				StartedAt:      time.Date(2026, 8, 20, 17, 40, 0, 0, time.Local),
				LastProgressAt: time.Date(2026, 8, 20, 17, 58, 0, 0, time.Local),
				Progress:       contract.LoopRunProgress{Round: 2, StepsDone: 6, StepsTotal: 6},
			},
		}}, nil
	}
}

func loopReadRosterFixture(t *testing.T, now time.Time) func(
	context.Context,
	string,
	string,
	LoopRunNodesQuery,
) (contract.LoopRunNodesResponse, error) {
	t.Helper()
	return func(
		_ context.Context,
		_ string,
		_ string,
		query LoopRunNodesQuery,
	) (contract.LoopRunNodesResponse, error) {
		if query.State != "all" || query.Limit != 500 {
			t.Fatalf("roster query = %#v", query)
		}
		if query.Cursor == "page-2" {
			return looppkg.RosterPage{
				RunID: "run-a",
				Nodes: []looppkg.RosterNode{{
					Generation: 1,
					NodeID:     "ship",
					State:      looppkg.NodeStateQueued,
				}},
			}, nil
		}
		if query.Cursor != "" {
			return contract.LoopRunNodesResponse{}, errors.New("unexpected roster cursor")
		}
		startedAt := now.Add(-151 * time.Second)
		endedAt := now
		return looppkg.RosterPage{
			RunID: "run-a",
			Nodes: []looppkg.RosterNode{{
				Generation: 1,
				NodeID:     "build",
				State:      looppkg.NodeStateSucceeded,
				Attempt:    2,
				StartedAt:  &startedAt,
				EndedAt:    &endedAt,
				SessionID:  "session-build",
				Attempts: []looppkg.NodeAttemptView{
					{Attempt: 1, State: looppkg.NodeStateFailed},
					{Attempt: 2, State: looppkg.NodeStateSucceeded},
				},
			}},
			NextCursor: "page-2",
		}, nil
	}
}

func loopReadTimelineFixture(now time.Time, terminalBriefingRead *bool) func(
	context.Context,
	string,
	string,
	LoopTimelineQuery,
) (contract.LoopTimelineResponse, error) {
	return func(
		_ context.Context,
		_ string,
		_ string,
		query LoopTimelineQuery,
	) (contract.LoopTimelineResponse, error) {
		if query.After > 8 {
			return contract.LoopTimelineResponse{}, &daemonAPIError{
				statusCode: http.StatusBadRequest,
				status:     http.StatusText(http.StatusBadRequest),
				payload: contract.ErrorPayload{
					Error: fmt.Sprintf("position %d is beyond this run's history (head: 8)", query.After),
					Code:  looppkg.ErrTimelinePositionBeyondHead.Error(),
					Details: map[string]string{
						"position": strconv.FormatInt(query.After, 10), "head_seq": "8",
					},
				},
			}
		}
		if query.After == 7 {
			return looppkg.TimelinePage{
				RunID:   "run-a",
				HeadSeq: 8,
				Entries: []looppkg.TimelineEntry{{
					Seq: 8, Kind: looppkg.RunEventGoalStatusChanged,
					Title: "goal status: completed", At: now.Add(8 * time.Second),
				}},
			}, nil
		}
		if query.After == 6 {
			if !*terminalBriefingRead {
				return contract.LoopTimelineResponse{}, errors.New(
					"terminal briefing fence was not read before catch-up",
				)
			}
			return looppkg.TimelinePage{
				RunID:   "run-a",
				HeadSeq: 8,
				Entries: []looppkg.TimelineEntry{
					{
						Seq: 7, Kind: looppkg.RunEventStatusChanged,
						Title: "run status: done", At: now.Add(7 * time.Second),
					},
					{
						Seq: 8, Kind: looppkg.RunEventGoalStatusChanged,
						Title: "goal status: completed", At: now.Add(8 * time.Second),
					},
				},
			}, nil
		}
		if query.After == 1 {
			if query.Limit != 2 {
				return contract.LoopTimelineResponse{}, errors.New("timeline limit was not preserved")
			}
			if query.Cursor == "older" {
				return looppkg.TimelinePage{
					RunID:   "run-a",
					HeadSeq: 4,
					Entries: []looppkg.TimelineEntry{{
						Seq:   2,
						Kind:  looppkg.RunEventGenerationStarted,
						Title: "round 1 started",
						At:    now.Add(2 * time.Second),
					}},
				}, nil
			}
			return looppkg.TimelinePage{
				RunID:   "run-a",
				HeadSeq: 4,
				Entries: []looppkg.TimelineEntry{
					{
						Seq:        4,
						Kind:       looppkg.RunEventNodeSucceeded,
						Generation: 1,
						NodeID:     "build",
						Attempt:    1,
						Title:      "step build succeeded",
						At:         now.Add(4 * time.Second),
					},
					{
						Seq:        3,
						Kind:       looppkg.RunEventNodeRunning,
						Generation: 1,
						NodeID:     "build",
						Attempt:    1,
						Title:      "step build running",
						At:         now.Add(3 * time.Second),
					},
				},
				NextCursor: "older",
			}, nil
		}
		return looppkg.TimelinePage{
			RunID:   "run-a",
			HeadSeq: 86,
			Entries: []looppkg.TimelineEntry{
				{Seq: 86, Kind: looppkg.RunEventStatusChanged, Title: "run status: running", At: now},
				{
					Seq: 85, Kind: looppkg.RunEventNeedsApproval, Generation: 1,
					Title: `approval "release" opened`, At: now,
				},
				{
					Seq: 84, Kind: looppkg.RunEventNodeSucceeded, Generation: 1,
					NodeID: "build", Title: "step build succeeded", At: now,
				},
			},
		}, nil
	}
}

func loopReadStreamFixture(t *testing.T, now time.Time, calls *int) func(
	context.Context,
	string,
	string,
	int64,
	SSEHandler,
) error {
	t.Helper()
	return func(
		_ context.Context,
		_ string,
		_ string,
		after int64,
		handler SSEHandler,
	) error {
		*calls++
		if *calls == 1 && after != 4 {
			t.Fatalf("first SSE after = %d, want durable head 4", after)
		}
		if *calls > 1 {
			t.Fatalf("SSE calls = %d, want one stream before terminal catch-up", *calls)
		}
		payloads := []contract.LoopRunEventPayload{
			{
				ID:          "event-5",
				LoopRunID:   "run-a",
				WorkspaceID: "ws-test",
				Seq:         5,
				Kind:        contract.LoopRunEventTokenTick,
				At:          now.Add(5 * time.Second),
			},
			{
				ID:          "event-6",
				LoopRunID:   "run-a",
				WorkspaceID: "ws-test",
				Seq:         6,
				Kind:        contract.LoopRunEventTokenTick,
				At:          now.Add(6 * time.Second),
			},
		}
		for _, payload := range payloads {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("json.Marshal(SSE payload) error = %v", err)
			}
			if err := handler(SSEEvent{Data: raw}); err != nil {
				return err
			}
		}
		return errors.New("stream disconnected before terminal event")
	}
}

// The CLI read suite owns execution selectors, byte paging, and download completion.
func TestLoopExecutionReadCommands(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name      string
		args      []string
		path      string
		workspace string
		all       string
		run       string
	}{
		{
			name: "Should list a scoped run",
			args: []string{"--workspace", "alpha", "--run-id", "run-a"},
			path: "/api/workspaces/ws-alpha/loop-runs/run-a/executions",
		},
		{
			name:      "Should list across runs in the selected workspace",
			args:      []string{"--workspace", "alpha"},
			path:      "/api/loop-executions",
			workspace: "ws-alpha",
		},
		{
			name: "Should list an explicit run across workspaces",
			args: []string{"--all-workspaces", "--run-id", "run-a"},
			path: "/api/loop-executions",
			all:  "true",
			run:  "run-a",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			deps := loopExecutionTestDeps(t, func(req *http.Request) (*http.Response, error) {
				q := req.URL.Query()
				if req.Method != http.MethodGet || req.URL.Path != testCase.path ||
					q.Get("workspace_id") != testCase.workspace || q.Get("all_workspaces") != testCase.all ||
					q.Get("run_id") != testCase.run || q.Get("limit") != "17" || q.Get("node_id") != "build" ||
					q.Get("status") != "failed" || q.Get("cursor") != "next/+=?" ||
					!slices.Equal(q["kind"], []string{"worker", "goal_segment"}) {
					t.Fatalf("execution request = %s %s", req.Method, req.URL)
				}
				return newHTTPResponse(
					http.StatusOK,
					`{"executions":[{"id":"exec-a","kind":"worker","status":"failed",`+
						`"attempt":2,"tokens_used":812}],`+
						`"page":{"total":205,"limit":17,"has_more":true,"next_cursor":"next-b"}}`,
				), nil
			})
			args := append([]string{
				"loop", "executions",
				"--node", " build ",
				"--kind", " worker ",
				"--kind", "goal_segment",
				"--status", " failed ",
				"--limit", "17",
				"--cursor", "next/+=?",
				"-o", "json",
			}, testCase.args...)
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("list executions: %v", err)
			}
			var result execution.List
			if err := json.Unmarshal([]byte(stdout), &result); err != nil {
				t.Fatalf("decode list: %v", err)
			}
			if len(result.Executions) != 1 || result.Executions[0].ID != "exec-a" || result.Page.Total != 205 ||
				!result.Page.HasMore || result.Page.NextCursor != "next-b" {
				t.Fatalf("execution list = %#v", result)
			}
		})
	}

	for _, format := range []string{"human", "jsonl", "toon"} {
		t.Run("Should retain counted list pagination in "+format, func(t *testing.T) {
			t.Parallel()
			deps := loopExecutionTestDeps(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Query().Get("limit") != "50" {
					t.Fatalf("default page size = %s", req.URL.RawQuery)
				}
				return newHTTPResponse(
					http.StatusOK,
					`{"executions":[{"id":"exec-a","kind":"worker","status":"completed",`+
						`"attempt":2,"tokens_used":812}],`+
						`"page":{"total":205,"limit":50,"has_more":true,"next_cursor":"next-b"}}`,
				), nil
			})
			stdout, _, err := executeRootCommand(
				t, deps, "loop", "executions", "--workspace", "alpha", "-o", format,
			)
			if err != nil {
				t.Fatalf("list format %s: %v", format, err)
			}
			for _, want := range []string{"exec-a", "205", "next-b"} {
				if !strings.Contains(stdout, want) {
					t.Fatalf("%s output missing %q: %s", format, want, stdout)
				}
			}
			if format == "jsonl" {
				lines := strings.Split(strings.TrimSpace(stdout), "\n")
				if len(lines) != 2 {
					t.Fatalf("JSONL records = %d: %s", len(lines), stdout)
				}
				var record struct {
					Type string         `json:"type"`
					Page execution.Page `json:"page"`
				}
				if err := json.Unmarshal([]byte(lines[1]), &record); err != nil {
					t.Fatalf("decode page frame: %v", err)
				}
				if record.Type != listPageRecordType || record.Page.Total != 205 || !record.Page.HasMore {
					t.Fatalf("page frame = %#v", record)
				}
			}
		})
	}

	t.Run("Should retain execution detail metadata and escape identifiers", func(t *testing.T) {
		t.Parallel()
		deps := loopExecutionTestDeps(t, func(req *http.Request) (*http.Response, error) {
			if req.URL.EscapedPath() != "/api/workspaces/ws-alpha/loop-runs/run%2Fa/executions/exec%2Fb" {
				t.Fatalf("detail path = %s", req.URL.EscapedPath())
			}
			return newHTTPResponse(
				http.StatusOK,
				`{"id":"exec/b","loop_run_id":"run/a","kind":"goal_segment",`+
					`"previous_execution_id":"exec-a","recovery_count":2,`+
					`"claim_token_hash":"sha256:abc","lease_until":"2026-11-05T10:00:00Z",`+
					`"worktree_id":"wt-a"}`,
			), nil
		})
		stdout, _, err := executeRootCommand(
			t, deps, "loop", "execution", "show", "--workspace", "alpha",
			"--run-id", "run/a", "--execution", "exec/b", "-o", "json",
		)
		if err != nil {
			t.Fatalf("show execution: %v", err)
		}
		var detail execution.Detail
		if err := json.Unmarshal([]byte(stdout), &detail); err != nil {
			t.Fatalf("decode detail: %v", err)
		}
		if detail.ID != "exec/b" || detail.Kind != execution.KindGoalSegment || detail.RecoveryCount != 2 ||
			detail.PreviousExecutionID == nil || *detail.PreviousExecutionID != "exec-a" ||
			detail.ClaimTokenHash == nil || *detail.ClaimTokenHash != "sha256:abc" ||
			detail.LeaseUntil == nil || detail.WorktreeID == nil || *detail.WorktreeID != "wt-a" {
			t.Fatalf("execution detail = %#v", detail)
		}
	})

	for _, format := range []string{"human", "json", "jsonl"} {
		t.Run("Should print exactly one result page as "+format, func(t *testing.T) {
			t.Parallel()
			calls := 0
			payload := []byte("x😀z")
			deps := loopExecutionTestDeps(t, func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Path != "/api/workspaces/ws-alpha/loop-runs/run-a/executions/exec-a/result" ||
					req.URL.Query().Get("offset") != "1" || req.URL.Query().Get("limit") != "2" {
					t.Fatalf("result request = %s", req.URL)
				}
				page, err := execution.PageResult(payload, 1, 2)
				if err != nil {
					t.Fatalf("result fixture: %v", err)
				}
				return newHTTPResponse(http.StatusOK, string(mustJSON(t, page))), nil
			})
			stdout, _, err := executeRootCommand(
				t, deps, "loop", "execution", "result", "--workspace", "alpha",
				"--run-id", "run-a", "--execution", "exec-a",
				"--offset", "1", "--limit", "2", "-o", format,
			)
			if err != nil {
				t.Fatalf("read result: %v", err)
			}
			if calls != 1 {
				t.Fatalf("result reads = %d, want 1", calls)
			}
			if format == "human" {
				if stdout != string(payload[1:3]) {
					t.Fatalf("raw output = %q", stdout)
				}
				return
			}
			var page execution.ResultPage
			if err := json.Unmarshal([]byte(stdout), &page); err != nil {
				t.Fatalf("decode result: %v", err)
			}
			data, err := decodeLoopExecutionResultPage(page, 1, 2)
			if err != nil || !bytes.Equal(data, payload[1:3]) ||
				page.EOF || page.TotalBytes != int64(len(payload)) {
				t.Fatalf("page = %#v, data %q, error %v", page, data, err)
			}
		})
	}
}

func TestLoopExecutionResultDownload(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name          string
		offset, limit int64
		format        []string
	}{
		{name: "Should preserve bytes across a default page UTF8 boundary", format: []string{"-o", "json"}},
		{
			name:   "Should stream from the selected byte offset",
			offset: 65535,
			limit:  2,
			format: []string{"--format", "json"},
		},
		{name: "Should write an empty file at EOF", offset: 65540, format: []string{"--json"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			payload := []byte(strings.Repeat("x", 65535) + "😀\n")
			next := testCase.offset
			deps := loopExecutionTestDeps(t, func(req *http.Request) (*http.Response, error) {
				q := req.URL.Query()
				if q.Get("offset") != strconv.FormatInt(next, 10) ||
					q.Get("limit") != strconv.FormatInt(testCase.limit, 10) {
					t.Fatalf("download query = %s", req.URL.RawQuery)
				}
				page, err := execution.PageResult(payload, next, testCase.limit)
				if err != nil {
					t.Fatalf("result fixture: %v", err)
				}
				next = page.NextOffset
				return newHTTPResponse(http.StatusOK, string(mustJSON(t, page))), nil
			})
			path := filepath.Join(t.TempDir(), "result.txt")
			args := append([]string{
				"loop", "execution", "result",
				"--workspace", "alpha",
				"--run-id", "run-a",
				"--execution", "exec-a",
				"--offset", strconv.FormatInt(testCase.offset, 10),
				"--limit", strconv.FormatInt(testCase.limit, 10),
			}, testCase.format...)
			args = append(args, "--output", path)
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("download result: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read saved result: %v", err)
			}
			if !bytes.Equal(data, payload[testCase.offset:]) || next != int64(len(payload)) {
				t.Fatalf("saved result bytes = %d; next = %d", len(data), next)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatalf("stat result: %v", err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("result mode = %v", info.Mode())
			}
			var receipt loopExecutionResultReceipt
			if err := json.Unmarshal([]byte(stdout), &receipt); err != nil {
				t.Fatalf("decode receipt: %v", err)
			}
			if receipt.Path != path || receipt.BytesWritten != int64(len(data)) ||
				receipt.Offset != testCase.offset || !receipt.EOF ||
				receipt.NextOffset != int64(len(payload)) || receipt.TotalBytes != int64(len(payload)) {
				t.Fatalf("receipt = %#v", receipt)
			}
		})
	}

	for _, testCase := range []struct {
		name  string
		mode  string
		want  string
		saved string
	}{
		{
			name: "Should reject invalid base64 before creating a file",
			mode: "base64",
			want: "decode execution result",
		},
		{
			name: "Should reject a page without forward progress",
			mode: "stalled",
			want: "invalid execution result",
		},
		{
			name: "Should reject inconsistent byte offsets",
			mode: "offset",
			want: "invalid execution result",
		},
		{
			name: "Should reject a false EOF",
			mode: "eof",
			want: "invalid execution result",
		},
		{
			name:  "Should preserve a partial file on transport failure",
			mode:  "network",
			want:  "incomplete result saved",
			saved: "abcd",
		},
		{
			name:  "Should preserve a partial file when result size changes",
			mode:  "size",
			want:  "size changed",
			saved: "abcd",
		},
		{
			name:  "Should preserve an existing output file",
			mode:  "exists",
			want:  "file exists",
			saved: "keep me",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			deps := loopExecutionTestDeps(t, func(*http.Request) (*http.Response, error) {
				calls++
				page, err := execution.PageResult([]byte("abcdefgh"), int64((calls-1)*4), 4)
				if err != nil {
					t.Fatalf("result fixture: %v", err)
				}
				switch testCase.mode {
				case "base64":
					page.DataBase64 = "!"
				case "stalled":
					page.DataBase64, page.NextOffset = "", 0
				case "offset":
					page.Offset = 1
				case "eof":
					page.EOF = true
				case "network":
					if calls == 2 {
						return nil, io.ErrUnexpectedEOF
					}
				case "size":
					if calls == 2 {
						page.TotalBytes, page.EOF = 9, false
					}
				}
				return newHTTPResponse(http.StatusOK, string(mustJSON(t, page))), nil
			})
			path := filepath.Join(t.TempDir(), "result.txt")
			if testCase.mode == "exists" {
				if err := os.WriteFile(path, []byte(testCase.saved), 0o600); err != nil {
					t.Fatalf("write existing file: %v", err)
				}
			}
			_, _, err := executeRootCommand(
				t, deps, "loop", "execution", "result", "--workspace", "alpha",
				"--run-id", "run-a", "--execution", "exec-a", "--limit", "4", "--output", path,
			)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("download error = %v, want %q", err, testCase.want)
			}
			data, readErr := os.ReadFile(path)
			if testCase.saved == "" {
				if !errors.Is(readErr, os.ErrNotExist) {
					t.Fatalf("invalid first page created output: %q, %v", data, readErr)
				}
			} else if readErr != nil || string(data) != testCase.saved {
				t.Fatalf("saved data = %q, %v", data, readErr)
			}
		})
	}
}

func TestLoopExecutionReadErrors(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "Should reject an excessive list limit",
			args: []string{"executions", "--limit", "201"},
			want: "limit must",
		},
		{
			name: "Should reject an unknown kind",
			args: []string{"executions", "--kind", "task"},
			want: "invalid execution kind",
		},
		{
			name: "Should reject an unknown status",
			args: []string{"executions", "--status", "mystery"},
			want: "invalid execution status",
		},
		{
			name: "Should reject competing workspace selectors",
			args: []string{"executions", "--workspace", "alpha", "--all-workspaces"},
			want: "were all set",
		},
		{
			name: "Should require an execution ID",
			args: []string{"execution", "show", "--run-id", "run-a"},
			want: "required flag",
		},
		{
			name: "Should reject blank identifiers",
			args: []string{"execution", "show", "--run-id", " ", "--execution", "exec-a"},
			want: "must not be blank",
		},
		{
			name: "Should reject negative byte offsets",
			args: []string{
				"execution", "result", "--run-id", "run-a", "--execution", "exec-a", "--offset", "-1",
			},
			want: "offset must",
		},
		{
			name: "Should reject excessive result pages",
			args: []string{
				"execution", "result", "--run-id", "run-a", "--execution", "exec-a", "--limit", "65537",
			},
			want: "limit must",
		},
		{
			name: "Should reject an explicitly empty output path",
			args: []string{
				"execution", "result", "--run-id", "run-a", "--execution", "exec-a", "--output", " ",
			},
			want: "output path",
		},
		{
			name: "Should reject conflicting result formats",
			args: []string{
				"execution", "result", "--run-id", "run-a", "--execution", "exec-a", "--json", "-o", "human",
			},
			want: "--json cannot",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			deps := loopExecutionTestDeps(t, func(req *http.Request) (*http.Response, error) {
				t.Fatalf("invalid input reached execution transport: %s", req.URL)
				return nil, errors.New("unexpected execution request")
			})
			args := append([]string{"loop", "--workspace", "alpha"}, testCase.args...)
			_, _, err := executeRootCommand(t, deps, args...)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("command error = %v, want %q", err, testCase.want)
			}
		})
	}

	for _, testCase := range []struct {
		name       string
		args       []string
		code, want string
	}{
		{
			name: "Should return exit one for a missing run",
			args: []string{"executions", "--run-id", "run-a"},
			code: "loop_run_not_found",
			want: `loop run "run-a" not found`,
		},
		{
			name: "Should return exit one for a missing execution",
			args: []string{"execution", "show", "--run-id", "run-a", "--execution", "exec-a"},
			code: "loop_execution_not_found",
			want: `loop execution "exec-a" not found`,
		},
		{
			name: "Should return exit one for an absent result",
			args: []string{"execution", "result", "--run-id", "run-a", "--execution", "exec-a"},
			code: "loop_execution_result_not_found",
			want: `loop execution "exec-a" has no result`,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			deps := loopExecutionTestDeps(t, func(*http.Request) (*http.Response, error) {
				payload := map[string]string{"code": testCase.code, "message": "Not found"}
				if testCase.code == loopRunNotFoundCode {
					payload = map[string]string{"code": testCase.code, "error": "Not found"}
				}
				return newHTTPResponse(http.StatusNotFound, string(mustJSON(t, payload))), nil
			})
			args := append([]string{"loop"}, testCase.args...)
			args = append(args, "--workspace", "alpha")
			exitCode, _, stderr := executeRootCommandWithExit(t, deps, args...)
			if exitCode != 1 || !strings.Contains(stderr, testCase.want) {
				t.Fatalf("exit %d, stderr %q", exitCode, stderr)
			}
		})
	}
}

func loopExecutionTestDeps(t *testing.T, transport roundTripperFunc) commandDeps {
	t.Helper()
	httpClient := &daemonClient{
		target:     LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: transport},
	}
	return newTestDeps(t, &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			if ref == "alpha" {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-alpha", Name: "alpha"},
				}, nil
			}
			return WorkspaceDetailRecord{}, errors.New("unexpected workspace")
		},
		listLoopExecutionsFn:      httpClient.ListLoopExecutions,
		getLoopExecutionFn:        httpClient.GetLoopExecution,
		readLoopExecutionResultFn: httpClient.ReadLoopExecutionResult,
	})
}

func TestLoopExecutionLanguage(t *testing.T) {
	t.Run("Should preserve identifiers and the cursor when translating execution fields", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := execution.Record{
			ID: "running", LoopRunID: "loop", Kind: execution.KindGoalSegment,
			Status: execution.StatusCompleted, Attempt: 1, TokensUsed: 2345,
		}
		got, err := loopExecutionsBundle(execution.List{
			Executions: []execution.Record{record},
			Page:       execution.Page{Total: 1234, HasMore: true, NextCursor: "finished"},
		}).human()
		if err != nil || !strings.Contains(got, "running") || !strings.Contains(got, "finalizada") ||
			!strings.Contains(got, "1 de 1.234") || !strings.Contains(got, "--cursor finished") {
			t.Fatalf("executions = %q, %v", got, err)
		}
		got, err = loopExecutionDetailBundle(&execution.Detail{Record: record, RecoveryCount: 3}).human()
		if err != nil || !strings.Contains(got, "segmento do objetivo") || !strings.Contains(got, "Tokens: 2.345") {
			t.Fatalf("execution = %q, %v", got, err)
		}
	})
	t.Run("Should retain the original download cause and singular byte count", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := incompleteLoopResultError("active", 1, io.ErrShortWrite)
		if !errors.Is(err, io.ErrShortWrite) || !strings.Contains(err.Error(), "(1 bytes)") {
			t.Fatalf("partial result = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "resultado incompleto salvo em \"active\" (1 byte)") {
			t.Fatalf("partial result guidance = %q", got)
		}
	})
}

func TestLoopEventLanguage(t *testing.T) {
	t.Run("Should preserve IDs, sequence numbers and TOON titles", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		entries := []looppkg.TimelineEntry{
			{Kind: looppkg.RunEventNodeFailed, Seq: 1234, NodeID: "running", Title: "Step running failed"},
			{Kind: looppkg.RunEventNeedsApproval, Seq: 1235, Title: "Approval \"test: gate\" is waiting"},
		}
		bundle := loopEventsOutputBundle(contract.LoopTimelineResponse{}, entries)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "1234") || !strings.Contains(got, "Falha na etapa running") ||
			!strings.Contains(got, "Aprovação \"test: gate\" pendente") {
			t.Fatalf("events = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "Step running failed") {
			t.Fatalf("events TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should localize repeated heartbeats only in human follow mode", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		entry := looppkg.TimelineEntry{Kind: looppkg.RunEventTokenTick, Title: "Token usage increased ×1234"}
		cmd, output := newOutputTestCommand(t, OutputHuman)
		if err := writeFollowTimelineEntry(
			cmd,
			entry,
		); err != nil ||
			!strings.Contains(output.String(), "aumentou ×1.234") {
			t.Fatalf("human follow = %q, %v", output, err)
		}
		cmd, output = newOutputTestCommand(t, OutputJSONL)
		if err := writeFollowTimelineEntry(cmd, entry); err != nil || !strings.Contains(output.String(), entry.Title) {
			t.Fatalf("JSONL follow = %q, %v", output, err)
		}
	})
}

func TestLoopBriefingLanguage(t *testing.T) {
	t.Run("Should keep unblock commands intact beside the progress details", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const command = "compozy loop approve active --gate running"
		response := looppkg.Briefing{
			RunID: "active", Status: looppkg.StatusNeedsApproval, Tone: looppkg.BriefingToneNeedsYou,
			Headline: "This run needs attention: approval.", Detail: "2 of 3 steps are complete in round 1.",
			Progress: looppkg.StepProgress{Round: 1, StepsDone: 2, StepsTotal: 3},
			Blockers: []looppkg.Blocker{{Kind: "approval", Unblocker: command}},
		}
		got, err := loopWhyOutputBundle(response).human()
		if err != nil || !strings.Contains(got, "atenção: aprovação") || !strings.Contains(got, "2 de 3 na rodada 1") ||
			!strings.Contains(got, command) || !strings.Contains(got, "compozy loop events active --follow") {
			t.Fatalf("briefing = %q, %v", got, err)
		}
	})
	t.Run("Should format totals while keeping the outcome message and artifact name literal", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := loopWhyOutputBundle(looppkg.Briefing{
			Status: looppkg.StatusDone, Outcome: &looppkg.RunOutcome{At: fixedTestNow, Message: "running"},
			Detail:    "running. 1 of 1 steps are complete in round 1.",
			Progress:  looppkg.StepProgress{Round: 1, StepsDone: 1, StepsTotal: 1},
			Usage:     looppkg.RunUsage{Tokens: 1234, CostUSD: 0.87, BudgetUsedPct: 38, Duration: "1s"},
			Artifacts: []looppkg.RunArtifact{{Name: "active", Output: "failed"}},
		})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "1 rodada") || !strings.Contains(got, "1.234 tokens · US$ 0,87") ||
			!strings.Contains(got, "active (saída \"failed\")") || !strings.Contains(got, "running. Etapas") {
			t.Fatalf("finished briefing = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "running. 1 of 1 steps are complete in round 1.") {
			t.Fatalf("briefing TOON = %q, %v", toon, err)
		}
	})
}
