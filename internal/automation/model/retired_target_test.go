package model

import (
	"errors"
	"strings"
	"testing"
)

func TestJobRetiredTaskTarget(t *testing.T) {
	t.Parallel()

	sampleRetiredJob := func() Job {
		return Job{
			Name:    "nightly-triage",
			Scope:   AutomationScopeGlobal,
			Source:  JobSourceConfig,
			Enabled: true,
			Schedule: &ScheduleSpec{
				Mode:     ScheduleModeEvery,
				Interval: "1h",
			},
			Task:      &JobTaskConfig{Title: "Legacy task"},
			Retry:     RetryConfig{Strategy: RetryStrategyNone},
			FireLimit: FireLimitConfig{Max: 1, Window: "1h"},
		}
	}

	t.Run("Should reject new or mutated job.task writes with automation_target_retired", func(t *testing.T) {
		t.Parallel()

		job := sampleRetiredJob()
		for _, fn := range []struct {
			name string
			call func(string) error
		}{
			{name: "Validate", call: job.Validate},
			{name: "ValidateForWrite", call: job.ValidateForWrite},
		} {
			err := fn.call("automation.jobs[0]")
			if !errors.Is(err, ErrAutomationTargetRetired) {
				t.Fatalf("%s() error = %v, want %v", fn.name, err, ErrAutomationTargetRetired)
			}
			retiredErr, ok := errors.AsType[*RetiredAutomationTargetError](err)
			if !ok || retiredErr.Code() != ErrCodeAutomationTargetRetired {
				t.Fatalf("%s() error = %#v, want code %q", fn.name, err, ErrCodeAutomationTargetRetired)
			}
			if !strings.Contains(retiredErr.Error(), "v0.9.0") || !strings.Contains(retiredErr.Error(), "loop") {
				t.Fatalf("%s() message = %q, want version and replacement", fn.name, retiredErr.Error())
			}
		}
	})

	t.Run("Should preserve saved job.task as inert retired_target on load", func(t *testing.T) {
		t.Parallel()

		job := sampleRetiredJob()
		if !job.ApplyRetiredTaskTargetOnLoad("config:nightly-triage") {
			t.Fatal("ApplyRetiredTaskTargetOnLoad() = false, want true")
		}
		if !job.RetiredTarget || job.TargetKind != TargetKindRetired || job.Enabled {
			t.Fatalf("marked job = %+v, want retired_target disabled", job)
		}
		if err := job.ValidateLoaded("automation.jobs[0]"); err != nil {
			t.Fatalf("ValidateLoaded() error = %v, want nil", err)
		}
	})
}
