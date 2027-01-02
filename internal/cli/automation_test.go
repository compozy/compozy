package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/store"
)

func TestAutomationJobsCreateParsesWorkspaceScopeAndRetry(t *testing.T) {
	t.Parallel()

	var request AutomationJobCreateRequest
	deps := newDefaultProfileTestDeps(t, &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			if ref != "alpha" {
				t.Fatalf("GetWorkspace ref = %q, want %q", ref, "alpha")
			}
			return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
		},
		createAutomationJobFn: func(_ context.Context, got AutomationJobCreateRequest) (JobRecord, error) {
			request = got
			return sampleAutomationJobRecord(), nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"automation", "jobs", "create",
		"--name", "nightly-review",
		"--scope", "workspace",
		"--workspace", "alpha",
		"--schedule", "every:30m",
		"--catch-up-policy", "run_once_on_catchup",
		"--misfire-grace-seconds", "90",
		"--agent", "coder",
		"--prompt", "review repo",
		"--retry", "backoff:3:2s",
		"-o", "json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(automation jobs create) error = %v", err)
	}

	if request.Scope != automationpkg.AutomationScopeWorkspace || request.WorkspaceID != "ws-alpha" {
		t.Fatalf("request scope/workspace = %#v, want workspace ws-alpha", request)
	}
	if request.Schedule.Mode != automationpkg.ScheduleModeEvery || request.Schedule.Interval != "30m" {
		t.Fatalf("request schedule = %#v, want every 30m", request.Schedule)
	}
	if request.Schedule.CatchUpPolicy != automationpkg.SchedulerCatchUpPolicyRunOnce ||
		request.Schedule.MisfireGraceSeconds != 90 {
		t.Fatalf("request schedule reliability = %#v, want run once with 90 second grace", request.Schedule)
	}
	if request.Retry == nil || request.Retry.Strategy != automationpkg.RetryStrategyBackoff ||
		request.Retry.MaxRetries != 3 ||
		request.Retry.BaseDelay != "2s" {
		t.Fatalf("request retry = %#v, want backoff 3 2s", request.Retry)
	}

	var created JobRecord
	if err := json.Unmarshal([]byte(stdout), &created); err != nil {
		t.Fatalf("json.Unmarshal(job create) error = %v", err)
	}
	if created.ID != "job-1" {
		t.Fatalf("created.ID = %q, want %q", created.ID, "job-1")
	}
}

func TestAutomationCreateSupportsLoopTargets(t *testing.T) {
	t.Parallel()

	t.Run("Should create a workspace job with static Loop inputs", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobCreateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if ref != "alpha" {
					t.Fatalf("GetWorkspace ref = %q, want alpha", ref)
				}
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			},
			createAutomationJobFn: func(_ context.Context, got AutomationJobCreateRequest) (JobRecord, error) {
				request = got
				return sampleAutomationJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "create",
			"--name", "release-readiness",
			"--scope", "workspace",
			"--workspace", "alpha",
			"--schedule", "every:30m",
			"--loop", "release-readiness",
			"--loop-input", "channel=stable",
			"--loop-input", "retries=3",
		)
		if err != nil {
			t.Fatalf("automation jobs create Loop target error = %v", err)
		}
		if request.TargetKind != automationpkg.TargetKindLoop || request.AgentName != "" || request.Prompt != "" {
			t.Fatalf("job target union = %#v, want Loop-only target", request)
		}
		if request.LoopTarget == nil || request.LoopTarget.WorkspaceID != "ws-alpha" ||
			request.LoopTarget.LoopName != "release-readiness" ||
			request.LoopTarget.Inputs["channel"] != "stable" {
			t.Fatalf("job Loop target = %#v, want ws-alpha/release-readiness with static inputs", request.LoopTarget)
		}
		if retries, ok := request.LoopTarget.Inputs["retries"].(json.Number); !ok || retries.String() != "3" {
			t.Fatalf("job Loop retries = %#v, want json.Number(3)", request.LoopTarget.Inputs["retries"])
		}
	})

	t.Run("Should pass a fire-time Loop input command", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobCreateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if ref != "alpha" {
					t.Fatalf("GetWorkspace ref = %q, want alpha", ref)
				}
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			},
			createAutomationJobFn: func(_ context.Context, got AutomationJobCreateRequest) (JobRecord, error) {
				request = got
				return sampleAutomationJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "create",
			"--name", "overnight-spec",
			"--scope", "workspace",
			"--workspace", "alpha",
			"--schedule", "every:24h",
			"--loop", "overnight",
			"--loop-input", "channel=nightly",
			"--loop-input-command", "  scripts/next-spec.sh  ",
		)
		if err != nil {
			t.Fatalf("automation jobs create fire-time input command error = %v", err)
		}
		if request.LoopTarget == nil {
			t.Fatal("job Loop target = nil, want a Loop target")
		}
		if got, want := request.LoopTarget.InputCommand, "scripts/next-spec.sh"; got != want {
			t.Fatalf("job Loop input command = %q, want %q", got, want)
		}
		if got, want := request.LoopTarget.Inputs["channel"], "nightly"; got != want {
			t.Fatalf("job Loop static inputs[channel] = %#v, want %#v", got, want)
		}
	})

	t.Run("Should create a global trigger with static and mapped Loop inputs", func(t *testing.T) {
		t.Parallel()

		var request AutomationTriggerCreateRequest
		var workspaceRefs []string
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				workspaceRefs = append(workspaceRefs, ref)
				switch ref {
				case "/workspace/project":
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-current"}}, nil
				case "alpha":
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
				default:
					t.Fatalf("GetWorkspace ref = %q, want current workspace or alpha", ref)
					return WorkspaceDetailRecord{}, nil
				}
			},
			createAutomationTriggerFn: func(
				_ context.Context,
				got AutomationTriggerCreateRequest,
			) (TriggerRecord, error) {
				request = got
				return sampleAutomationTriggerRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "triggers", "create",
			"--name", "deployment-review",
			"--scope", "global",
			"--event", "webhook",
			"--loop", "deployment-review",
			"--loop-workspace", "alpha",
			"--loop-input", "environment=production",
			"--loop-input-mapping", "title={{ .trigger.payload.title }}",
		)
		if err != nil {
			t.Fatalf("automation triggers create Loop target error = %v", err)
		}
		if len(workspaceRefs) != 2 || workspaceRefs[0] != "/workspace/project" || workspaceRefs[1] != "alpha" {
			t.Fatalf("workspace resolution order = %v, want current profile context then Loop target", workspaceRefs)
		}
		if request.TargetKind != automationpkg.TargetKindLoop || request.WorkspaceID != "" ||
			request.AgentName != "" || request.Prompt != "" {
			t.Fatalf("trigger target union = %#v, want global Loop-only target", request)
		}
		if request.LoopTarget == nil || request.LoopTarget.WorkspaceID != "ws-alpha" ||
			request.LoopTarget.LoopName != "deployment-review" ||
			request.LoopTarget.Inputs["environment"] != "production" ||
			request.LoopTarget.InputMapping["title"] != "{{ .trigger.payload.title }}" {
			t.Fatalf("trigger Loop target = %#v, want static and mapped inputs", request.LoopTarget)
		}
	})

	invalidJobs := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "Should reject ambiguous Agent and Loop targets",
			args: []string{"--agent", "coder", "--prompt", "review", "--loop", "release"},
			want: "--agent and --loop cannot be combined",
		},
		{
			name: "Should require a prompt for an Agent target",
			args: []string{"--agent", "coder"},
			want: "--prompt is required with --agent",
		},
		{
			name: "Should reject Agent prompt fields on a Loop target",
			args: []string{"--loop", "release", "--loop-workspace", "alpha", "--prompt", "review"},
			want: "--agent and --prompt must be empty with --loop",
		},
		{
			name: "Should require a Loop name for Loop-only options",
			args: []string{"--loop-input", "channel=stable"},
			want: "--loop is required when Loop target flags are set",
		},
		{
			name: "Should require a Loop workspace for global automation",
			args: []string{"--loop", "release"},
			want: "--loop-workspace is required for a global Loop target",
		},
		{
			name: "Should require --loop for a fire-time input command",
			args: []string{"--loop-input-command", "scripts/next-spec.sh"},
			want: "--loop is required when Loop target flags are set",
		},
		{
			name: "Should reject a blank fire-time input command",
			args: []string{"--loop", "release", "--loop-workspace", "alpha", "--loop-input-command", "   "},
			want: "--loop-input-command must not be blank",
		},
	}
	for _, tt := range invalidJobs {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			createCalls := 0
			deps := newDefaultProfileTestDeps(t, &stubClient{
				getWorkspaceFn: func(_ context.Context, _ string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
				},
				createAutomationJobFn: func(
					_ context.Context,
					_ AutomationJobCreateRequest,
				) (JobRecord, error) {
					createCalls++
					return sampleAutomationJobRecord(), nil
				},
			})
			args := []string{
				"automation", "jobs", "create",
				"--name", "invalid-target",
				"--scope", "global",
				"--schedule", "every:30m",
			}
			args = append(args, tt.args...)
			_, _, err := executeRootCommand(t, deps, args...)
			assertErrorContains(t, err, tt.want)
			if createCalls != 0 {
				t.Fatalf("CreateAutomationJob calls = %d, want 0", createCalls)
			}
		})
	}
}

