package cli

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func TestParseSchedulerDrainTimeout(t *testing.T) {
	t.Parallel()

	maximum := contract.SchedulerDrainTimeoutMaxSeconds
	testCases := []struct {
		name        string
		raw         string
		wantSeconds int64
		wantErr     bool
	}{
		{name: "Should accept zero", raw: "0s"},
		{name: "Should reject negative values", raw: "-1s", wantErr: true},
		{name: "Should reject sub-second precision", raw: "1500ms", wantErr: true},
		{
			name:        "Should accept the exact duration ceiling",
			raw:         strconv.FormatInt(maximum, 10) + "s",
			wantSeconds: maximum,
		},
		{
			name:    "Should reject one second above the duration ceiling",
			raw:     strconv.FormatInt(maximum+1, 10) + "s",
			wantErr: true,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			seconds, err := parseSchedulerDrainTimeout(testCase.raw)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("parseSchedulerDrainTimeout(%q) = %d, want error", testCase.raw, seconds)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseSchedulerDrainTimeout(%q) error = %v", testCase.raw, err)
			}
			if seconds != testCase.wantSeconds {
				t.Fatalf(
					"parseSchedulerDrainTimeout(%q) = %d, want %d",
					testCase.raw,
					seconds,
					testCase.wantSeconds,
				)
			}
		})
	}
}

func TestSchedulerCommandsMapRequests(t *testing.T) {
	t.Parallel()

	t.Run("Should render scheduler status", func(t *testing.T) {
		t.Parallel()

		stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, &stubClient{
			schedulerStatusFn: func(context.Context) (SchedulerStatusRecord, error) {
				return SchedulerStatusRecord{
					Paused:                 true,
					PausedBy:               "human:operator",
					PausedReason:           "deploy freeze",
					ActiveClaimCount:       2,
					QueuedRunCount:         3,
					NeedsAttentionRunCount: 1,
					AsOf:                   fixedTestNow,
				}, nil
			},
		}), "scheduler", "status", "-o", "json")
		if err != nil {
			t.Fatalf("scheduler status error = %v", err)
		}
		var output SchedulerStatusRecord
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(scheduler status) error = %v", err)
		}
		if !output.Paused || output.QueuedRunCount != 3 || output.NeedsAttentionRunCount != 1 {
			t.Fatalf("scheduler status output = %#v, want pause and queue pressure", output)
		}
	})

	t.Run("Should map scheduler pause request", func(t *testing.T) {
		t.Parallel()

		var request SchedulerPauseRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			pauseSchedulerFn: func(_ context.Context, got SchedulerPauseRequest) (SchedulerStatusRecord, error) {
				request = got
				return SchedulerStatusRecord{Paused: true, PausedReason: got.Reason, AsOf: fixedTestNow}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"scheduler",
			"pause",
			"--reason",
			"deploy freeze",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("scheduler pause error = %v", err)
		}
		if request.Reason != "deploy freeze" {
			t.Fatalf("pause request = %#v, want reason", request)
		}
		var output SchedulerStatusRecord
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(scheduler pause) error = %v", err)
		}
		if !output.Paused || output.PausedReason != "deploy freeze" {
			t.Fatalf("scheduler pause output = %#v, want paused reason", output)
		}
	})

	t.Run("Should map scheduler drain timeout", func(t *testing.T) {
		t.Parallel()

		var request SchedulerDrainRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			drainSchedulerFn: func(_ context.Context, got SchedulerDrainRequest) (SchedulerDrainRecord, error) {
				request = got
				return SchedulerDrainRecord{
					Scheduler:   SchedulerStatusRecord{Paused: true, AsOf: fixedTestNow},
					Completed:   true,
					StartedAt:   fixedTestNow,
					CompletedAt: fixedTestNow.Add(time.Second),
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"scheduler",
			"drain",
			"--reason",
			"deploy freeze",
			"--timeout",
			"2s",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("scheduler drain error = %v", err)
		}
		if request.Reason != "deploy freeze" || request.TimeoutSeconds == nil || *request.TimeoutSeconds != 2 {
			t.Fatalf("drain request = %#v, want reason and 2s timeout", request)
		}
		var output SchedulerDrainRecord
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(scheduler drain) error = %v", err)
		}
		if !output.Completed || !output.Scheduler.Paused {
			t.Fatalf("scheduler drain output = %#v, want completed paused result", output)
		}
	})

	t.Run("Should map scheduler resume request and reject removed backlog subcommand", func(t *testing.T) {
		t.Parallel()

		var request SchedulerResumeRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			resumeSchedulerFn: func(
				_ context.Context,
				got SchedulerResumeRequest,
			) (SchedulerStatusRecord, error) {
				request = got
				return SchedulerStatusRecord{Paused: false, AsOf: fixedTestNow}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"scheduler",
			"resume",
			"--reason",
			"freeze lifted",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("scheduler resume error = %v", err)
		}
		if request.Reason != "freeze lifted" {
			t.Fatalf("resume request = %#v, want reason", request)
		}
		var output SchedulerStatusRecord
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(scheduler resume) error = %v", err)
		}
		if output.Paused {
			t.Fatalf("scheduler resume output = %#v, want paused=false", output)
		}
		if _, _, backlogErr := executeRootCommand(t, deps, "scheduler", "backlog"); backlogErr == nil {
			t.Fatal("scheduler backlog error = nil, want retirement error")
		} else if !strings.Contains(backlogErr.Error(), "compozy loop executions --status queued") {
			t.Fatalf("scheduler backlog error = %v, want replacement command", backlogErr)
		}
	})
}

func TestSchedulerLanguage(t *testing.T) {
	t.Run("Should localize pause and drain values while keeping the actor and reason", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		status := SchedulerStatusRecord{
			Paused: true, PausedBy: "active", PausedReason: "running", PausedAt: new(fixedTestNow),
			ActiveClaimCount: 1234, QueuedRunCount: 2345, AsOf: fixedTestNow,
		}
		out, err := schedulerStatusBundle(status).human()
		for _, want := range []string{"Agendador", "sim", "active", "running", "03/04/2026", "1.234", "2.345"} {
			if err != nil || !strings.Contains(out, want) {
				t.Fatalf("status = %q, want %q, err = %v", out, want, err)
			}
		}
		bundle := schedulerDrainBundle(SchedulerDrainRecord{
			Scheduler: status, RemainingClaims: 1234, TimedOut: true, StartedAt: fixedTestNow,
		})
		out, err = bundle.human()
		for _, want := range []string{"Reservas restantes", "não", "sim", "1.234", "03/04/2026"} {
			if err != nil || !strings.Contains(out, want) {
				t.Fatalf("drain = %q, want %q, err = %v", out, want, err)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "1234") || !strings.Contains(toon, "2026-04-03") {
			t.Fatalf("TOON = %q, err = %v", toon, err)
		}
	})

	t.Run("Should retain the exact timeout in both errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseSchedulerDrainTimeout("1.5s")
		assertErrorContains(t, err, "--timeout must use whole seconds: 1.5s")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "use segundos inteiros em --timeout: 1.5s") {
			t.Fatalf("human timeout = %q", got)
		}
	})
}
