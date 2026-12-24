package heartbeat

import (
	"context"
	"errors"
	"testing"
	"time"
)

type recordingBoundaryEnvironment struct{ CheckEnvironment }

func (*recordingBoundaryEnvironment) BeforeCheck(context.Context, *CheckTarget, string) (string, error) {
	return "", nil
}
func (*recordingBoundaryEnvironment) PollSources(context.Context, *CheckTarget, bool) (PollBatch, error) {
	return PollBatch{}, errors.New("synthetic collection failure")
}

var _ CheckEnvironment = (*recordingBoundaryEnvironment)(nil)
var _ sourceEnvironment = (*recordingBoundaryEnvironment)(nil)

func testSourceRecordingBoundary(t *testing.T) {
	t.Helper()
	t.Run(
		"Should retain the asked count when collection fails and outcomes when a later gate skips",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			probe := &scheduledCheckProbe{}
			service := CheckService{store: probe, now: func() time.Time { return now }, config: CheckConfig{
				Timeout: time.Second, Interval: time.Hour, MaxInterval: time.Hour, Retention: 24 * time.Hour,
			}, environment: &recordingBoundaryEnvironment{}}
			target := CheckTarget{Policy: ResolvedPolicy{Preferences: Preferences{Context: ContextProjection{
				Sources: []SourceDecl{{ID: "alarms", Script: "poll"}},
			}}}}
			state := InstanceWakeState{InstanceID: "sample", NextWakeAt: "due", Deferred: true}
			result, err := service.checkTarget(t.Context(), state, &target, false, false)
			if err != nil || result.Gate != "heartbeat_disabled" || probe.skipped.SourcesAsked != 0 ||
				len(probe.skipped.Sources) != 0 {
				t.Fatalf("pre-poll gate: %#v %#v %v", result, probe.skipped, err)
			}
			_, err = service.pollSourceTarget(
				t.Context(),
				&recordingBoundaryEnvironment{},
				state,
				&target,
				false,
				false,
			)
			if err == nil || probe.skipped.SourcesAsked != 1 || len(probe.skipped.Sources) != 0 {
				t.Fatalf("failed collection: %#v %v", probe.skipped, err)
			}
			batch := PollBatch{Asked: 1, Sources: []PolledSource{{Ref: SourceDecl{ID: "alarms"}}}}
			_, err = service.skipPolledSourceTarget(t.Context(), state, &target, false, false, "quiet_window", batch)
			if err != nil || probe.skipped.SourcesAsked != 1 || len(probe.skipped.Sources) != 1 {
				t.Fatalf("post-poll gate: %#v %v", probe.skipped, err)
			}
		},
	)
}