func TestAutomationSuggestionsResolveWorkspaceAndPreserveStructuredOutput(t *testing.T) {
	t.Parallel()

	pending := sampleAutomationSuggestionRecord()
	resolvedAt := fixedTestNow
	accepted := pending
	accepted.Status = automationpkg.SuggestionStatusAccepted
	accepted.ResolvedAt = &resolvedAt
	dismissed := pending
	dismissed.Status = automationpkg.SuggestionStatusDismissed
	dismissed.ResolvedAt = &resolvedAt
	workspaceLookups := 0
	deps := newDefaultProfileTestDeps(t, &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			workspaceLookups++
			if ref != "alpha" {
				t.Fatalf("GetWorkspace ref = %q, want alpha", ref)
			}
			return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
		},
		listAutomationSuggestionsFn: func(
			_ context.Context,
			workspaceID string,
			status automationpkg.SuggestionStatus,
		) (AutomationSuggestionListRecord, error) {
			if workspaceID != "ws-alpha" || status != automationpkg.SuggestionStatusPending {
				t.Fatalf("ListAutomationSuggestions(%q, %q), want ws-alpha/pending", workspaceID, status)
			}
			return AutomationSuggestionListRecord{Suggestions: []SuggestionRecord{pending}}, nil
		},
		acceptAutomationSuggestionFn: func(
			_ context.Context,
			workspaceID string,
			suggestionID string,
			job *AutomationJobCreateRequest) (AutomationSuggestionAcceptanceRecord, error) {
			if job != nil {
				t.Fatalf("unexpected edit: %+v", job)
			}
			if workspaceID != "ws-alpha" || suggestionID != pending.ID {
				t.Fatalf("AcceptAutomationSuggestion(%q, %q), want ws-alpha/%s", workspaceID, suggestionID, pending.ID)
			}
			return AutomationSuggestionAcceptanceRecord{Suggestion: accepted, Job: accepted.Payload}, nil
		},
		dismissAutomationSuggestionFn: func(
			_ context.Context,
			workspaceID string,
			suggestionID string,
		) (AutomationSuggestionRecord, error) {
			if workspaceID != "ws-alpha" || suggestionID != pending.ID {
				t.Fatalf("DismissAutomationSuggestion(%q, %q), want ws-alpha/%s", workspaceID, suggestionID, pending.ID)
			}
			return AutomationSuggestionRecord{Suggestion: dismissed}, nil
		},
	})

	listOutput, _, err := executeRootCommand(
		t,
		deps,
		"automation", "suggestions", "--workspace", "alpha", "-o", "json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(automation suggestions) error = %v", err)
	}
	var listRecord AutomationSuggestionListRecord
	if err := json.Unmarshal([]byte(listOutput), &listRecord); err != nil {
		t.Fatalf("json.Unmarshal(automation suggestions) error = %v", err)
	}
	if len(listRecord.Suggestions) != 1 || listRecord.Suggestions[0].ID != pending.ID {
		t.Fatalf("suggestion list = %#v, want %s", listRecord, pending.ID)
	}

	acceptOutput, _, err := executeRootCommand(
		t,
		deps,
		"automation", "suggestions", "--workspace", "alpha", "accept", pending.ID, "-o", "json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(automation suggestions accept) error = %v", err)
	}
	var acceptance AutomationSuggestionAcceptanceRecord
	if err := json.Unmarshal([]byte(acceptOutput), &acceptance); err != nil {
		t.Fatalf("json.Unmarshal(automation suggestions accept) error = %v", err)
	}
	if acceptance.Suggestion.Status != automationpkg.SuggestionStatusAccepted ||
		acceptance.Job.ID != pending.Payload.ID {
		t.Fatalf("suggestion acceptance = %#v, want accepted with created Job", acceptance)
	}

	dismissOutput, _, err := executeRootCommand(
		t,
		deps,
		"automation", "suggestions", "--workspace", "alpha", "dismiss", pending.ID, "-o", "toon",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(automation suggestions dismiss) error = %v", err)
	}
	if !strings.Contains(dismissOutput, "automation_suggestion") ||
		!strings.Contains(dismissOutput, string(automationpkg.SuggestionStatusDismissed)) {
		t.Fatalf("dismiss TOON output = %q, want dismissed automation suggestion", dismissOutput)
	}
	if workspaceLookups != 3 {
		t.Fatalf("workspace lookups = %d, want 3 exact command resolutions", workspaceLookups)
	}
}

func TestAutomationSuggestionEdit(t *testing.T) {
	t.Parallel()
	t.Run("Should send the edited schedule in the acceptance request", func(t *testing.T) {
		t.Parallel()
		var edited *AutomationJobCreateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			},
			acceptAutomationSuggestionFn: func(_ context.Context, workspaceID, suggestionID string, job *AutomationJobCreateRequest) (AutomationSuggestionAcceptanceRecord, error) {
				if workspaceID != "ws-alpha" || suggestionID != "s1" {
					t.Fatalf("wrong suggestion: %s/%s", workspaceID, suggestionID)
				}
				edited = job
				return AutomationSuggestionAcceptanceRecord{}, nil
			},
		})
		_, _, err := executeRootCommand(
			t,
			deps,
			"automation",
			"suggestions",
			"--workspace",
			"alpha",
			"accept",
			"s1",
			"--job",
			`{"scope":"workspace","name":"Report","agent_name":"coder","schedule":{"mode":"cron","expr":"0 9 * * 3"}}`,
			"-o",
			"json",
		)
		if err != nil || edited == nil || edited.Schedule.Expr != "0 9 * * 3" {
			t.Fatalf("edit = %+v, %v", edited, err)
		}
	})
}

func TestAutomationJobsUpdateScheduleReliability(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve existing reliability when only the schedule changes", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobUpdateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
				job := sampleAutomationJobRecord()
				job.Schedule.CatchUpPolicy = automationpkg.SchedulerCatchUpPolicyReplay
				job.Schedule.MisfireGraceSeconds = 30
				return job, nil
			},
			updateAutomationJobFn: func(
				_ context.Context,
				_ string,
				got AutomationJobUpdateRequest,
			) (JobRecord, error) {
				request = got
				return sampleAutomationJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "update", "job-1",
			"--schedule", "every:1h",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(automation jobs update schedule) error = %v", err)
		}
		if request.Schedule == nil || request.Schedule.Mode != automationpkg.ScheduleModeEvery ||
			request.Schedule.Interval != "1h" {
			t.Fatalf("request.Schedule = %#v, want every 1h", request.Schedule)
		}
		if request.Schedule.CatchUpPolicy != automationpkg.SchedulerCatchUpPolicyReplay ||
			request.Schedule.MisfireGraceSeconds != 30 {
			t.Fatalf("request.Schedule = %#v, want preserved replay policy with 30 second grace", request.Schedule)
		}
	})

	t.Run("Should preserve the existing recurring schedule when only reliability changes", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobUpdateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getAutomationJobFn: func(_ context.Context, id string) (JobRecord, error) {
				if id != "job-1" {
					t.Fatalf("GetAutomationJob id = %q, want job-1", id)
				}
				job := sampleAutomationJobRecord()
				job.Schedule.CatchUpPolicy = automationpkg.SchedulerCatchUpPolicyReplay
				job.Schedule.MisfireGraceSeconds = 30
				return job, nil
			},
			updateAutomationJobFn: func(
				_ context.Context,
				id string,
				got AutomationJobUpdateRequest,
			) (JobRecord, error) {
				if id != "job-1" {
					t.Fatalf("UpdateAutomationJob id = %q, want job-1", id)
				}
				request = got
				return sampleAutomationJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "update", "job-1",
			"--catch-up-policy", "run_once_on_catchup",
			"--misfire-grace-seconds", "120",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(automation jobs update reliability) error = %v", err)
		}
		if request.Schedule == nil {
			t.Fatal("request.Schedule = nil, want recurring schedule patch")
		}
		if request.Schedule.Mode != automationpkg.ScheduleModeEvery || request.Schedule.Interval != "30m" {
			t.Fatalf("request.Schedule = %#v, want preserved every 30m schedule", request.Schedule)
		}
		if request.Schedule.CatchUpPolicy != automationpkg.SchedulerCatchUpPolicyRunOnce ||
			request.Schedule.MisfireGraceSeconds != 120 {
			t.Fatalf("request.Schedule = %#v, want run once with 120 second grace", request.Schedule)
		}
	})

	t.Run("Should reset an explicit catch up policy to the target default", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobUpdateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
				job := sampleAutomationJobRecord()
				job.Schedule.CatchUpPolicy = automationpkg.SchedulerCatchUpPolicyReplay
				job.Schedule.MisfireGraceSeconds = 30
				return job, nil
			},
			updateAutomationJobFn: func(
				_ context.Context,
				_ string,
				got AutomationJobUpdateRequest,
			) (JobRecord, error) {
				request = got
				return sampleAutomationJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "update", "job-1",
			"--catch-up-policy", "default",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(automation jobs reset catch up policy) error = %v", err)
		}
		if request.Schedule == nil {
			t.Fatal("request.Schedule = nil, want recurring schedule patch")
		}
		if request.Schedule.CatchUpPolicy != "" || request.Schedule.MisfireGraceSeconds != 30 {
			t.Fatalf("request.Schedule = %#v, want default policy with preserved grace", request.Schedule)
		}
	})
}

func TestAutomationJobsCreateInfersWorkspaceForWorkspaceScope(t *testing.T) {
	t.Parallel()

	t.Run("Should infer a workspace for workspace scope", func(t *testing.T) {
		t.Parallel()

		var captured AutomationJobCreateRequest
		_, _, err := executeRootCommand(
			t,
			newDefaultProfileTestDeps(t, &stubClient{
				getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					if ref != "/workspace/project" {
						t.Fatalf("GetWorkspace() ref = %q, want cwd", ref)
					}
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-cwd"}}, nil
				},
				createAutomationJobFn: func(
					_ context.Context,
					request AutomationJobCreateRequest,
				) (JobRecord, error) {
					captured = request
					return sampleAutomationJobRecord(), nil
				},
			}),
			"automation", "jobs", "create",
			"--name", "nightly-review",
			"--scope", "workspace",
			"--schedule", "every:30m",
			"--agent", "coder",
			"--prompt", "review repo",
		)
		if err != nil {
			t.Fatalf("automation jobs create error = %v", err)
		}
		if captured.WorkspaceID != "ws-cwd" {
			t.Fatalf("request.WorkspaceID = %q, want ws-cwd", captured.WorkspaceID)
		}
	})
}

func TestAutomationJobsCreateSupportsHumanOutput(t *testing.T) {
	t.Parallel()

	deps := newDefaultProfileTestDeps(t, &stubClient{
		createAutomationJobFn: func(context.Context, AutomationJobCreateRequest) (JobRecord, error) {
			return sampleAutomationJobRecord(), nil
		},
	})

	humanOut, _, err := executeRootCommand(
		t,
		deps,
		"automation", "jobs", "create",
		"--name", "nightly-review",
		"--scope", "global",
		"--schedule", "every:30m",
		"--agent", "coder",
		"--prompt", "review repo",
		"-o", "human",
	)
	if err != nil {
		t.Fatalf("automation jobs create human error = %v", err)
	}
	if !strings.Contains(humanOut, "Automation Job") || !strings.Contains(humanOut, "nightly-review") ||
		!strings.Contains(humanOut, "default") {
		t.Fatalf("human output = %q, want Automation Job details", humanOut)
	}
}

