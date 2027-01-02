package model

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateTriggerFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		filter  map[string]string
		wantErr string
	}{
		{
			name: "Should accept built in envelope fields",
			filter: map[string]string{
				"kind":         "session.stopped",
				"scope":        "workspace",
				"workspace_id": "ws_alpha",
				"source":       "observer",
			},
		},
		{
			name: "Should accept nested data paths with trimmed segments",
			filter: map[string]string{
				" data.metadata. step ": "complete",
			},
		},
		{
			name: "Should reject empty data path segment",
			filter: map[string]string{
				"data.metadata..step": "complete",
			},
			wantErr: "data.metadata..step",
		},
		{
			name: "Should reject trailing empty data path segment",
			filter: map[string]string{
				"data.metadata. ": "complete",
			},
			wantErr: "data.metadata.",
		},
		{
			name: "Should reject unsupported top level path",
			filter: map[string]string{
				"payload.agent": "researcher",
			},
			wantErr: "payload.agent",
		},
		{
			name: "Should reject empty filter value",
			filter: map[string]string{
				"kind": " ",
			},
			wantErr: "filter[\"kind\"]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateTriggerFilter(tt.filter, "filter")
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateTriggerFilter() error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("ValidateTriggerFilter() error = nil, want non-nil")
			}
			if got := err.Error(); !strings.Contains(got, tt.wantErr) {
				t.Fatalf("ValidateTriggerFilter() error = %q, want substring %q", got, tt.wantErr)
			}
		})
	}
}

// The web editor and the schedule picker have the same two lists in schedule-picker.test.tsx.
func TestScheduleSpecCronGrammar(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		valid bool
		exprs []string
	}{
		{
			name:  "Should accept",
			valid: true,
			exprs: []string{
				"0 8 * * MON-FRI", "0 8 1 JAN,jul ?", "0 8 ? * 1-5", "5/15 * * * *",
				"*/15 9-17 * * *", "0 8 1,,15 * *", "0 8 * * 0-6",
			},
		},
		{
			name: "Should refuse",
			exprs: []string{
				"0 8 * * 7", "0 8 * * 1-7", "0 8 * * FRI-MON", "0 8 * * MONDAY", "60 8 * * *",
				"0 24 * * *", "0 8 0 * *", "0 8 * 13 *", "*/0 * * * *", "1-2-3 * * * *",
				"1.5 * * * *", "0 8 * *", "@daily",
			},
		},
	} {
		for _, expr := range tt.exprs {
			t.Run(tt.name+" "+expr, func(t *testing.T) {
				t.Parallel()

				err := ScheduleSpec{Mode: ScheduleModeCron, Expr: expr}.Validate("schedule")
				if tt.valid && err != nil {
					t.Fatalf("Validate(%q) error = %v", expr, err)
				}
				if !tt.valid && err == nil {
					t.Fatalf("Validate(%q) error = nil, want non-nil", expr)
				}
			})
		}
	}
}

func TestSchedulerStateValidate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC)
	valid := SchedulerState{
		JobID:         "job-daily",
		CatchUpPolicy: SchedulerCatchUpPolicySkipMissed,
		UpdatedAt:     now,
	}
	tests := []struct {
		name    string
		state   SchedulerState
		wantErr string
	}{
		{
			name:  "Should accept valid scheduler state",
			state: valid,
		},
		{
			name: "Should accept coalesce catch up policy",
			state: SchedulerState{
				JobID:         "job-coalesce",
				CatchUpPolicy: SchedulerCatchUpPolicyCoalesce,
				UpdatedAt:     now,
			},
		},
		{
			name: "Should accept replay catch up policy",
			state: SchedulerState{
				JobID:         "job-replay",
				CatchUpPolicy: SchedulerCatchUpPolicyReplay,
				UpdatedAt:     now,
			},
		},
		{
			name: "Should accept run once catch up policy",
			state: SchedulerState{
				JobID:         "job-run-once",
				CatchUpPolicy: SchedulerCatchUpPolicyRunOnce,
				UpdatedAt:     now,
			},
		},
		{
			name: "Should reject missing job id",
			state: SchedulerState{
				CatchUpPolicy: SchedulerCatchUpPolicySkipMissed,
				UpdatedAt:     now,
			},
			wantErr: "job_id",
		},
		{
			name: "Should reject unsupported catch up policy",
			state: SchedulerState{
				JobID:         "job-daily",
				CatchUpPolicy: SchedulerCatchUpPolicy("replay_all"),
				UpdatedAt:     now,
			},
			wantErr: "catch_up_policy",
		},
		{
			name: "Should reject negative misfire grace",
			state: SchedulerState{
				JobID:               "job-daily",
				CatchUpPolicy:       SchedulerCatchUpPolicySkipMissed,
				MisfireGraceSeconds: -1,
				UpdatedAt:           now,
			},
			wantErr: "misfire_grace_seconds",
		},
		{
			name: "Should reject negative resume failures",
			state: SchedulerState{
				JobID:                     "job-daily",
				CatchUpPolicy:             SchedulerCatchUpPolicySkipMissed,
				ConsecutiveResumeFailures: -1,
				UpdatedAt:                 now,
			},
			wantErr: "consecutive_resume_failures",
		},
		{
			name: "Should reject negative misfire count",
			state: SchedulerState{
				JobID:         "job-daily",
				CatchUpPolicy: SchedulerCatchUpPolicySkipMissed,
				MisfireCount:  -1,
				UpdatedAt:     now,
			},
			wantErr: "misfire_count",
		},
		{
			name: "Should reject missing updated time",
			state: SchedulerState{
				JobID:         "job-daily",
				CatchUpPolicy: SchedulerCatchUpPolicySkipMissed,
			},
			wantErr: "updated_at",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.state.Validate("scheduler_state")
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("SchedulerState.Validate() error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("SchedulerState.Validate() error = nil, want non-nil")
			}
			if got := err.Error(); !strings.Contains(got, tt.wantErr) {
				t.Fatalf("SchedulerState.Validate() error = %q, want substring %q", got, tt.wantErr)
			}
		})
	}
}

