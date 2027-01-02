//go:build integration

package automation

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// IT-010. Each backoff attempt uses a new session and the same reservation.
func TestAutomationChangeEffectsAcrossAttempts(t *testing.T) {
	t.Parallel()
	t.Run("Should reuse each equal receipt once per attempt and send only missing writes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openAutomationIntegrationDB(t, ctx)
		job := testJob(AutomationScopeGlobal, "retry-effects", "")
		job.Retry = RetryConfig{Strategy: RetryStrategyBackoff, MaxRetries: 2, BaseDelay: "1s"}
		job.Precheck = &Precheck{Kind: "http", With: []byte(`{"url":"https://example.org"}`), RunOnFirst: true}
		job, err := db.CreateJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		reads := 0
		checks := &SourceChecks{
			Store: db, Now: func() time.Time { return now }, Settings: config.DefaultAutomationPrechecks,
			Slots: make(chan struct{}, 1),
			Read: func(context.Context, PrecheckOwner, jsontext.Value, bool) (source.Result, error) {
				reads++
				return source.Result{State: []byte("1"), Items: []source.Item{{Key: "a", Title: "saved item"}}}, nil
			},
		}
		reserved, err := db.CreateRun(ctx, Run{
			JobID: job.ID, ProfileID: job.ProfileID, WorkspaceID: new(""), Attribution: "recorded",
			Status: RunScheduled, Attempt: 1, StartedAt: &now, ScheduledAt: &now,
		})
		if err != nil {
			t.Fatal(err)
		}
		creator := &effectRetrySessions{recordingSessionCreator: newRecordingSessionCreator(
			sessionAttemptPlan{promptErr: errors.New("provider interrupted")},
			sessionAttemptPlan{promptErr: errors.New("provider interrupted")},
		), db: db, t: t}
		d := newTestDispatcher(t, creator, db, WithDispatcherNow(checks.Now), WithPrechecker(checks),
			WithDispatcherSleep(func(context.Context, time.Duration) error { return nil }))
		run, err := d.Dispatch(ctx, DispatchRequest{Job: &job, Kind: DispatchKindSchedule, ReservedRun: &reserved})
		if err != nil || run == nil || run.ID != reserved.ID || run.Attempt != 3 || run.Status != RunCompleted ||
			reads != 1 || creator.writes != 3 {
			t.Fatalf("run=%+v reads=%d writes=%d err=%v", run, reads, creator.writes, err)
		}
	})
}

type effectRetrySessions struct {
	*recordingSessionCreator
	db     *globaldb.GlobalDB
	t      *testing.T
	writes int
}

func (s *effectRetrySessions) Prompt(ctx context.Context, id, message string) (<-chan acp.AgentEvent, error) {
	s.t.Helper()
	attempt := len(s.promptCalls())
	want := []int{0, 2, 3}[attempt]
	if strings.Count(message, "comment issue-1") != want || !strings.Contains(message, "saved item") {
		s.t.Fatalf("attempt %d received %q", attempt+1, message)
	}
	calls := []int{2, 3, 1}[attempt]
	for i := range calls {
		confirm, receipt, err := s.db.BeginAutomationEffect(ctx, id, "", "comment", "comment", "issue-1")
		expected := fmt.Sprintf(`{"id":%d}`, i+1)
		if err != nil {
			s.t.Fatal(err)
		}
		if i < want {
			if confirm != nil || string(receipt) != expected {
				s.t.Fatalf("unexpected receipt %q at attempt %d, ordinal %d", receipt, attempt+1, i+1)
			}
			continue
		}
		if confirm == nil || receipt != nil {
			s.t.Fatalf("missing reservation at ordinal %d", i+1)
		}
		s.writes++
		if err := confirm(ctx, []byte(expected)); err != nil {
			s.t.Fatal(err)
		}
	}
	confirm, _, err := s.db.BeginAutomationEffect(ctx, id, "", "unknown", "publish", "issue-2")
	if attempt == 0 && (err != nil || confirm == nil) || attempt > 0 && !errors.Is(err, operations.ErrUncertain) {
		s.t.Fatalf("uncertain write at attempt %d: %v", attempt+1, err)
	}
	return s.recordingSessionCreator.Prompt(ctx, id, message)
}