func TestAutomationTriggersCreateParsesFilters(t *testing.T) {
	t.Parallel()

	var request AutomationTriggerCreateRequest
	deps := newDefaultProfileTestDeps(t, &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			if ref != "alpha" {
				t.Fatalf("GetWorkspace ref = %q, want %q", ref, "alpha")
			}
			return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
		},
		createAutomationTriggerFn: func(_ context.Context, got AutomationTriggerCreateRequest) (TriggerRecord, error) {
			request = got
			return sampleAutomationTriggerRecord(), nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"automation", "triggers", "create",
		"--name", "branch-review",
		"--scope", "workspace",
		"--workspace", "alpha",
		"--event", "session.stopped",
		"--filter", "data.branch=main,data.repo=compozy",
		"--agent", "coder",
		"--prompt", `review {{ index .Data "session_id" }}`,
		"-o", "json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(automation triggers create) error = %v", err)
	}

	if request.Scope != automationpkg.AutomationScopeWorkspace || request.WorkspaceID != "ws-alpha" {
		t.Fatalf("request scope/workspace = %#v, want workspace ws-alpha", request)
	}
	if request.Filter["data.branch"] != "main" || request.Filter["data.repo"] != "compozy" {
		t.Fatalf("request.Filter = %#v, want parsed filter map", request.Filter)
	}

	var created TriggerRecord
	if err := json.Unmarshal([]byte(stdout), &created); err != nil {
		t.Fatalf("json.Unmarshal(trigger create) error = %v", err)
	}
	if created.ID != "trg-1" {
		t.Fatalf("created.ID = %q, want %q", created.ID, "trg-1")
	}
}

func TestAutomationTriggersCreateRejectsMalformedFilter(t *testing.T) {
	t.Parallel()

	_, _, err := executeRootCommand(
		t,
		newDefaultProfileTestDeps(t, &stubClient{}),
		"automation", "triggers", "create",
		"--name", "branch-review",
		"--scope", "global",
		"--event", "session.stopped",
		"--filter", "data.branch",
		"--agent", "coder",
		"--prompt", `review {{ index .Data "session_id" }}`,
	)
	if err == nil || !strings.Contains(err.Error(), "invalid filter") {
		t.Fatalf("malformed filter error = %v, want invalid filter", err)
	}
}

func TestAutomationJobUpdateSurfacesConfigBackedMutationError(t *testing.T) {
	t.Parallel()

	expected := "automation validation error: config-backed automation jobs only accept enabled updates"
	deps := newDefaultProfileTestDeps(t, &stubClient{
		updateAutomationJobFn: func(context.Context, string, AutomationJobUpdateRequest) (JobRecord, error) {
			return JobRecord{}, errors.New(expected)
		},
	})

	_, _, err := executeRootCommand(
		t,
		deps,
		"automation", "jobs", "update", "job-config",
		"--prompt", "changed",
	)
	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("config-backed update error = %v, want %q", err, expected)
	}
}

func TestAutomationJobsListAndUpdateCommands(t *testing.T) {
	t.Parallel()

	var (
		listQuery     AutomationJobQuery
		updateRequest AutomationJobUpdateRequest
		workspaceRefs []string
	)

	deps := newDefaultProfileTestDeps(t, &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			workspaceRefs = append(workspaceRefs, ref)
			switch ref {
			case "alpha":
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			case "/workspace/project":
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-current"}}, nil
			default:
				t.Fatalf("GetWorkspace ref = %q, want alpha or current workspace", ref)
				return WorkspaceDetailRecord{}, nil
			}
		},
		listAutomationJobsFn: func(_ context.Context, query AutomationJobQuery) (AutomationJobListRecord, error) {
			listQuery = query
			return AutomationJobListRecord{
				Jobs: []JobRecord{sampleAutomationJobRecord()},
				Page: contract.CountedCursorPagePayload{
					Total:      4,
					Limit:      query.Limit,
					HasMore:    true,
					NextCursor: "job-next",
				},
			}, nil
		},
		updateAutomationJobFn: func(_ context.Context, _ string, request AutomationJobUpdateRequest) (JobRecord, error) {
			updateRequest = request
			updated := sampleAutomationJobRecord()
			updated.Name = *request.Name
			updated.Prompt = *request.Prompt
			updated.Schedule = request.Schedule
			updated.Retry = *request.Retry
			updated.Enabled = *request.Enabled
			return updated, nil
		},
	})
	jobCursor := automationJobCursorForTest(t, AutomationJobQuery{
		Scope:       automationpkg.AutomationScopeWorkspace,
		WorkspaceID: "ws-alpha",
		Source:      automationpkg.JobSourcePackage,
		Enabled:     new(false),
		LoopName:    "triage",
		Search:      "digest",
	})

	listJSON, _, err := executeRootCommand(
		t,
		deps,
		"automation", "jobs",
		"--scope", "workspace",
		"--workspace", "alpha",
		"--source", "package",
		"--enabled=false",
		"--loop", "triage",
		"--target", "loop",
		"--query", "digest",
		"--cursor", jobCursor,
		"--limit", "3",
		"-o", "json",
	)
	if err != nil {
		t.Fatalf("automation jobs list error = %v", err)
	}

	var listed contract.JobsResponse
	if err := json.Unmarshal([]byte(listJSON), &listed); err != nil {
		t.Fatalf("json.Unmarshal(job list) error = %v", err)
	}
	if len(listed.Jobs) != 1 || listQuery.Scope != automationpkg.AutomationScopeWorkspace ||
		listQuery.WorkspaceID != "ws-alpha" ||
		listQuery.Source != automationpkg.JobSourcePackage ||
		listQuery.Enabled == nil || *listQuery.Enabled ||
		listQuery.LoopName != "triage" || listQuery.Target != "loop" ||
		listQuery.Search != "digest" ||
		listQuery.Cursor != jobCursor ||
		listQuery.Limit != 3 {
		t.Fatalf("listQuery = %#v, want resolved scope/workspace/source/limit", listQuery)
	}

	updatedJSON, _, err := executeRootCommand(
		t,
		deps,
		"automation", "jobs", "update", "job-1",
		"--name", "nightly-digest",
		"--prompt", "digest repo activity",
		"--schedule", "at:2026-04-15T15:00",
		"--retry", "none",
		"--enabled=false",
		"-o", "json",
	)
	if err != nil {
		t.Fatalf("automation jobs update error = %v", err)
	}

	var updated JobRecord
	if err := json.Unmarshal([]byte(updatedJSON), &updated); err != nil {
		t.Fatalf("json.Unmarshal(job update) error = %v", err)
	}
	if updated.Name != "nightly-digest" || updated.AgentName != "coder" || updated.WorkspaceID != "ws-alpha" ||
		updated.Schedule == nil ||
		updated.Schedule.Mode != automationpkg.ScheduleModeAt {
		t.Fatalf("updated job = %#v, want updated values", updated)
	}
	if updateRequest.Schedule == nil || updateRequest.Schedule.Mode != automationpkg.ScheduleModeAt ||
		updateRequest.Schedule.Time != "2026-04-15T15:00:00Z" {
		t.Fatalf("updateRequest.Schedule = %#v, want normalized at schedule", updateRequest.Schedule)
	}
	if updateRequest.Retry == nil || updateRequest.Retry.Strategy != automationpkg.RetryStrategyNone {
		t.Fatalf("updateRequest.Retry = %#v, want retry none", updateRequest.Retry)
	}
	if updateRequest.Enabled == nil || *updateRequest.Enabled {
		t.Fatalf("updateRequest.Enabled = %#v, want false pointer", updateRequest.Enabled)
	}
	if len(workspaceRefs) != 2 || workspaceRefs[0] != "alpha" || workspaceRefs[1] != "/workspace/project" {
		t.Fatalf("workspace resolution order = %v, want list override then update profile context", workspaceRefs)
	}
}

func TestAutomationCommandsSupportToonOutput(t *testing.T) {
	t.Parallel()

	deps := newDefaultProfileTestDeps(t, &stubClient{
		listAutomationJobsFn: func(_ context.Context, query AutomationJobQuery) (AutomationJobListRecord, error) {
			return AutomationJobListRecord{
				Jobs: []JobRecord{sampleAutomationJobRecord()},
				Page: contract.CountedCursorPagePayload{Total: 1, Limit: query.Limit},
			}, nil
		},
		getAutomationTriggerFn: func(context.Context, string) (TriggerRecord, error) {
			return sampleAutomationTriggerRecord(), nil
		},
		listAutomationRunsFn: func(context.Context, AutomationRunQuery) (AutomationRunListRecord, error) {
			return AutomationRunListRecord{
				Runs: []RunRecord{sampleAutomationRunRecord()},
				Page: &contract.CursorPagePayload{Limit: 50, HasMore: true, NextCursor: "next-runs"},
			}, nil
		},
	})

	jobsToon, _, err := executeRootCommand(t, deps, "automation", "jobs", "-o", "toon")
	if err != nil {
		t.Fatalf("automation jobs toon error = %v", err)
	}
	if !strings.Contains(
		jobsToon,
		"automation_jobs[1]{id,profile_name,name,scope,workspace_id,schedule,agent_name,enabled,source,next_run,last_run_status,last_run_started_at}:",
	) || !strings.Contains(jobsToon, "default") {
		t.Fatalf("jobs toon output = %q, want automation_jobs TOON array", jobsToon)
	}

	triggerToon, _, err := executeRootCommand(t, deps, "automation", "triggers", "get", "trg-1", "-o", "toon")
	if err != nil {
		t.Fatalf("automation triggers get toon error = %v", err)
	}
	if !strings.Contains(
		triggerToon,
		"automation_trigger{id,profile_name,name,scope,workspace_id,agent_name,event,enabled,source,retry,fire_limit,webhook_id,endpoint_slug,webhook_path,created_at,updated_at,prompt,last_run_status,last_run_started_at}:",
	) || !strings.Contains(triggerToon, "default") {
		t.Fatalf("trigger toon output = %q, want automation_trigger TOON object", triggerToon)
	}

	runsToon, _, err := executeRootCommand(t, deps, "automation", "runs", "-o", "toon")
	if err != nil {
		t.Fatalf("automation runs toon error = %v", err)
	}
	if !strings.Contains(
		runsToon,
		"automation_runs[1]{id,profile_name,target,status,attempt,session_id,scheduled_at,started_at,ended_at,error,delivery_error}:",
	) || !strings.Contains(runsToon, "default") {
		t.Fatalf("runs toon output = %q, want automation_runs TOON array", runsToon)
	}
	for _, format := range []string{"human", "toon", "jsonl"} {
		t.Run("Should print the continuation page in "+format+" output", func(t *testing.T) {
			output, _, err := executeRootCommand(t, deps, "automation", "runs", "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			if format == "jsonl" {
				lines := strings.Split(strings.TrimSpace(output), "\n")
				var footer struct {
					Type string                     `json:"type"`
					Page contract.CursorPagePayload `json:"page"`
				}
				if err := json.Unmarshal([]byte(lines[len(lines)-1]), &footer); err != nil {
					t.Fatalf("decode JSONL page footer from %q: %v", output, err)
				}
				if footer.Type != "page" || footer.Page.NextCursor != "next-runs" || !footer.Page.HasMore ||
					footer.Page.Limit != 50 {
					t.Fatalf("run page = %#v", footer)
				}
				return
			}
			if format == "toon" {
				_, page, found := strings.Cut(output, "page{returned,limit,has_more,next_cursor}:\n")
				if !found || strings.TrimSpace(page) != "1,50,true,next-runs" {
					t.Fatalf("missing or incorrect TOON continuation page: %s", output)
				}
				return
			}
			_, page, found := strings.Cut(output, "Page\n")
			if !found {
				t.Fatalf("missing continuation page: %s", output)
			}
			normalizedPage := "\n"
			for line := range strings.SplitSeq(page, "\n") {
				normalizedPage += strings.Join(strings.Fields(line), " ") + "\n"
			}
			for _, line := range []string{"Limit: 50", "Has More: true", "Next Cursor: next-runs"} {
				if !strings.Contains(normalizedPage, "\n"+line+"\n") {
					t.Fatalf("continuation page missing %q: %s", line, page)
				}
			}
		})
	}
}