func TestSchedulerClaimValidate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC)
	valid := SchedulerClaim{
		ProfileID:   "profile-default",
		JobID:       "job-daily",
		RunID:       "run-1",
		FireID:      "fire-1",
		ScheduledAt: now,
		ClaimedAt:   now,
	}
	tests := []struct {
		name    string
		claim   SchedulerClaim
		wantErr string
	}{
		{
			name:  "Should accept valid scheduler claim",
			claim: valid,
		},
		{
			name: "Should reject missing profile id",
			claim: SchedulerClaim{
				JobID:       "job-daily",
				RunID:       "run-1",
				FireID:      "fire-1",
				ScheduledAt: now,
				ClaimedAt:   now,
			},
			wantErr: "profile_id",
		},
		{
			name: "Should reject missing job id",
			claim: SchedulerClaim{
				ProfileID:   "profile-default",
				RunID:       "run-1",
				FireID:      "fire-1",
				ScheduledAt: now,
				ClaimedAt:   now,
			},
			wantErr: "job_id",
		},
		{
			name: "Should reject missing run id",
			claim: SchedulerClaim{
				ProfileID:   "profile-default",
				JobID:       "job-daily",
				FireID:      "fire-1",
				ScheduledAt: now,
				ClaimedAt:   now,
			},
			wantErr: "run_id",
		},
		{
			name: "Should reject missing fire id",
			claim: SchedulerClaim{
				ProfileID:   "profile-default",
				JobID:       "job-daily",
				RunID:       "run-1",
				ScheduledAt: now,
				ClaimedAt:   now,
			},
			wantErr: "fire_id",
		},
		{
			name: "Should reject missing scheduled time",
			claim: SchedulerClaim{
				ProfileID: "profile-default",
				JobID:     "job-daily",
				RunID:     "run-1",
				FireID:    "fire-1",
				ClaimedAt: now,
			},
			wantErr: "scheduled_at",
		},
		{
			name: "Should reject missing claimed time",
			claim: SchedulerClaim{
				ProfileID:   "profile-default",
				JobID:       "job-daily",
				RunID:       "run-1",
				FireID:      "fire-1",
				ScheduledAt: now,
			},
			wantErr: "claimed_at",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.claim.Validate("scheduler_claim")
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("SchedulerClaim.Validate() error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("SchedulerClaim.Validate() error = nil, want non-nil")
			}
			if got := err.Error(); !strings.Contains(got, tt.wantErr) {
				t.Fatalf("SchedulerClaim.Validate() error = %q, want substring %q", got, tt.wantErr)
			}
		})
	}
}

// Invariant: a new trigger only accepts active event producers.
// Owner: automation model validation. Canonical suite: validate_test.go.
func TestValidateRetiredMemoryTriggerEvent(t *testing.T) {
	t.Parallel()
	for _, event := range []string{"memory.consolidated", "session.created", "webhook"} {
		t.Run("Should validate activation event "+event+" [UT-011]", func(t *testing.T) {
			t.Parallel()
			err := ValidateTriggerEvent(event, "triggers[0]")
			if event == "memory.consolidated" {
				if err == nil || !strings.Contains(err.Error(), "triggers[0].event") ||
					!strings.Contains(err.Error(), "no activation producer") {
					t.Fatalf("ValidateTriggerEvent() = %v, want unknown event error", err)
				}
			} else if err != nil {
				t.Fatalf("ValidateTriggerEvent() = %v", err)
			}
		})
	}
}

// UT-007. A linked action requires a scheduled Check for an always-on agent.
func TestJobActionLink(t *testing.T) {
	t.Parallel()
	valid := Job{
		Name:         "morning",
		Scope:        AutomationScopeGlobal,
		AgentName:    "triage",
		Source:       JobSourceDynamic,
		TargetKind:   TargetKindAgentInstance,
		DeliveryMode: "check",
		ActionID:     "sort",
		Schedule: &ScheduleSpec{
			Mode:     ScheduleModeEvery,
			Interval: "1h",
		},
		Retry:     DefaultRetryConfig(),
		FireLimit: DefaultFireLimitConfig(),
	}
	t.Run("Should accept a Check schedule", func(t *testing.T) {
		t.Parallel()
		if err := valid.Validate("job"); err != nil {
			t.Fatal(err)
		}
	})
	for name, change := range map[string]func(*Job){
		"Act":              func(j *Job) { j.DeliveryMode = DeliveryModeAct },
		"Always report":    func(j *Job) { j.DeliveryMode = "report_always" },
		"Loop":             func(j *Job) { j.TargetKind = TargetKindLoop },
		"plain agent":      func(j *Job) { j.TargetKind = TargetKindAgent },
		"missing schedule": func(j *Job) { j.Schedule = nil },
	} {
		t.Run("Should reject "+name, func(t *testing.T) {
			t.Parallel()
			j := valid
			change(&j)
			if err := j.Validate("job"); !errors.Is(err, ErrActionNeedsCheckMode) {
				t.Fatalf("Validate = %v", err)
			}
		})
	}
	t.Run("Should reject a trigger", func(t *testing.T) {
		t.Parallel()
		if err := (Trigger{ActionID: "sort"}).Validate("trigger"); !errors.Is(err, ErrActionNeedsCheckMode) {
			t.Fatalf("Validate = %v", err)
		}
	})
}
