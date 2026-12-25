package model

import (
	"testing"
	"time"
)

func TestScheduledInstanceTarget(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	job := Job{
		Name:        "briefing",
		Scope:       AutomationScopeWorkspace,
		WorkspaceID: "ws",
		AgentName:   "reviewer",
		TargetKind:  TargetKindAgentInstance,
		Schedule: &ScheduleSpec{
			Mode:     ScheduleModeCron,
			Expr:     "0 8 * * *",
			Timezone: "America/New_York",
		},
		Source:    JobSourceDynamic,
		CreatedAt: now,
		Retry:     DefaultRetryConfig(),
		FireLimit: DefaultFireLimitConfig(),
	}
	if err := job.Validate("job"); err != nil || !job.RespectsQuietWindow() || job.EffectiveDeliveryMode() != "check" {
		t.Fatalf("defaults: %+v %v", job, err)
	}
	job.ExpiresAt = new(now.Add(time.Hour))
	job.TargetInstanceScope = "ws"
	job.RespectQuietWindow = new(false)
	job.DeliveryMode = "report_always"
	if err := job.Validate("job"); err != nil || job.RespectsQuietWindow() {
		t.Fatalf("briefing: %+v %v", job, err)
	}
	for _, tc := range []struct {
		name   string
		change func(*Job)
	}{
		{"missing agent", func(j *Job) { j.AgentName = "" }},
		{"loop target", func(j *Job) { j.LoopTarget = &LoopTarget{} }},
		{"mismatched scope", func(j *Job) { j.TargetInstanceScope = "global" }},
		{"unknown location", func(j *Job) { j.Schedule.Timezone = "Mars/Olympus" }},
		{"unsupported delivery mode", func(j *Job) { j.DeliveryMode = "urgent" }},
		{"elapsed deadline", func(j *Job) { j.ExpiresAt = &now }},
		{"deadline at scheduled time", func(j *Job) { j.Schedule = &ScheduleSpec{Mode: ScheduleModeAt, Time: j.ExpiresAt.Format(time.RFC3339)} }},
	} {
		t.Run("Should reject "+tc.name, func(t *testing.T) {
			t.Parallel()
			invalid := job
			invalid.Schedule = new(*job.Schedule)
			tc.change(&invalid)
			if err := invalid.Validate("job"); err == nil {
				t.Fatalf("accepted invalid job %+v", invalid)
			}
		})
	}
}