func TestAutomationAdditionalCommandsAndQueries(t *testing.T) {
	t.Parallel()

	var (
		listTriggerQuery     AutomationTriggerQuery
		jobHistoryQuery      AutomationRunQuery
		updateTriggerRequest AutomationTriggerUpdateRequest
		runsQuery            AutomationRunQuery
	)

	deps := newDefaultProfileTestDeps(t, &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			switch ref {
			case "alpha":
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			case "/workspace/project":
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-project"}}, nil
			default:
				t.Fatalf("GetWorkspace ref = %q, want alpha or the current workspace", ref)
				return WorkspaceDetailRecord{}, nil
			}
		},
		listAutomationTriggersFn: func(_ context.Context, query AutomationTriggerQuery) (AutomationTriggerListRecord, error) {
			listTriggerQuery = query
			return AutomationTriggerListRecord{
				Triggers: []TriggerRecord{sampleAutomationTriggerRecord()},
				Page: contract.CountedCursorPagePayload{
					Total:      3,
					Limit:      query.Limit,
					HasMore:    true,
					NextCursor: "trigger-next",
				},
			}, nil
		},
		getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
			return sampleAutomationJobRecord(), nil
		},
		deleteAutomationJobFn: func(context.Context, string) error {
			return nil
		},
		triggerAutomationJobFn: func(context.Context, string, ...time.Duration) (RunRecord, error) {
			return sampleAutomationRunRecord(), nil
		},
		automationJobRunsFn: func(_ context.Context, _ string, query AutomationRunQuery) (AutomationRunListRecord, error) {
			jobHistoryQuery = query
			return AutomationRunListRecord{Runs: []RunRecord{sampleAutomationRunRecord()}}, nil
		},
		getAutomationTriggerFn: func(context.Context, string) (TriggerRecord, error) {
			return sampleAutomationTriggerRecord(), nil
		},
		updateAutomationTriggerFn: func(_ context.Context, _ string, request AutomationTriggerUpdateRequest) (TriggerRecord, error) {
			updateTriggerRequest = request
			updated := sampleAutomationTriggerRecord()
			updated.Prompt = *request.Prompt
			updated.Enabled = *request.Enabled
			return updated, nil
		},
		deleteAutomationTriggerFn: func(context.Context, string) error {
			return nil
		},
		automationTriggerRunsFn: func(context.Context, string, AutomationRunQuery) (AutomationRunListRecord, error) {
			return AutomationRunListRecord{Runs: []RunRecord{sampleAutomationRunRecord()}}, nil
		},
		listAutomationRunsFn: func(_ context.Context, query AutomationRunQuery) (AutomationRunListRecord, error) {
			runsQuery = query
			return AutomationRunListRecord{Runs: []RunRecord{sampleAutomationRunRecord()}}, nil
		},
		getAutomationRunFn: func(context.Context, string) (RunRecord, error) {
			return sampleAutomationRunRecord(), nil
		},
	})
	triggerCursor := automationTriggerCursorForTest(t, AutomationTriggerQuery{
		Scope:       automationpkg.AutomationScopeWorkspace,
		WorkspaceID: "ws-alpha",
		Event:       "webhook",
		Source:      automationpkg.JobSourcePackage,
		Enabled:     new(true),
		LoopName:    "triage",
		Search:      "review",
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"automation",
		"triggers",
		"--scope",
		"workspace",
		"--workspace",
		"alpha",
		"--event",
		"webhook",
		"--source",
		"package",
		"--enabled=true",
		"--loop",
		"triage",
		"--query",
		"review",
		"--cursor",
		triggerCursor,
		"--limit",
		"2",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("automation triggers list error = %v", err)
	}
	var listed contract.TriggersResponse
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
		t.Fatalf("json.Unmarshal(trigger list) error = %v", err)
	}
	if len(listed.Triggers) != 1 || listTriggerQuery.WorkspaceID != "ws-alpha" ||
		listTriggerQuery.Scope != automationpkg.AutomationScopeWorkspace ||
		listTriggerQuery.Event != "webhook" ||
		listTriggerQuery.Source != automationpkg.JobSourcePackage ||
		listTriggerQuery.Enabled == nil || !*listTriggerQuery.Enabled ||
		listTriggerQuery.LoopName != "triage" ||
		listTriggerQuery.Search != "review" ||
		listTriggerQuery.Cursor != triggerCursor ||
		listTriggerQuery.Limit != 2 {
		t.Fatalf("listTriggerQuery = %#v, want resolved workspace/event/source/limit", listTriggerQuery)
	}

	jobHuman, _, err := executeRootCommand(t, deps, "automation", "jobs", "get", "job-1", "-o", "human")
	if err != nil {
		t.Fatalf("automation jobs get human error = %v", err)
	}
	if !strings.Contains(jobHuman, "Automation Job") {
		t.Fatalf("job human output = %q, want Automation Job section", jobHuman)
	}

	deletedJob, _, err := executeRootCommand(t, deps, "automation", "jobs", "delete", "job-1", "-o", "json")
	if err != nil {
		t.Fatalf("automation jobs delete error = %v", err)
	}
	var deleted JobRecord
	if err := json.Unmarshal([]byte(deletedJob), &deleted); err != nil {
		t.Fatalf("json.Unmarshal(job delete) error = %v", err)
	}
	if deleted.ID != "job-1" {
		t.Fatalf("deleted job = %#v, want job-1", deleted)
	}

	triggeredRun, _, err := executeRootCommand(t, deps, "automation", "jobs", "trigger", "job-1", "-o", "json")
	if err != nil {
		t.Fatalf("automation jobs trigger error = %v", err)
	}
	var run RunRecord
	if err := json.Unmarshal([]byte(triggeredRun), &run); err != nil {
		t.Fatalf("json.Unmarshal(job trigger) error = %v", err)
	}
	if run.ID != "run-1" {
		t.Fatalf("triggered run = %#v, want run-1", run)
	}

	_, _, err = executeRootCommand(
		t,
		deps,
		"automation",
		"jobs",
		"history",
		"job-1",
		"--status",
		"completed",
		"--since",
		"1h",
		"--until",
		"30m",
		"--last",
		"2",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("automation jobs history error = %v", err)
	}
	if jobHistoryQuery.Status != automationpkg.RunCompleted || jobHistoryQuery.Limit != 2 ||
		jobHistoryQuery.Since.IsZero() ||
		jobHistoryQuery.Until.IsZero() {
		t.Fatalf("jobHistoryQuery = %#v, want parsed run filters", jobHistoryQuery)
	}

	updatedTriggerJSON, _, err := executeRootCommand(
		t,
		deps,
		"automation", "triggers", "update", "trg-1",
		"--prompt", `inspect {{ index .Data "session_id" }}`,
		"--event", "webhook",
		"--filter", "data.branch=main",
		"--retry", "backoff",
		"--enabled=false",
		"--webhook-id", "wbh_123",
		"--endpoint-slug", "branch-review",
		"--webhook-secret-value", "shared-secret",
		"-o", "json",
	)
	if err != nil {
		t.Fatalf("automation triggers update error = %v", err)
	}
	var updated TriggerRecord
	if err := json.Unmarshal([]byte(updatedTriggerJSON), &updated); err != nil {
		t.Fatalf("json.Unmarshal(trigger update) error = %v", err)
	}
	if updated.ID != "trg-1" ||
		updateTriggerRequest.Event == nil ||
		*updateTriggerRequest.Event != "webhook" ||
		updateTriggerRequest.Retry == nil ||
		updateTriggerRequest.Retry.Strategy != automationpkg.RetryStrategyBackoff ||
		updateTriggerRequest.Filter["data.branch"] != "main" ||
		updateTriggerRequest.WebhookID == nil ||
		*updateTriggerRequest.WebhookID != "wbh_123" ||
		updateTriggerRequest.EndpointSlug == nil ||
		*updateTriggerRequest.EndpointSlug != "branch-review" ||
		updateTriggerRequest.WebhookSecretValue == nil ||
		*updateTriggerRequest.WebhookSecretValue != "shared-secret" {
		t.Fatalf("updateTriggerRequest = %#v, want parsed trigger update request", updateTriggerRequest)
	}

	deletedTriggerJSON, _, err := executeRootCommand(t, deps, "automation", "triggers", "delete", "trg-1", "-o", "json")
	if err != nil {
		t.Fatalf("automation triggers delete error = %v", err)
	}
	var deletedTrigger TriggerRecord
	if err := json.Unmarshal([]byte(deletedTriggerJSON), &deletedTrigger); err != nil {
		t.Fatalf("json.Unmarshal(trigger delete) error = %v", err)
	}
	if deletedTrigger.ID != "trg-1" {
		t.Fatalf("deleted trigger = %#v, want trg-1", deletedTrigger)
	}

	triggerHistoryHuman, _, err := executeRootCommand(
		t,
		deps,
		"automation",
		"triggers",
		"history",
		"trg-1",
		"--status",
		"completed",
		"--last",
		"1",
		"-o",
		"human",
	)
	if err != nil {
		t.Fatalf("automation triggers history human error = %v", err)
	}
	if !strings.Contains(triggerHistoryHuman, "Automation Runs") {
		t.Fatalf("trigger history human output = %q, want Automation Runs table", triggerHistoryHuman)
	}

	_, _, err = executeRootCommand(
		t,
		deps,
		"automation",
		"runs",
		"--job-id",
		"job-1",
		"--trigger-id",
		"trg-1",
		"--status",
		"completed",
		"--since",
		"1h",
		"--until",
		"30m",
		"--last",
		"4",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("automation runs list error = %v", err)
	}
	if runsQuery.JobID != "job-1" || runsQuery.TriggerID != "trg-1" || runsQuery.Status != automationpkg.RunCompleted ||
		runsQuery.Limit != 4 {
		t.Fatalf("runsQuery = %#v, want parsed runs query", runsQuery)
	}

	runHuman, _, err := executeRootCommand(t, deps, "automation", "runs", "get", "run-1", "-o", "human")
	if err != nil {
		t.Fatalf("automation runs get human error = %v", err)
	}
	if !strings.Contains(runHuman, "Automation Run") {
		t.Fatalf("run human output = %q, want Automation Run section", runHuman)
	}
}

