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
