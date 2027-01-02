package agentinstance

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

type restoreFixture struct {
	InstanceStore
	Admission
	MainSessionStarter
	current      Instance
	admissionErr error
	events       []string
}

func (f *restoreFixture) Get(context.Context, string) (Instance, error) { return f.current, nil }

func (f *restoreFixture) ValidateResume(context.Context, Instance) error { return f.admissionErr }

func (f *restoreFixture) Unarchive(_ context.Context, id string, limit int, operator bool) (Instance, error) {
	if id != f.current.ID || limit != 3 || !operator {
		return Instance{}, ErrForbidden
	}
	f.current.State, f.current.PauseReason, f.current.ArchivedAt = "active", "", nil
	f.events = append(f.events, "commit")
	return f.current, nil
}

func (f *restoreFixture) Start(context.Context, StartMainSession) (string, error) {
	f.events = append(f.events, "start")
	return "new-main", nil
}

func (f *restoreFixture) PublishMissingMain(_ context.Context, _, sessionID string) (Instance, error) {
	f.current.MainSessionID = sessionID
	return f.current, nil
}

func TestServiceUnarchive(t *testing.T) {
	t.Parallel()
	t.Run("Should admit a restore once and leave a missing main for EnsureMain", func(t *testing.T) {
		t.Parallel()
		f := &restoreFixture{
			current: Instance{
				ID:          "i",
				State:       "paused",
				PauseReason: "manual",
				ArchivedAt:  new(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
			},
			admissionErr: ErrNotAlwaysOn,
		}
		service, err := NewService(WithStore(f), WithAdmission(f), WithMainSessions(f), WithActiveLimit(3),
			WithInstanceChanged(func(i Instance) {
				if i.ArchivedAt != nil || i.State != "active" || i.PauseReason != "" {
					t.Fatalf("published state = %+v", i)
				}
				f.events = append(f.events, "changed")
			}),
			WithStateEffects(func(context.Context, Instance) error {
				f.events = append(f.events, "effects")
				return nil
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		actor := workspaceaccess.ActorRef{Operator: true}
		if _, err := service.Unarchive(t.Context(), "i", actor); !errors.Is(err, ErrNotAlwaysOn) || len(f.events) != 0 {
			t.Fatalf("failed admission = %v, events %v", err, f.events)
		}
		f.admissionErr = nil
		for range 2 {
			i, err := service.Unarchive(t.Context(), "i", actor)
			if err != nil || i.MainSessionID != "" || i.ArchivedAt != nil || i.State != "active" {
				t.Fatalf("restore = %+v, %v", i, err)
			}
		}
		if !slices.Equal(f.events, []string{"commit", "changed", "effects"}) {
			t.Fatalf("restore events = %v", f.events)
		}
		if i, err := service.EnsureMain(t.Context(), "i"); err != nil || i.MainSessionID != "new-main" {
			t.Fatalf("ensure main = %+v, %v", i, err)
		}
	})
}

func (f *restoreFixture) ResolveCreate(_ context.Context, req CreateRequest) (Instance, error) {
	return Instance{AgentName: req.Agent, WorkspaceID: req.Workspace, ProfileID: req.Profile}, nil
}
func (f *restoreFixture) AdmitCreate(context.Context, Instance, int) (Instance, bool, error) {
	return f.current, false, nil
}

// UT-029. Only the move coordinator can start one of these copies.
func TestServiceMoveAdmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, pause, destination string
		want                     error
	}{
		{"Should keep the source frozen", "moving", "", ErrInstanceMoving},
		{"Should keep an import paused", "arriving", "", ErrInstanceMoving},
		{"Should keep an archived source on its new computer", "moving", "studio", ErrInstanceMoved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &restoreFixture{current: Instance{ID: "i", AgentName: "triage", State: "paused", PauseReason: tc.pause,
				MovedToComputerID: tc.destination}, admissionErr: ErrNotAlwaysOn}
			if tc.destination != "" {
				f.current.ArchivedAt = new(time.Now())
			}
			s, err := NewService(WithStore(f), WithAdmission(f), WithMainSessions(f), WithActiveLimit(3))
			if err != nil {
				t.Fatal(err)
			}
			actor := workspaceaccess.ActorRef{Operator: true}
			ctx := t.Context()
			if _, err := s.Resume(ctx, "i", actor); !errors.Is(err, tc.want) {
				t.Errorf("resume = %v", err)
			}
			if _, err := s.Unarchive(ctx, "i", actor); !errors.Is(err, tc.want) {
				t.Errorf("unarchive = %v", err)
			}
			if _, err := s.EnsureMain(ctx, "i"); !errors.Is(err, tc.want) {
				t.Errorf("ensure main = %v", err)
			}
			_, created, err := s.Create(ctx, CreateRequest{Agent: "triage", Actor: actor})
			if created || !errors.Is(err, tc.want) {
				t.Errorf("create = %v, %v", created, err)
			}
			if len(f.events) > 0 {
				t.Errorf("unexpected effects %v", f.events)
			}
		})
	}
	t.Run("Should honor the manual pause after cancellation", func(t *testing.T) {
		t.Parallel()
		f := &restoreFixture{
			current: Instance{ID: "i", State: "paused", PauseReason: "manual", MoveID: "canceled-move"},
		}
		s, err := NewService(WithStore(f), WithAdmission(f), WithMainSessions(f), WithActiveLimit(3))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.EnsureMain(t.Context(), "i"); !errors.Is(err, ErrPaused) || len(f.events) != 0 {
			t.Fatalf("ensure main = %v, effects %v", err, f.events)
		}
	})
}