func TestAutomationHelperFormattingAndParsing(t *testing.T) {
	t.Parallel()

	for _, filter := range []struct{ name, since, until string }{
		{name: "since", since: "1h"}, {name: "until", until: "1h"},
	} {
		t.Run("Should reject relative "+filter.name+" during continuation", func(t *testing.T) {
			_, err := parseAutomationRunListQuery(
				"",
				filter.since,
				filter.until,
				50,
				"next-page",
				func() time.Time { return fixedTestNow },
			)
			if err == nil || !strings.Contains(err.Error(), "RFC3339") {
				t.Fatalf("relative continuation error = %v", err)
			}
		})
	}

	if _, err := parseAutomationRunListQuery("", "2026-04-15T15:00:00Z", "", 50, "next-page", nil); err != nil {
		t.Fatal(err)
	}

	normalized, err := normalizeAutomationAtTime("2026-04-15T15:00")
	if err != nil {
		t.Fatalf("normalizeAutomationAtTime() error = %v", err)
	}
	if normalized != "2026-04-15T15:00:00Z" {
		t.Fatalf("normalizeAutomationAtTime() = %q, want %q", normalized, "2026-04-15T15:00:00Z")
	}

	if _, err := normalizeAutomationAtTime("bad"); err == nil {
		t.Fatal("normalizeAutomationAtTime(bad) error = nil, want non-nil")
	}

	since, err := parseAutomationOptionalTimeFlag("1h", "since", func() time.Time { return fixedTestNow })
	if err != nil {
		t.Fatalf("parseAutomationOptionalTimeFlag() error = %v", err)
	}
	if want := fixedTestNow.Add(-time.Hour); !since.Equal(want) {
		t.Fatalf("parseAutomationOptionalTimeFlag() = %v, want %v", since, want)
	}

	if _, err := parseAutomationOptionalTimeFlag("-1h", "since", func() time.Time { return fixedTestNow }); err == nil {
		t.Fatal("parseAutomationOptionalTimeFlag(-1h) error = nil, want non-nil")
	}

	if source, err := parseOptionalAutomationSource("dynamic"); err != nil || source != automationpkg.JobSourceDynamic {
		t.Fatalf("parseOptionalAutomationSource() = %q, %v", source, err)
	}
	if status, err := parseOptionalAutomationRunStatus(
		"completed",
	); err != nil ||
		status != automationpkg.RunCompleted {
		t.Fatalf("parseOptionalAutomationRunStatus() = %q, %v", status, err)
	}

	triggerListHuman, err := automationTriggerListBundle(AutomationTriggerListRecord{
		Triggers: []TriggerRecord{sampleAutomationTriggerRecord()},
		Page:     contract.CountedCursorPagePayload{Total: 1, Limit: automationpkg.DefaultListLimit},
	}, nil).human()
	if err != nil {
		t.Fatalf("automationTriggerListBundle().human() error = %v", err)
	}
	if !strings.Contains(triggerListHuman, "Automation Triggers") {
		t.Fatalf("trigger list human output = %q, want Automation Triggers title", triggerListHuman)
	}

	runBundleHuman, err := automationRunBundle(sampleAutomationRunRecord()).human()
	if err != nil {
		t.Fatalf("automationRunBundle().human() error = %v", err)
	}
	if !strings.Contains(runBundleHuman, "Automation Run") || !strings.Contains(runBundleHuman, "job:job-1") ||
		!strings.Contains(runBundleHuman, "default") {
		t.Fatalf("run bundle human output = %q, want Automation Run details", runBundleHuman)
	}

	if got := formatAutomationSchedule(
		&automationpkg.ScheduleSpec{Mode: automationpkg.ScheduleModeCron, Expr: "0 9 * * *"},
	); got != "cron:0 9 * * *" {
		t.Fatalf("formatAutomationSchedule(cron) = %q, want cron prefix", got)
	}
	if got := displayTriggerEndpoint(
		new(sampleAutomationTriggerRecord()),
	); !strings.Contains(
		got,
		"/api/webhooks/workspaces/ws-alpha/",
	) {
		t.Fatalf("displayTriggerEndpoint() = %q, want workspace webhook path", got)
	}
	if got := displayRunTarget(sampleAutomationRunRecord()); got != "job:job-1" {
		t.Fatalf("displayRunTarget() = %q, want job target", got)
	}
}

func TestAutomationJobsUpdateLoopInputCommand(t *testing.T) {
	t.Parallel()

	loopJobRecord := func() JobRecord {
		job := sampleAutomationJobRecord()
		job.AgentName = ""
		job.Prompt = ""
		job.TargetKind = automationpkg.TargetKindLoop
		job.LoopTarget = &automationpkg.LoopTarget{
			WorkspaceID: "ws-alpha",
			LoopName:    "overnight",
			Inputs:      map[string]any{"channel": "nightly"},
		}
		return job
	}

	t.Run("Should patch only the Loop input command field", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobUpdateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
				return loopJobRecord(), nil
			},
			updateAutomationJobFn: func(
				_ context.Context,
				_ string,
				got AutomationJobUpdateRequest,
			) (JobRecord, error) {
				request = got
				return loopJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "update", "job-1",
			"--loop-input-command", "scripts/next-spec.sh",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(automation jobs update loop input command) error = %v", err)
		}
		if request.LoopTarget != nil {
			t.Fatalf(
				"request.LoopTarget = %#v, want nil so the daemon keeps the stored target",
				request.LoopTarget,
			)
		}
		if request.LoopInputCommand == nil {
			t.Fatal("request.LoopInputCommand = nil, want the command-only patch")
		}
		if got, want := *request.LoopInputCommand, "scripts/next-spec.sh"; got != want {
			t.Fatalf("request.LoopInputCommand = %q, want %q", got, want)
		}
	})

	t.Run("Should clear the Loop input command with an empty value", func(t *testing.T) {
		t.Parallel()

		var request AutomationJobUpdateRequest
		job := loopJobRecord()
		job.LoopTarget.InputCommand = "scripts/previous.sh"
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
				return job, nil
			},
			updateAutomationJobFn: func(
				_ context.Context,
				_ string,
				got AutomationJobUpdateRequest,
			) (JobRecord, error) {
				request = got
				return job, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "update", "job-1",
			"--loop-input-command", "",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(automation jobs clear loop input command) error = %v", err)
		}
		if request.LoopTarget != nil {
			t.Fatalf("request.LoopTarget = %#v, want nil for the command-only clear", request.LoopTarget)
		}
		if request.LoopInputCommand == nil {
			t.Fatal("request.LoopInputCommand = nil, want the cleared command field")
		}
		if got := *request.LoopInputCommand; got != "" {
			t.Fatalf("request.LoopInputCommand = %q, want empty", got)
		}
	})

	t.Run("Should reject a fire-time input command on an Agent target job", func(t *testing.T) {
		t.Parallel()

		updateCalls := 0
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
				return sampleAutomationJobRecord(), nil
			},
			updateAutomationJobFn: func(
				_ context.Context,
				_ string,
				_ AutomationJobUpdateRequest,
			) (JobRecord, error) {
				updateCalls++
				return sampleAutomationJobRecord(), nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"automation", "jobs", "update", "job-1",
			"--loop-input-command", "scripts/next-spec.sh",
			"-o", "json",
		)
		assertErrorContains(t, err, "--loop-input-command requires a Loop target job")
		if updateCalls != 0 {
			t.Fatalf("UpdateAutomationJob calls = %d, want 0", updateCalls)
		}
	})
}

func sampleAutomationJobRecord() JobRecord {
	nextRun := fixedTestNow.Add(time.Hour)
	return JobRecord{
		ID:          "job-1",
		ProfileName: "default",
		Scope:       automationpkg.AutomationScopeWorkspace,
		Name:        "nightly-review",
		AgentName:   "coder",
		WorkspaceID: "ws-alpha",
		Prompt:      "review repo",
		Schedule: &automationpkg.ScheduleSpec{
			Mode:     automationpkg.ScheduleModeEvery,
			Interval: "30m",
		},
		Enabled:   true,
		Retry:     automationpkg.DefaultRetryConfig(),
		FireLimit: automationpkg.DefaultFireLimitConfig(),
		Source:    automationpkg.JobSourceDynamic,
		CreatedAt: fixedTestNow,
		UpdatedAt: fixedTestNow,
		NextRun:   &nextRun,
	}
}

func sampleAutomationSuggestionRecord() SuggestionRecord {
	return SuggestionRecord{
		ID:          "suggestion-1",
		WorkspaceID: "ws-alpha",
		Source:      automationpkg.SuggestionSourceCatalog,
		DedupKey:    "catalog:v1:daily-workspace-briefing",
		Status:      automationpkg.SuggestionStatusPending,
		Payload:     sampleAutomationJobRecord(),
		CreatedAt:   fixedTestNow,
	}
}

func automationJobCursorForTest(t *testing.T, query AutomationJobQuery) string {
	t.Helper()

	query.ReadScope = store.ReadScope{ProfileID: store.DefaultProfileID}

	source := query.Source
	if source == "" {
		source = automationpkg.JobSourceDynamic
	}
	enabled := query.Enabled != nil && *query.Enabled
	jobs := make([]automationpkg.Job, 0, 2)
	for index, name := range []string{"digest-alpha", "digest-bravo"} {
		jobs = append(jobs, automationpkg.Job{
			ID:          fmt.Sprintf("job-cursor-%d", index),
			ProfileID:   store.DefaultProfileID,
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        name,
			WorkspaceID: "ws-alpha",
			Source:      source,
			Enabled:     enabled,
			TargetKind:  automationpkg.TargetKindLoop,
			LoopTarget:  &automationpkg.LoopTarget{WorkspaceID: "ws-alpha", LoopName: "triage"},
		})
	}
	query.Limit = 1
	page, err := automationpkg.BuildJobListPage(jobs, query)
	if err != nil {
		t.Fatalf("BuildJobListPage() error = %v", err)
	}
	if page.NextCursor == "" {
		t.Fatal("BuildJobListPage().NextCursor = empty")
	}
	return page.NextCursor
}

func automationTriggerCursorForTest(t *testing.T, query AutomationTriggerQuery) string {
	t.Helper()

	query.ReadScope = store.ReadScope{ProfileID: store.DefaultProfileID}

	source := query.Source
	if source == "" {
		source = automationpkg.JobSourceDynamic
	}
	enabled := query.Enabled != nil && *query.Enabled
	triggers := make([]automationpkg.Trigger, 0, 2)
	for index, name := range []string{"review-alpha", "review-bravo"} {
		triggers = append(triggers, automationpkg.Trigger{
			ID:          fmt.Sprintf("trigger-cursor-%d", index),
			ProfileID:   store.DefaultProfileID,
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        name,
			WorkspaceID: "ws-alpha",
			Event:       "webhook",
			Source:      source,
			Enabled:     enabled,
			TargetKind:  automationpkg.TargetKindLoop,
			LoopTarget:  &automationpkg.LoopTarget{WorkspaceID: "ws-alpha", LoopName: "triage"},
		})
	}
	query.Limit = 1
	page, err := automationpkg.BuildTriggerListPage(triggers, query)
	if err != nil {
		t.Fatalf("BuildTriggerListPage() error = %v", err)
	}
	if page.NextCursor == "" {
		t.Fatal("BuildTriggerListPage().NextCursor = empty")
	}
	return page.NextCursor
}

func sampleAutomationTriggerRecord() TriggerRecord {
	return TriggerRecord{
		ID:           "trg-1",
		ProfileName:  "default",
		Scope:        automationpkg.AutomationScopeWorkspace,
		Name:         "branch-review",
		AgentName:    "coder",
		WorkspaceID:  "ws-alpha",
		Prompt:       `review {{ index .Data "session_id" }}`,
		Event:        "webhook",
		Filter:       map[string]string{"data.branch": "main"},
		Enabled:      true,
		Retry:        automationpkg.DefaultRetryConfig(),
		FireLimit:    automationpkg.DefaultFireLimitConfig(),
		Source:       automationpkg.JobSourceDynamic,
		WebhookID:    "wbh_123",
		EndpointSlug: "branch-review",
		CreatedAt:    fixedTestNow,
		UpdatedAt:    fixedTestNow,
	}
}

func sampleAutomationRunRecord() RunRecord {
	started := fixedTestNow
	ended := fixedTestNow.Add(2 * time.Minute)
	return RunRecord{
		ID:          "run-1",
		ProfileName: "default",
		JobID:       "job-1",
		SessionID:   "sess-1",
		Status:      automationpkg.RunCompleted,
		Attempt:     1,
		StartedAt:   &started,
		EndedAt:     &ended,
	}
}

func TestAutomationListLastRunOutput(t *testing.T) {
	t.Parallel()
	t.Run("Should render latest runs consistently in both automation lists", func(t *testing.T) {
		t.Parallel()
		fixed := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
		for _, tc := range []struct {
			name  string
			run   *contract.AutomationLastRunPayload
			human string
		}{
			{name: "Should show failed run age", run: &contract.AutomationLastRunPayload{ID: "run-failed", Status: automationpkg.RunFailed, StartedAt: new(fixed.Add(-7 * time.Hour))}, human: "failed 7h ago"},
			{name: "Should describe skipped cancellations", run: &contract.AutomationLastRunPayload{ID: "run-skipped", Status: automationpkg.RunCancelled, SkipReason: "self_overlap", StartedAt: new(fixed.Add(-30 * time.Minute))}, human: "skipped 30m ago"},
			{name: "Should describe misfired fires as missed", run: &contract.AutomationLastRunPayload{ID: "run-missed", Status: automationpkg.RunCancelled, SkipReason: automationpkg.SchedulerSkipReasonGraceExceeded, StartedAt: new(fixed.Add(-30 * time.Minute))}, human: "missed 30m ago"},
			{name: "Should show a dash for an automation without runs", human: "—"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				job := sampleAutomationJobRecord()
				job.LastRun = tc.run
				trigger := sampleAutomationTriggerRecord()
				trigger.LastRun = tc.run
				bundles := []outputBundle{
					automationJobListBundle(
						AutomationJobListRecord{Jobs: []JobRecord{job}},
						func() time.Time { return fixed },
					),
					automationTriggerListBundle(
						AutomationTriggerListRecord{Triggers: []TriggerRecord{trigger}},
						func() time.Time { return fixed },
					),
				}
				for _, bundle := range []outputBundle{automationJobBundle(job), automationTriggerBundle(&trigger)} {
					toon, err := bundle.toon()
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(toon, "last_run_status,last_run_started_at") {
						t.Fatalf("missing detail latest run fields: %s", toon)
					}
					if tc.run != nil &&
						!strings.Contains(toon, string(tc.run.Status)+","+formatOptionalTime(tc.run.StartedAt)) {
						t.Fatalf("missing detail latest run values: %s", toon)
					}
				}
				for _, bundle := range bundles {
					human, err := bundle.human()
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(strings.ToUpper(human), "LAST RUN") || !strings.Contains(human, tc.human) {
						t.Fatalf("human output = %q, want latest run %q", human, tc.human)
					}
					encoded, err := json.Marshal(bundle.jsonValue)
					if err != nil {
						t.Fatal(err)
					}
					if tc.run == nil {
						if strings.Contains(string(encoded), "last_run") {
							t.Fatalf("unexpected last_run: %s", encoded)
						}
					} else if !strings.Contains(string(encoded), tc.run.ID) {
						t.Fatalf("missing last_run: %s", encoded)
					}
					toon, err := bundle.toon()
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(toon, "last_run_status,last_run_started_at") {
						t.Fatalf("missing last run toon fields: %s", toon)
					}
				}
			})
		}
	})
}

func TestAutomationUserScopeAliases(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"user", workspaceaccess.UserSelector} {
		t.Run("Should forward canonical scope for "+raw, func(t *testing.T) {
			t.Parallel()
			deps := newDefaultProfileTestDeps(
				t,
				&stubClient{
					createAutomationJobFn: func(_ context.Context, got AutomationJobCreateRequest) (JobRecord, error) {
						if got.Scope != automationpkg.AutomationScopeGlobal {
							t.Fatalf("scope = %q", got.Scope)
						}
						return sampleAutomationJobRecord(), nil
					},
				},
			)
			_, _, err := executeRootCommand(
				t,
				deps,
				"automation",
				"jobs",
				"create",
				"--scope",
				raw,
				"--name",
				"personal",
				"--schedule",
				"every:30m",
				"--agent",
				"coder",
				"--prompt",
				"review",
				"-o",
				"json",
			)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Invariant: a trigger's instance target shares its resolved scope and cannot be a scheduled job target.
// Owning layer: CLI command admission; canonical automation creation suite.
func TestAutomationInstanceTargets(t *testing.T) {
	t.Run("Should forward a workspace instance target", func(t *testing.T) {
		t.Parallel()
		var request AutomationTriggerCreateRequest
		deps := newDefaultProfileTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			},
			createAutomationTriggerFn: func(_ context.Context, got AutomationTriggerCreateRequest) (TriggerRecord, error) {
				request = got
				return sampleAutomationTriggerRecord(), nil
			},
		})
		_, _, err := executeRootCommand(
			t,
			deps,
			"automation",
			"triggers",
			"create",
			"--name",
			"review-event",
			"--workspace",
			"alpha",
			"--event",
			"session.stopped",
			"--target-instance",
			"reviewer",
			"--prompt",
			"Suggest next steps",
		)
		if err != nil {
			t.Fatal(err)
		}
		if request.TargetKind != automationpkg.TargetKindAgentInstance || request.AgentName != "reviewer" ||
			request.TargetInstanceScope != "ws-alpha" ||
			request.WorkspaceID != "ws-alpha" {
			t.Fatalf("target: %+v", request)
		}
		_, _, err = executeRootCommand(
			t,
			deps,
			"automation",
			"triggers",
			"create",
			"--name",
			"review-event",
			"--workspace",
			"alpha",
			"--event",
			"session.stopped",
			"--target-instance",
			"reviewer",
			"--agent",
			"worker",
			"--prompt",
			"Suggest next steps",
		)
		if err == nil {
			t.Fatal("accepted ambiguous target")
		}
		_, _, err = executeRootCommand(
			t,
			deps,
			"automation",
			"jobs",
			"create",
			"--name",
			"review-event",
			"--target-instance",
			"reviewer",
			"--prompt",
			"Suggest next steps",
		)
		if err == nil {
			t.Fatal("scheduled job accepted instance target")
		}
		request = AutomationTriggerCreateRequest{}
		_, _, err = executeRootCommand(
			t,
			deps,
			"automation",
			"triggers",
			"create",
			"--name",
			"deploy-failed",
			"--workspace",
			"alpha",
			"--event",
			"session.stopped",
			"--target-instance",
			"reviewer",
		)
		if err != nil {
			t.Fatalf("--target-instance without --prompt: %v", err)
		}
		if request.TargetKind != automationpkg.TargetKindAgentInstance || request.AgentName != "reviewer" ||
			request.Prompt != "" {
			t.Fatalf("prompt-less instance target: %+v", request)
		}
		_, _, err = executeRootCommand(
			t,
			deps,
			"automation",
			"triggers",
			"create",
			"--name",
			"deploy-failed",
			"--workspace",
			"alpha",
			"--event",
			"session.stopped",
			"--target-instance",
			"reviewer",
			"--loop",
			"triage-loop",
		)
		if err == nil || strings.Contains(err.Error(), "--agent") {
			t.Fatalf("instance target error must not name --agent: %v", err)
		}
	})
}

func TestAutomationJobTriggerWaitFlags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		flags   []string
		wait    time.Duration
		wantErr string
	}{
		{name: "Should return admission without waiting"},
		{name: "Should pass the default completion budget", flags: []string{"--wait"}, wait: time.Minute},
		{
			name:  "Should pass an explicit completion budget",
			flags: []string{"--wait", "--timeout", "2m"}, wait: 2 * time.Minute,
		},
		{
			name:  "Should reject timeout without wait",
			flags: []string{"--timeout", "2m"}, wantErr: "--timeout requires --wait",
		},
		{
			name:  "Should reject an unbounded wait",
			flags: []string{"--wait", "--timeout", "0s"}, wantErr: "positive duration",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			called := false
			deps := newDefaultProfileTestDeps(t, &stubClient{
				triggerAutomationJobFn: func(_ context.Context, id string, timeout ...time.Duration) (RunRecord, error) {
					called = true
					if id != "job-1" || (tc.wait == 0 && len(timeout) != 0) ||
						(tc.wait != 0 && (len(timeout) != 1 || timeout[0] != tc.wait)) {
						t.Fatalf("trigger(%s, %v)", id, timeout)
					}
					return RunRecord{ID: "run-1", Status: automationpkg.RunRunning}, nil
				},
			})
			args := append([]string{"automation", "jobs", "trigger", "job-1", "-o", "json"}, tc.flags...)
			stdout, _, err := executeRootCommand(t, deps, args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || called {
					t.Fatalf("trigger output=%s error=%v called=%v", stdout, err, called)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var receipt RunRecord
			if err := json.Unmarshal([]byte(stdout), &receipt); err != nil {
				t.Fatal(err)
			}
			if !called || receipt.ID != "run-1" || receipt.Status != automationpkg.RunRunning {
				t.Fatalf("receipt=%#v called=%v", receipt, called)
			}
		})
	}
}

func TestAutomationRunsCancel(t *testing.T) {
	t.Parallel()
	t.Run("Should cancel the selected run and print its structured receipt", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileTestDeps(t, &stubClient{
			cancelAutomationRunFn: func(_ context.Context, id string) (RunRecord, error) {
				if id != "run-stuck" {
					t.Fatalf("cancel id = %q", id)
				}
				return RunRecord{ID: id, Status: automationpkg.RunCancelled, Error: "operator_canceled"}, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "automation", "runs", "cancel", "run-stuck", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got RunRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatal(err)
		}
		if got.ID != "run-stuck" || got.Status != automationpkg.RunCancelled || got.Error != "operator_canceled" {
			t.Fatalf("cancel receipt = %#v", got)
		}
	})
}

func TestAutomationAuthorHeaders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"create job", []string{"jobs", "create", "--scope", "global", "--name", "brief", "--agent", "coder",
			"--target-kind", "agent_instance", "--schedule", "0 8 * * *", "--prompt", "Report", "--delivery-mode", "act"}},
		{"update job", []string{"jobs", "update", "job-1", "--prompt", "Review"}},
		{"create trigger", []string{"triggers", "create", "--scope", "global", "--name", "brief", "--agent", "coder",
			"--event", "session.stopped", "--prompt", "Report"}},
		{"update trigger", []string{"triggers", "update", "trigger-1", "--prompt", "Review"}},
	} {
		for _, agent := range []string{"", "coder"} {
			t.Run(tc.name+" with agent "+agent, func(t *testing.T) {
				t.Parallel()
				var headers []http.Header
				daemon := &daemonClient{
					target: LocalClientTarget("/tmp/compozy.sock"),
					httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
						headers = append(headers, r.Header.Clone())
						return newHTTPResponse(
							http.StatusOK,
							`{"job":{"id":"job-1"},"trigger":{"id":"trigger-1"}}`,
						), nil
					})},
				}
				deps := newDefaultProfileTestDeps(t, &stubClient{
					createAutomationJobFn:     daemon.CreateAutomationJob,
					updateAutomationJobFn:     daemon.UpdateAutomationJob,
					createAutomationTriggerFn: daemon.CreateAutomationTrigger,
					updateAutomationTriggerFn: daemon.UpdateAutomationTrigger,
					getSessionFn:              func(context.Context, string) (SessionRecord, error) { return agentCommandSessionRecord(), nil },
					getAutomationJobFn:        func(context.Context, string) (JobRecord, error) { return sampleAutomationJobRecord(), nil },
				})
				var sessionID string
				if agent != "" {
					sessionID = "sess-agent"
				}
				deps.getenv = testAgentIdentityEnv(sessionID, agent)
				args := append([]string{"automation"}, tc.args...)
				args = append(args, "--json")
				if _, _, err := executeRootCommand(t, deps, args...); err != nil {
					t.Fatal(err)
				}
				if len(headers) != 1 || headers[0].Get(agentidentity.HeaderAgent) != agent ||
					headers[0].Get(
						agentidentity.HeaderSessionID,
					) != sessionID || headers[0].Get(agentidentity.HeaderShellSession) != sessionID {
					t.Fatalf("wrong author headers for %s", tc.name)
				}
			})
		}
	}
}

func TestScheduledInstanceJobCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should warn only for an omitted instance delivery mode", func(t *testing.T) {
		t.Parallel()
		var created AutomationJobCreateRequest
		deps := newDefaultProfileTestDeps(
			t,
			&stubClient{
				createAutomationJobFn: func(_ context.Context, req AutomationJobCreateRequest) (JobRecord, error) {
					created = req
					return sampleAutomationJobRecord(), nil
				},
			},
		)
		args := []string{
			"automation",
			"jobs",
			"create",
			"--scope",
			"global",
			"--name",
			"brief",
			"--agent",
			"coder",
			"--target-kind",
			"agent_instance",
			"--schedule",
			"0 8 * * *",
			"--prompt",
			"Prepare the report.",
			"--json",
		}
		out, stderr, err := executeRootCommand(t, deps, args...)
		if err != nil || !json.Valid([]byte(out)) || !strings.Contains(stderr, automationpkg.DeliveryModeWarning) {
			t.Fatalf("omitted mode: %s %s %v", out, stderr, err)
		}
		_, stderr, err = executeRootCommand(t, deps, append(args, "--delivery-mode", "act")...)
		if err != nil || created.DeliveryMode != "act" || strings.Contains(stderr, "v0.10.0") {
			t.Fatalf("Act mode: %+v %s %v", created, stderr, err)
		}
	})
	t.Run("Should send scheduled instance fields and preserve schedule details on update", func(t *testing.T) {
		t.Parallel()
		var created AutomationJobCreateRequest
		var updated AutomationJobUpdateRequest
		var listed AutomationJobQuery
		job := JobRecord{ID: "job-1", ProfileName: "default", Scope: automationpkg.AutomationScopeGlobal}
		deps := newDefaultProfileTestDeps(t, &stubClient{
			createAutomationJobFn: func(_ context.Context, req AutomationJobCreateRequest) (JobRecord, error) {
				created = req
				job.TargetKind, job.AgentName, job.Name = req.TargetKind, req.AgentName, req.Name
				job.Schedule, job.ExpiresAt = &created.Schedule, req.ExpiresAt
				job.DeliveryMode, job.RespectQuietWindow = req.DeliveryMode, req.RespectQuietWindow
				return job, nil
			},
			getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
				return job, nil
			},
			updateAutomationJobFn: func(_ context.Context, _ string, req AutomationJobUpdateRequest) (JobRecord, error) {
				updated = req
				job.Schedule, job.ExpiresAt = req.Schedule, req.ExpiresAt
				return job, nil
			},
			listAutomationJobsFn: func(_ context.Context, q AutomationJobQuery) (AutomationJobListRecord, error) {
				listed = q
				return AutomationJobListRecord{Jobs: []JobRecord{job}}, nil
			},
			triggerAutomationJobFn: func(_ context.Context, id string, _ ...time.Duration) (RunRecord, error) {
				return RunRecord{ID: "run-1", JobID: id, Status: automationpkg.RunCompleted}, nil
			},
		})
		run := func(args ...string) []byte {
			t.Helper()
			cmd := append([]string{"automation", "jobs"}, args...)
			out, _, err := executeRootCommand(t, deps, append(cmd, "--json")...)
			if err != nil || !json.Valid([]byte(out)) {
				t.Fatalf("%v: %s %v", cmd, out, err)
			}
			return []byte(out)
		}
		run(
			"create",
			"--name",
			"calendar",
			"--scope",
			"global",
			"--agent",
			"coder",
			"--target-kind",
			"agent_instance",
			"--schedule",
			"0 8 * * *",
			"--timezone",
			"America/New_York",
			"--expires-at",
			"2031-01-01T00:00:00Z",
			"--delivery-mode",
			"report_always",
			"--ignore-quiet-window",
			"--failure-limit", "0",
			"--require-read", "id=thread,tool=mcp__fixture__read,arg:threadId=A,complete=true",
			"--require-read", "id=calendar,tool=mcp__calendar__*",
		)
		if len(created.RequiredReads) != 2 || created.RequiredReads[0].ExpectedArgs["threadId"] != "A" ||
			created.RequiredReads[1].Tool != "mcp__calendar__*" ||
			created.TargetKind != automationpkg.TargetKindAgentInstance || created.TargetInstanceScope != "global" ||
			created.Schedule.Mode != automationpkg.ScheduleModeCron || created.Schedule.Expr != "0 8 * * *" ||
			created.Prompt != "" ||
			created.ExpiresAt == nil ||
			created.DeliveryMode != "report_always" ||
			created.RespectQuietWindow == nil ||
			*created.RespectQuietWindow ||
			created.FailureLimit == nil || *created.FailureLimit != 0 ||
			created.Schedule.Timezone != "America/New_York" {
			t.Fatalf("create: %+v", created)
		}
		run("list", "--target", "agent_instance", "--agent", "coder", "--limit", "1")
		if listed.AgentName != "coder" || listed.Target != "agent_instance" || listed.Limit != 1 {
			t.Fatalf("query: %+v", listed)
		}
		var receipt RunRecord
		err := json.Unmarshal(run("trigger", job.ID, "--wait"), &receipt)
		if err != nil || receipt.JobID != job.ID || receipt.Status != automationpkg.RunCompleted ||
			receipt.SessionID != "" {
			t.Fatalf("scheduled receipt: %+v %v", receipt, err)
		}
		run(
			"update",
			"job-1",
			"--clear-timezone",
			"--clear-expires-at",
			"--respect-quiet-window",
			"--require-read", "id=calendar,tool=mcp__calendar__list,complete=false",
			"--delivery-mode",
			"check",
		)
		if updated.RequiredReads == nil || len(*updated.RequiredReads) != 1 ||
			(*updated.RequiredReads)[0].RequireComplete == nil ||
			*(*updated.RequiredReads)[0].RequireComplete ||
			!updated.ClearExpiresAt ||
			updated.Schedule == nil ||
			updated.Schedule.Timezone != "" ||
			updated.Schedule.Expr != "0 8 * * *" ||
			updated.RespectQuietWindow == nil ||
			!*updated.RespectQuietWindow ||
			updated.DeliveryMode == nil || updated.FailureLimit != nil ||
			*updated.DeliveryMode != "check" {
			t.Fatalf("update: %+v", updated)
		}
		run("update", "job-1", "--failure-limit", "3")
		if updated.FailureLimit == nil || *updated.FailureLimit != 3 {
			t.Fatalf("failure limit update: %+v", updated)
		}
		run("update", "job-1", "--clear-require-reads")
		if updated.RequiredReads == nil || len(*updated.RequiredReads) != 0 {
			t.Fatalf("clear: %+v", updated)
		}
	})
}

func TestAutomationScheduleLanguage(t *testing.T) {
	t.Run("Should show a localized job schedule and leave the prompt and TOON untouched", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		job := sampleAutomationJobRecord()
		job.Prompt = "every 30m"
		job.Retry = automationpkg.RetryConfig{
			Strategy: automationpkg.RetryStrategyBackoff, MaxRetries: 3, BaseDelay: "1.5s",
		}
		bundle := automationJobBundle(job)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "a cada 30m") || !strings.Contains(got, "every 30m") ||
			!strings.Contains(got, "intervalo inicial: 1,5s") || !strings.Contains(got, "03/04/2026 13:00:00") {
			t.Fatalf("job = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "every:30m,backoff:3:1.5s") {
			t.Fatalf("job TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should show missed runs in trigger history without translating trigger names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		trigger := sampleAutomationTriggerRecord()
		trigger.Name = "missed"
		trigger.LastRun = &contract.AutomationLastRunPayload{
			Status: automationpkg.RunCancelled, SkipReason: automationpkg.SchedulerSkipReasonGraceExceeded,
			StartedAt: new(fixedTestNow.Add(-2 * time.Hour)),
		}
		bundle := automationTriggerListBundle(
			AutomationTriggerListRecord{Triggers: []TriggerRecord{trigger}},
			func() time.Time { return fixedTestNow },
		)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "perdida há 2h") || !strings.Contains(got, "missed") {
			t.Fatalf("triggers = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "canceled,2026-04-03T10:00:00Z") {
			t.Fatalf("triggers TOON = %q, %v", toon, err)
		}
	})
}

func TestAutomationRunLanguage(t *testing.T) {
	for _, tc := range []struct{ locale, status, queued, refused, skipped, precheck string }{
		{"en", "completed", "report queued", "report refused (unapproved)", "report skipped (not proposed)", "no change"},
		{"pt-BR", "concluída", "report na fila", "report recusada (sem aprovação)",
			"report ignorada (ação não proposta)", "sem alteração"},
	} {
		t.Run("Should show linked decisions in "+tc.locale+" job history [IT-006]", func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)
			queued, refused, skipped := sampleAutomationRunRecord(), sampleAutomationRunRecord(), sampleAutomationRunRecord()
			queued.Metadata = map[string]any{"action_id": "report", "action_state": "queued"}
			refused.ID, refused.PrecheckResult = "run-2", "no_change"
			refused.Metadata = map[string]any{
				"action_id":     "report",
				"action_state":  "refused",
				"action_reason": "unapproved",
			}
			skipped.ID = "run-3"
			skipped.Metadata = map[string]any{
				"action_id":     "report",
				"action_state":  "skipped",
				"action_reason": "not_proposed",
			}
			page := AutomationRunListRecord{Runs: []RunRecord{queued, refused, skipped}}
			want, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			plain := automationRunListBundle(AutomationRunListRecord{Runs: []RunRecord{sampleAutomationRunRecord()}})
			if history, err := plain.human(); err != nil || strings.Contains(history, humanLabel("Action")) {
				t.Fatalf("unlinked history = %q, %v", history, err)
			}
			bundle := automationRunListBundle(page)
			history, err := bundle.human()
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{tc.status, tc.queued, tc.refused, tc.skipped, tc.precheck} {
				if !strings.Contains(history, value) {
					t.Fatalf("missing %q in %q", value, history)
				}
			}
			if got, err := json.Marshal(bundle.jsonValue); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("history JSON = %s, want %s, err = %v", got, want, err)
			}
		})
	}
	t.Run("Should preserve job IDs and upstream errors while localizing status and attempts", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		run := sampleAutomationRunRecord()
		run.JobID, run.Attempt, run.Error = "failed", 1234, "running"
		run.Metadata = map[string]any{"reason": "loop_concurrency_conflict"}
		bundle := automationRunBundle(run)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "tarefa:failed") || !strings.Contains(got, "1.234") ||
			!strings.Contains(got, "running") || !strings.Contains(got, "concluída") ||
			!strings.Contains(got, "conflito de execuções") {
			t.Fatalf("run = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "job:failed") || !strings.Contains(toon, "completed,1234") ||
			!strings.Contains(toon, "loop_concurrency_conflict") {
			t.Fatalf("run TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should show the same localized time in history and across projects", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		runs := []RunRecord{sampleAutomationRunRecord()}
		list := automationRunListBundle(AutomationRunListRecord{Runs: runs})
		for _, render := range []func() (string, error){list.human, automationRunAggregateTable(runs, nil)} {
			got, err := render()
			if err != nil || !strings.Contains(got, "03/04/2026 12:00:00") || !strings.Contains(got, "concluída") {
				t.Fatalf("history = %q, %v", got, err)
			}
		}
	})
}

func TestAutomationSuggestionLanguage(t *testing.T) {
	t.Run("Should localize suggestion details and acceptance while preserving job names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		suggestion := sampleAutomationSuggestionRecord()
		suggestion.Payload.Name = "running"
		got, err := automationSuggestionBundle(&suggestion).human()
		if err != nil || !strings.Contains(got, "pendente") || !strings.Contains(got, "catálogo") ||
			!strings.Contains(got, "a cada 30m") || !strings.Contains(got, "running") {
			t.Fatalf("suggestion = %q, %v", got, err)
		}
		suggestion.Status = automationpkg.SuggestionStatusAccepted
		bundle := automationSuggestionAcceptanceBundle(&AutomationSuggestionAcceptanceRecord{
			Suggestion: suggestion, Job: suggestion.Payload,
		})
		got, err = bundle.human()
		if err != nil || !strings.Contains(got, "sim") || !strings.Contains(got, "running") {
			t.Fatalf("acceptance = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "accepted,job-1,running,true") {
			t.Fatalf("acceptance TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should preserve valid status tokens and rejected input in translated guidance", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseAutomationSuggestionStatus("completed")
		if err == nil || !strings.Contains(err.Error(), "status must be one of") {
			t.Fatalf("status error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "Valor recebido") || !strings.Contains(got, "completed") ||
			!strings.Contains(got, "dismissed") {
			t.Fatalf("status guidance = %q", got)
		}
	})
}

func TestAutomationTargetLanguage(t *testing.T) {
	t.Run("Should keep target options in the translated requirements", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := validateJobTargetFlags(automationCreateTargetInput{TargetKind: "agent_instance"})
		if err == nil || !strings.Contains(err.Error(), "requires --agent") {
			t.Fatalf("target error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "agent_instance exige --agent") ||
			!strings.Contains(got, "--target-instance") {
			t.Fatalf("target guidance = %q", got)
		}
	})
	t.Run("Should localize nested input errors and preserve rejected data", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseAutomationLoopInputMappings([]string{"running"})
		if err == nil || !strings.Contains(err.Error(), "expected key=value") {
			t.Fatalf("input error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "interpretar --loop-input-mapping") ||
			!strings.Contains(got, "esperado key=value") || !strings.Contains(got, "\"running\"") {
			t.Fatalf("input guidance = %q", got)
		}
	})
}

func TestAutomationInputLanguage(t *testing.T) {
	t.Run("Should retain flag values and the model error for an invalid schedule or retry", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, scheduleErr := parseAutomationScheduleFlag("every:0s")
		_, retryErr := parseAutomationRetryFlag("backoff:0:2s")
		for _, err := range []error{scheduleErr, retryErr} {
			if err == nil || !strings.Contains(err.Error(), "must be positive") || errors.Unwrap(err) == nil {
				t.Fatalf("validation = %v", err)
			}
			got, ok := renderHumanExecutionError(err)
			if !ok || !strings.Contains(got, "deve ser positivo") {
				t.Fatalf("validation guidance = %q", got)
			}
		}
	})
	t.Run("Should translate only the instructions for a rejected source and filter key", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, sourceErr := parseOptionalAutomationSource("active or idle")
		got, ok := renderHumanExecutionError(sourceErr)
		if !ok || !strings.Contains(got, "\"package\" ou \"dynamic\"") || !strings.Contains(got, "active or idle") {
			t.Fatalf("source guidance = %q", got)
		}
		_, filterErr := parseAutomationFilterFlags([]string{"completed=ok"})
		got, ok = renderHumanExecutionError(filterErr)
		if !ok || !strings.Contains(got, "caminho de filtro") || !strings.Contains(got, "\"completed\"") {
			t.Fatalf("filter guidance = %q", got)
		}
	})
}

func TestAutomationDeadlineLanguage(t *testing.T) {
	t.Setenv("COMPOZY_LANG", cliPortuguese)
	t.Run("Should keep the invalid deadline code and identify the flag", func(t *testing.T) {
		cmd := &cobra.Command{Use: "create"}
		var flags responsibilityFlags
		flags.bind(cmd, false)
		if err := cmd.ParseFlags([]string{"--expires-at", "tomorrow"}); err != nil {
			t.Fatal(err)
		}
		_, err := flags.expiry(cmd)
		if err == nil || err.Error() != "invalid_expires_at: use an RFC3339 timestamp" {
			t.Fatalf("deadline error = %v", err)
		}
		text, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(text, "use o formato RFC3339 para --expires-at") {
			t.Fatalf("deadline guidance = %q", text)
		}
	})
	t.Run("Should identify the schedule field and keep the timezone code", func(t *testing.T) {
		input := automationJobCreateInput{ScheduleRaw: "every:1h", Timezone: "Local"}
		_, err := input.schedule(&cobra.Command{})
		if err == nil || !strings.Contains(err.Error(), "invalid_schedule_timezone: schedule.timezone") {
			t.Fatalf("timezone error = %v", err)
		}
		text, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(text, "fuso horário da IANA em schedule.timezone") {
			t.Fatalf("timezone guidance = %q", text)
		}
	})
}
