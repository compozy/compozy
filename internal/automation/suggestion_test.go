package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type registrationOnlySuggestions struct {
	workspacepkg.RuntimeResolver
	workspace workspacepkg.Workspace
}

func (r registrationOnlySuggestions) Get(context.Context, string) (workspacepkg.Workspace, error) {
	return r.workspace, nil
}

func (r registrationOnlySuggestions) Resolve(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{}, errors.New("unexpected runtime resolution")
}

func TestManagerAutomationSuggestions(t *testing.T) {
	t.Parallel()

	t.Run("Should commit exactly one of two different operator edits", func(t *testing.T) {
		t.Parallel()
		h := newManagerResourceHarness(t)
		m := h.newResourceManager(t)
		s := suggestionForManagerTest(h.workspace.ID, "routine", "usage:v1:weekly")
		s.Source = SuggestionSourceUsage
		if _, err := h.db.CreateSuggestion(h.ctx, &s, 5); err != nil {
			t.Fatal(err)
		}
		if _, err := m.AcceptSuggestion(
			h.ctx,
			s.ProfileID,
			s.WorkspaceID,
			s.ID,
			SuggestionAcceptanceOptions{},
		); !errors.Is(
			err,
			ErrSuggestionPersonOnly,
		) {
			t.Fatalf("agent acceptance = %v", err)
		}
		type result struct {
			acceptance SuggestionAcceptance
			err        error
		}
		results := make(chan result, 2)
		for _, expr := range []string{"0 9 * * 2", "0 9 * * 4"} {
			go func() {
				edit := cloneJob(s.Payload)
				edit.Schedule.Expr = expr
				accepted, err := m.AcceptSuggestion(
					h.ctx,
					s.ProfileID,
					s.WorkspaceID,
					s.ID,
					SuggestionAcceptanceOptions{Operator: true, Job: &edit},
				)
				results <- result{accepted, err}
			}()
		}
		winner, loser := <-results, <-results
		if winner.err != nil {
			winner, loser = loser, winner
		}
		if winner.err != nil || !errors.Is(loser.err, ErrSuggestionResolved) {
			t.Fatalf("race errors = %v, %v", winner.err, loser.err)
		}
		saved, err := h.db.GetSuggestion(h.ctx, s.ProfileID, s.WorkspaceID, s.ID)
		if err != nil || saved.Status != SuggestionStatusAccepted ||
			saved.Payload.Schedule.Expr != winner.acceptance.Job.Schedule.Expr ||
			saved.Payload.Schedule.Expr == s.Payload.Schedule.Expr {
			t.Fatalf("stored edit = %+v, %v", saved, err)
		}
		duplicate := suggestionForManagerTest(h.workspace.ID, "other", "usage:v1:other")
		duplicate.Source = SuggestionSourceUsage
		if _, err := h.db.CreateSuggestion(h.ctx, &duplicate, 5); !errors.Is(err, ErrSuggestionEqualSchedule) {
			t.Fatalf("duplicate = %v", err)
		}
	})

	t.Run("Should not seed starters for a project with a trigger", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		m := h.newManager(t, defaultAutomationTestConfig())
		trigger := testTrigger(AutomationScopeWorkspace, "existing", h.workspace.ID)
		if _, err := h.db.CreateTrigger(h.ctx, trigger); err != nil {
			t.Fatal(err)
		}
		rows, err := m.ListSuggestions(h.ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, h.workspace.ID, "")
		if err != nil || len(rows) != 0 {
			t.Fatalf("unexpected starters: %+v, %v", rows, err)
		}
	})
	t.Run("Should replace only hidden pending starters under the configured cap", func(t *testing.T) {
		t.Parallel()
		h := newManagerResourceHarness(t)
		cfg := defaultAutomationTestConfig()
		cfg.Suggestions.PendingCap = 2
		m := h.newResourceManager(t, WithConfig(cfg))
		ws := h.workspace.ID
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		list := func() []Suggestion {
			t.Helper()
			rows, err := m.ListSuggestions(h.ctx, scope, ws, "")
			if err != nil {
				t.Fatal(err)
			}
			return rows
		}
		starters := list()
		if len(starters) != 2 {
			t.Fatalf("starter count = %d", len(starters))
		}
		first, second := starters[0].ID, starters[1].ID
		visible, err := RoutineHistory(h.ctx, m, scope, ws, starters)
		if err != nil || len(visible) != 2 {
			t.Fatalf("visible catalog: %v, %v", visible, err)
		}
		routine := suggestionForManagerTest(ws, "proposal", "usage:v1:report")
		routine.Source = SuggestionSourceUsage
		if _, err := h.db.CreateSuggestion(h.ctx, &routine, 2); !errors.Is(err, ErrSuggestionPendingCap) {
			t.Fatalf("visible catalog: %v", err)
		}
		if _, err := m.DismissSuggestion(h.ctx, scope.ProfileID, ws, first); err != nil {
			t.Fatal(err)
		}
		job := testJob(AutomationScopeWorkspace, "existing", ws)
		job.ID = ""
		created, err := m.CreateJob(h.ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		rows := list()
		if len(rows) != 2 {
			t.Fatalf("unexpected reseed: %v", rows)
		}
		history, err := RoutineHistory(h.ctx, m, scope, ws, rows)
		if err != nil || len(history) != 1 || history[0].ID != first || history[0].Status != SuggestionStatusDismissed {
			t.Fatalf("routine history: %+v, %v", history, err)
		}
		if _, err := h.db.CreateSuggestion(h.ctx, &routine, 2); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.GetSuggestion(h.ctx, scope.ProfileID, ws, second); err != nil {
			t.Fatalf("a free slot must keep the starter: %v", err)
		}
		another := suggestionForManagerTest(ws, "another", "usage:v1:another")
		another.Source = SuggestionSourceUsage
		another.Payload.Prompt = "Send invoices"
		if _, err := h.db.CreateSuggestion(h.ctx, &another, 2); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.GetSuggestion(h.ctx, scope.ProfileID, ws, second); !errors.Is(err, ErrSuggestionNotFound) {
			t.Fatalf("hidden starter: %v", err)
		}
		saved, err := h.db.GetSuggestion(h.ctx, scope.ProfileID, ws, first)
		if err != nil || saved.Status != SuggestionStatusDismissed {
			t.Fatalf("lost decision: %+v, %v", saved, err)
		}
		if err := m.DeleteJob(h.ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := m.DismissSuggestion(h.ctx, scope.ProfileID, ws, another.ID); err != nil {
			t.Fatal(err)
		}
		list()
		saved, err = h.db.GetSuggestion(h.ctx, scope.ProfileID, ws, second)
		if err != nil || !saved.PendingStarter() {
			t.Fatalf("missing restored starter: %+v, %v", saved, err)
		}
	})
	t.Run("Should seed the deterministic workspace catalog on first touch", func(t *testing.T) {
		t.Parallel()

		h := newManagerResourceHarness(t)
		manager := h.newResourceManager(t)
		first, err := manager.ListSuggestions(
			h.ctx,
			store.ReadScope{ProfileID: store.DefaultProfileID},
			h.workspace.ID,
			SuggestionStatusPending,
		)
		if err != nil {
			t.Fatalf("ListSuggestions(first) error = %v", err)
		}
		second, err := manager.ListSuggestions(
			h.ctx,
			store.ReadScope{ProfileID: store.DefaultProfileID},
			h.workspace.ID,
			SuggestionStatusPending,
		)
		if err != nil {
			t.Fatalf("ListSuggestions(second) error = %v", err)
		}
		if got, want := len(first), len(starterSuggestionCatalog); got != want {
			t.Fatalf("len(ListSuggestions(first)) = %d, want %d", got, want)
		}
		if got, want := len(second), len(first); got != want {
			t.Fatalf("len(ListSuggestions(second)) = %d, want %d", got, want)
		}
		for index := range first {
			suggestion := &first[index]
			if suggestion.ID != second[index].ID || suggestion.DedupKey != second[index].DedupKey {
				t.Fatalf("seed identity changed at index %d: %#v != %#v", index, suggestion, second[index])
			}
			if suggestion.WorkspaceID != h.workspace.ID ||
				suggestion.Payload.WorkspaceID != h.workspace.ID ||
				suggestion.Payload.Scope != AutomationScopeWorkspace {
				t.Fatalf("suggestion workspace binding = %#v, want workspace %q", suggestion, h.workspace.ID)
			}
			if suggestion.ProfileID != store.DefaultProfileID ||
				suggestion.Payload.ProfileID != store.DefaultProfileID {
				t.Fatalf(
					"suggestion profile binding = %#v, want default profile %q",
					suggestion,
					store.DefaultProfileID,
				)
			}
			if got, want := suggestion.Payload.AgentName, h.workspace.Config.Defaults.Agent; got != want {
				t.Fatalf("suggestion agent = %q, want effective default %q", got, want)
			}
			if suggestion.Payload.Schedule == nil ||
				suggestion.Payload.Schedule.CatchUpPolicy != SchedulerCatchUpPolicyRunOnce {
				t.Fatalf("suggestion schedule = %#v, want run-once catch-up", suggestion.Payload.Schedule)
			}
		}
	})

	t.Run("Should enforce the configured pending cap during catalog seeding", func(t *testing.T) {
		t.Parallel()

		h := newManagerResourceHarness(t)
		cfg := defaultAutomationTestConfig()
		cfg.Suggestions.PendingCap = 2
		manager := h.newResourceManager(t, WithConfig(cfg))
		suggestions, err := manager.ListSuggestions(
			h.ctx,
			store.ReadScope{ProfileID: store.DefaultProfileID},
			h.workspace.ID,
			SuggestionStatusPending,
		)
		if err != nil {
			t.Fatalf("ListSuggestions() error = %v", err)
		}
		if got, want := len(suggestions), cfg.Suggestions.PendingCap; got != want {
			t.Fatalf("len(ListSuggestions()) = %d, want configured cap %d", got, want)
		}
	})

	t.Run("Should let exactly one concurrent acceptance create the resource Job", func(t *testing.T) {
		t.Parallel()

		h := newManagerResourceHarness(t)
		manager := h.newResourceManager(t)
		suggestions, err := manager.ListSuggestions(
			h.ctx,
			store.ReadScope{ProfileID: store.DefaultProfileID},
			h.workspace.ID,
			SuggestionStatusPending,
		)
		if err != nil {
			t.Fatalf("ListSuggestions() error = %v", err)
		}
		selected := suggestions[0]
		results := make(chan SuggestionAcceptance, 2)
		errs := make(chan error, 2)
		var workers sync.WaitGroup
		for range 2 {
			workers.Go(func() {
				accepted, acceptErr := manager.AcceptSuggestion(
					testutil.Context(t),
					selected.ProfileID,
					h.workspace.ID,
					selected.ID,
					SuggestionAcceptanceOptions{})
				results <- accepted
				errs <- acceptErr
			})
		}
		workers.Wait()
		close(results)
		close(errs)

		winners := 0
		losers := 0
		for err := range errs {
			switch {
			case err == nil:
				winners++
			case errors.Is(err, ErrSuggestionResolved):
				losers++
			default:
				t.Fatalf("AcceptSuggestion(concurrent) unexpected error = %v", err)
			}
		}
		if winners != 1 || losers != 1 {
			t.Fatalf("AcceptSuggestion winners/losers = %d/%d, want 1/1", winners, losers)
		}
		for result := range results {
			if result.Job.ID == "" {
				continue
			}
			if got, want := result.Job.ID, suggestionJobID(
				selected.ProfileID,
				selected.WorkspaceID,
				selected.DedupKey,
			); got != want {
				t.Fatalf("accepted Job ID = %q, want %q", got, want)
			}
		}
		secondSuggestion := suggestionForManagerTest(
			h.workspace.ID,
			"suggestion-other-profile",
			"catalog:v1:other-profile",
		)
		secondSuggestion.ProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAW"
		secondSuggestion.Payload.ProfileID = secondSuggestion.ProfileID
		if _, err := h.db.DB().ExecContext(h.ctx, `
			INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, 'marketing', '#8E8EB5', 'circle', 'active', ?)`,
			secondSuggestion.ProfileID,
			store.FormatTimestamp(time.Now().UTC()),
		); err != nil {
			t.Fatalf("insert marketing profile: %v", err)
		}
		created, err := h.db.CreateSuggestion(h.ctx, &secondSuggestion, DefaultSuggestionPendingCap)
		if err != nil {
			t.Fatalf("CreateSuggestion(other profile) error = %v", err)
		}
		if _, err := manager.AcceptSuggestion(
			h.ctx,
			created.ProfileID,
			h.workspace.ID,
			created.ID,
			SuggestionAcceptanceOptions{},
		); err != nil {
			t.Fatalf("AcceptSuggestion(other profile) error = %v", err)
		}
		page, err := manager.ListJobs(h.ctx, JobListQuery{
			Scope:       AutomationScopeWorkspace,
			WorkspaceID: h.workspace.ID,
			ReadScope:   store.ReadScope{AllProfiles: true},
		})
		if err != nil {
			t.Fatalf("ListJobs() error = %v", err)
		}
		if got, want := len(page.Jobs), 2; got != want {
			t.Fatalf("len(ListJobs()) = %d, want %d", got, want)
		}
		profiles := map[string]bool{}
		for _, job := range page.Jobs {
			profiles[job.ProfileID] = true
		}
		if !profiles[store.DefaultProfileID] || !profiles[secondSuggestion.ProfileID] {
			t.Fatalf("ListJobs() profiles = %#v, want default and %q", profiles, secondSuggestion.ProfileID)
		}
	})

	t.Run("Should read and dismiss a seeded catalog through the registration alone", func(t *testing.T) {
		t.Parallel()
		h := newManagerResourceHarness(t)
		manager := h.newResourceManager(t)
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		seeded, err := manager.ListSuggestions(h.ctx, scope, h.workspace.ID, SuggestionStatusPending)
		if err != nil || len(seeded) == 0 {
			t.Fatalf("initial catalog: %d rows, %v", len(seeded), err)
		}
		manager.workspaceResolver = registrationOnlySuggestions{
			RuntimeResolver: manager.workspaceResolver, workspace: workspacepkg.Workspace{ID: h.workspace.ID},
		}
		if _, err := manager.DismissSuggestion(h.ctx, scope.ProfileID, h.workspace.ID, seeded[0].ID); err != nil {
			t.Fatal(err)
		}
		remaining, err := manager.ListSuggestions(h.ctx, scope, h.workspace.ID, SuggestionStatusPending)
		if err != nil || len(remaining) != len(seeded)-1 {
			t.Fatalf("stored catalog: %d rows, %v", len(remaining), err)
		}
	})

	t.Run("Should keep stored suggestions readable when the workspace folder is missing", func(t *testing.T) {
		t.Parallel()

		h := newManagerResourceHarness(t)
		manager := h.newResourceManager(t)
		readScope := store.ReadScope{ProfileID: store.DefaultProfileID}
		stored, err := manager.ListSuggestions(h.ctx, readScope, h.workspace.ID, SuggestionStatusPending)
		if err != nil || len(stored) < 2 {
			t.Fatalf("ListSuggestions(folder present) = %d suggestions, %v, want two or more", len(stored), err)
		}
		if err := os.RemoveAll(h.workspaceRoot); err != nil {
			t.Fatalf("RemoveAll(workspace folder) error = %v", err)
		}

		if _, err := manager.AcceptSuggestion(
			h.ctx, stored[0].ProfileID, h.workspace.ID, stored[0].ID,
			SuggestionAcceptanceOptions{}); !errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) {
			t.Fatalf("AcceptSuggestion(folder missing) error = %v, want ErrWorkspaceRootMissing", err)
		}
		dismissed, err := manager.DismissSuggestion(h.ctx, stored[0].ProfileID, h.workspace.ID, stored[0].ID)
		if err != nil || dismissed.Status != SuggestionStatusDismissed {
			t.Fatalf("DismissSuggestion(folder missing) = %q, %v, want dismissed", dismissed.Status, err)
		}
		pending, err := manager.ListSuggestions(h.ctx, readScope, h.workspace.ID, SuggestionStatusPending)
		if err != nil {
			t.Fatalf("ListSuggestions(folder missing) error = %v", err)
		}
		if got, want := len(pending), len(stored)-1; got != want || pending[0].ID != stored[1].ID {
			t.Fatalf("ListSuggestions(folder missing) = %d suggestions, want the %d pending ones", got, want)
		}
		byPath, err := manager.ListSuggestions(h.ctx, readScope, h.workspaceRoot, SuggestionStatusPending)
		if err != nil || len(byPath) != len(pending) || byPath[0].ID != pending[0].ID {
			t.Fatalf("ListSuggestions(missing path) = %d suggestions, error = %v", len(byPath), err)
		}
		// Without a registration lookup, a missing root cannot establish a workspace ID.
		manager.workspaceResolver = struct{ workspacepkg.RuntimeResolver }{manager.workspaceResolver}
		_, err = manager.ListSuggestions(h.ctx, readScope, h.workspace.ID, SuggestionStatusPending)
		if !errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) {
			t.Fatalf("missing registration lookup = %v, want ErrWorkspaceRootMissing", err)
		}
	})

	t.Run("Should reject a lifecycle command before resolving or creating", func(t *testing.T) {
		t.Parallel()

		h := newManagerResourceHarness(t)
		manager := h.newResourceManager(t)
		suggestion := suggestionForManagerTest(
			h.workspace.ID,
			"suggestion-lifecycle-guard",
			"catalog:v1:lifecycle-guard",
		)
		suggestion.Payload.Prompt = "Run `compozy daemon restart` now."
		created, err := h.db.CreateSuggestion(h.ctx, &suggestion, DefaultSuggestionPendingCap)
		if err != nil {
			t.Fatalf("CreateSuggestion() error = %v", err)
		}
		if _, err := manager.AcceptSuggestion(
			h.ctx,
			created.ProfileID,
			h.workspace.ID,
			created.ID,
			SuggestionAcceptanceOptions{}); !errors.Is(err, ErrDaemonLifecycleCommandBlocked) {
			t.Fatalf("AcceptSuggestion() error = %v, want ErrDaemonLifecycleCommandBlocked", err)
		}
		stored, err := h.db.GetSuggestion(h.ctx, created.ProfileID, h.workspace.ID, created.ID)
		if err != nil {
			t.Fatalf("GetSuggestion() error = %v", err)
		}
		if stored.Status != SuggestionStatusPending {
			t.Fatalf("suggestion status = %q, want pending", stored.Status)
		}
		if _, err := manager.authoritativeJobDefinition(
			h.ctx,
			suggestionJobID(created.ProfileID, created.WorkspaceID, created.DedupKey),
		); !errors.Is(err, ErrJobNotFound) {
			t.Fatalf("authoritativeJobDefinition() error = %v, want ErrJobNotFound", err)
		}
	})

	t.Run("Should preserve edits and deletion when an accepted job restarts", func(t *testing.T) {
		t.Parallel()
		h := newManagerResourceHarness(t)
		manager := h.newResourceManager(t)
		s := suggestionForManagerTest(h.workspace.ID, "suggestion-edited", "catalog:v1:edited")
		if _, err := h.db.CreateSuggestion(h.ctx, &s, DefaultSuggestionPendingCap); err != nil {
			t.Fatal(err)
		}
		accepted, err := manager.AcceptSuggestion(
			h.ctx,
			s.ProfileID,
			s.WorkspaceID,
			s.ID,
			SuggestionAcceptanceOptions{},
		)
		if err != nil {
			t.Fatal(err)
		}
		job := accepted.Job
		job.Enabled, job.Name = false, "Edited review"
		if _, err := manager.UpdateJob(h.ctx, job); err != nil {
			t.Fatal(err)
		}
		for _, deleted := range []bool{false, true} {
			restarted := h.newResourceManager(t)
			if err := restarted.Start(h.ctx); err != nil {
				t.Fatal(err)
			}
			current, err := restarted.GetJob(h.ctx, job.ID)
			if deleted {
				if !errors.Is(err, ErrJobNotFound) {
					t.Fatalf("deleted job = %#v, error = %v", current, err)
				}
			} else {
				if err != nil || current.Enabled || current.Name != job.Name {
					t.Fatalf("edited job = %#v, error = %v", current, err)
				}
				if err := restarted.DeleteJob(h.ctx, job.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := restarted.Shutdown(testutil.Context(t)); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("Should recover an accepted suggestion before scheduler startup", func(t *testing.T) {
		t.Parallel()

		h := newManagerResourceHarness(t)
		suggestion := suggestionForManagerTest(
			h.workspace.ID,
			"suggestion-recovery",
			"catalog:v1:recovery",
		)
		created, err := h.db.CreateSuggestion(h.ctx, &suggestion, DefaultSuggestionPendingCap)
		if err != nil {
			t.Fatalf("CreateSuggestion() error = %v", err)
		}
		accepted, err := h.db.ResolveSuggestion(
			h.ctx,
			created.ProfileID,
			h.workspace.ID,
			created.ID,
			SuggestionStatusAccepted,
		)
		if err != nil {
			t.Fatalf("ResolveSuggestion(accepted) error = %v", err)
		}

		manager := h.newResourceManager(t)
		if err := manager.Start(h.ctx); err != nil {
			t.Fatalf("manager.Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("manager.Shutdown() error = %v", err)
			}
		})
		jobID := suggestionJobID(accepted.ProfileID, accepted.WorkspaceID, accepted.DedupKey)
		job, err := manager.GetJob(h.ctx, jobID)
		if err != nil {
			t.Fatalf("manager.GetJob(recovered) error = %v", err)
		}
		if job.WorkspaceID != h.workspace.ID || job.Name != accepted.Payload.Name {
			t.Fatalf("recovered Job = %#v, want accepted workspace payload", job)
		}
	})
}

func suggestionForManagerTest(workspaceID string, id string, dedupKey string) Suggestion {
	return Suggestion{
		ID:          id,
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: workspaceID,
		Source:      SuggestionSourceCatalog,
		DedupKey:    dedupKey,
		Status:      SuggestionStatusPending,
		Payload: Job{
			ID:          suggestionJobID(store.DefaultProfileID, workspaceID, dedupKey),
			ProfileID:   store.DefaultProfileID,
			Scope:       AutomationScopeWorkspace,
			Name:        "Suggested workspace review",
			TargetKind:  TargetKindAgent,
			AgentName:   "general",
			WorkspaceID: workspaceID,
			Prompt:      "Review the workspace and report priorities.",
			Schedule: &ScheduleSpec{
				Mode:          ScheduleModeCron,
				Expr:          "0 8 * * *",
				CatchUpPolicy: SchedulerCatchUpPolicyRunOnce,
			},
			Enabled:   true,
			Retry:     DefaultRetryConfig(),
			FireLimit: DefaultFireLimitConfig(),
			Source:    JobSourceDynamic,
		},
	}
}

type routineFixtureRunner struct {
	instanceError func(string) error
	reply         func(string) (string, error)
	answer        string
	prompts       []string
}

func (r *routineFixtureRunner) Run(_ context.Context, req backgroundmodel.Request) (backgroundmodel.Response, error) {
	if r.instanceError != nil {
		if err := r.instanceError(req.InstanceID); err != nil {
			return backgroundmodel.Response{}, err
		}
	}
	if req.InstanceID != "instance" || req.Role != backgroundmodel.RoleBackground || req.OperatorTurn ||
		!json.Valid(req.Schema) {
		return backgroundmodel.Response{}, errors.New("unexpected background request")
	}
	r.prompts = append(r.prompts, req.Prompt)
	if r.reply != nil {
		answer, err := r.reply(req.Prompt)
		return backgroundmodel.Response{JSON: json.RawMessage(answer)}, err
	}
	return backgroundmodel.Response{JSON: json.RawMessage(r.answer)}, nil
}

const routineFixtureAnswer = `{"confirmed":true,"name":"Weekly report","cron":"0 9 * * 1","sessions":["a","b"]}`

func TestUsageRoutineSuggestions(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	prior := func(in *RoutineInput, status SuggestionStatus, age time.Duration) {
		item := suggestionForManagerTest(in.WorkspaceID, "prior", routineKey("Prepare weekly project reports."))
		item.Source = SuggestionSourceUsage
		item.Status = status
		item.Payload.Prompt = "Prepare weekly project reports."
		if status != SuggestionStatusPending {
			resolved := in.Now.Add(-age)
			item.ResolvedAt = &resolved
		}
		in.Existing = []Suggestion{item}
	}
	for _, tc := range []struct {
		name        string
		edit        func(*RoutineInput)
		answer      string
		calls, want int
	}{
		{name: "Should suppress a paraphrase of a pending routine", edit: func(in *RoutineInput) {
			prior(in, SuggestionStatusPending, 0)
		}},
		{name: "Should suppress a paraphrase after 29 days", edit: func(in *RoutineInput) {
			prior(in, SuggestionStatusDismissed, RoutineWindow-24*time.Hour)
		}},
		{name: "Should allow a paraphrase after 31 days", calls: 1, want: 1, edit: func(in *RoutineInput) {
			prior(in, SuggestionStatusDismissed, RoutineWindow+24*time.Hour)
		}},
		{name: "Should use the original citations of an edited acceptance", edit: func(in *RoutineInput) {
			prior(in, SuggestionStatusAccepted, time.Hour)
			in.Existing[0].Payload.Prompt = "Send a summary to the team."
			original := in.Messages[0]
			original.MessageID = "original"
			original.Text = "Prepare a weekly project report."
			original.OccurredAt = in.Now.Add(-time.Hour)
			in.Existing[0].Evidence = []SuggestionEvidence{{SessionID: original.SessionID, MessageID: original.MessageID}}
			in.Messages = append(in.Messages, original)
		}},
		{name: "Should skip a similar schedule before calling the model", edit: func(in *RoutineInput) {
			prior(in, SuggestionStatusAccepted, time.Hour)
			in.Schedules = []Job{in.Existing[0].Payload}
			in.Existing = nil
		}},
		{name: "Should not apply another profile's dismissal", calls: 1, want: 1, edit: func(in *RoutineInput) {
			prior(in, SuggestionStatusDismissed, time.Hour)
			in.Existing[0].ProfileID = "other"
		}},
		{name: "Should use the active agent shared by both sessions", calls: 1, want: 1, edit: func(in *RoutineInput) {
			in.Agents = map[string]string{"reporter": "instance"}
			in.InstanceID = "fallback"
			for i := range in.Messages {
				in.Messages[i].AgentName = "reporter"
			}
		}},
		{name: "Should prefer the cited agent when the candidate group has another agent", calls: 1, want: 1, edit: func(in *RoutineInput) {
			in.Agents = map[string]string{"reporter": "report-instance", "coder": "instance"}
			other := in.Messages[0]
			other.SessionID, other.AgentName = "c", "coder"
			for i := range in.Messages {
				in.Messages[i].AgentName = "reporter"
			}
			in.Messages = append(in.Messages, other)
		}},
		{name: "Should need two requests", edit: func(in *RoutineInput) { in.Messages = in.Messages[:1] }},
		{name: "Should require distinct conversations", edit: func(in *RoutineInput) { in.Messages[1].SessionID = "a" }},
		{name: "Should isolate projects", edit: func(in *RoutineInput) { in.Messages[1].WorkspaceID = "another" }},
		{name: "Should isolate profiles", edit: func(in *RoutineInput) { in.Messages[1].ProfileID = "another" }},
		{name: "Should exclude expired evidence", edit: func(in *RoutineInput) { in.Messages[1].OccurredAt = now.Add(-RoutineWindow - time.Second) }},
		{name: "Should exclude secrets before confirmation", edit: func(in *RoutineInput) {
			for i := range in.Messages {
				in.Messages[i].Text += " api_key=secret-value"
			}
		}},
		{name: "Should reject unrelated messages", edit: func(in *RoutineInput) { in.Messages[1].Text = "Find the failing deployment." }},
		{name: "Should reject one repeated citation", calls: 1, answer: strings.Replace(routineFixtureAnswer, `"b"`, `"a"`, 1)},
		{name: "Should reject an invented citation", calls: 1, answer: strings.Replace(routineFixtureAnswer, `"b"`, `"other"`, 1)},
		{name: "Should reject invalid cron", calls: 1, answer: strings.Replace(routineFixtureAnswer, "0 9 * * 1", "bad", 1)},
		{name: "Should respect model rejection", calls: 1, answer: strings.Replace(routineFixtureAnswer, "true", "false", 1)},
		{name: "Should save a routine with cited requests", calls: 1, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newManagerHarness(t)
			runner := &routineFixtureRunner{answer: routineFixtureAnswer}
			if tc.answer != "" {
				runner.answer = tc.answer
			}
			in := RoutineInput{
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: h.workspace.ID,
				Now:         now,
				AgentName:   "coder",
				InstanceID:  "instance",
				Runner:      runner,
				Store:       h.db,
			}
			for i, id := range []string{"a", "b"} {
				in.Messages = append(
					in.Messages,
					RoutineMessage{
						ProfileID:   in.ProfileID,
						WorkspaceID: in.WorkspaceID,
						SessionID:   id,
						MessageID:   "message-" + id,
						OccurredAt:  now.Add(-time.Duration(i) * 7 * 24 * time.Hour),
						Text:        []string{"Prepare the weekly project report.", "Prepare the weekly project report please."}[i],
					},
				)
			}
			if tc.edit != nil {
				tc.edit(&in)
			}
			count, err := SuggestRoutines(h.ctx, in)
			if err != nil || count != tc.want || len(runner.prompts) != tc.calls {
				t.Fatalf("created=%d calls=%d err=%v", count, len(runner.prompts), err)
			}
			rows, err := h.db.ListSuggestions(h.ctx, store.ReadScope{ProfileID: in.ProfileID}, in.WorkspaceID, "")
			if err != nil || len(rows) != tc.want {
				t.Fatalf("suggestions=%+v, error=%v", rows, err)
			}
			if tc.want == 0 {
				return
			}
			got := rows[0]
			if in.Agents != nil && got.Payload.AgentName != "reporter" {
				t.Fatalf("routine agent = %q", got.Payload.AgentName)
			}
			if got.Source != SuggestionSourceUsage || got.Status != SuggestionStatusPending ||
				got.Payload.DeliveryMode != DeliveryModeAct ||
				got.Payload.TargetKind != TargetKindAgentInstance ||
				got.Payload.Prompt != in.Messages[0].Text ||
				got.Payload.Schedule.Expr != "0 9 * * 1" ||
				len(got.Evidence) != 2 ||
				got.Evidence[0].MessageID != "message-a" ||
				got.Evidence[1].SessionID != "b" {
				t.Fatalf("unexpected proposal: %+v", got)
			}
			if _, err := h.db.GetJob(h.ctx, got.Payload.ID); !errors.Is(err, ErrJobNotFound) {
				t.Fatalf("proposal created a schedule: %v", err)
			}
		})
	}
}

func TestRoutineSuggestionLimits(t *testing.T) {
	t.Parallel()
	offline := errors.New("provider offline")
	for _, tc := range []struct {
		name           string
		err            error
		want           int
		allUnsupported bool
	}{
		{"Should skip only the unsupported instance for this sweep", nil, 1, false},
		{"Should report a different instance's provider error", offline, 0, false},
		{"Should request a retry when all candidates use an unsupported provider", acp.ErrNativeAgyToolPolicyUnsupported, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newManagerHarness(t)
			calls := make(map[string]int)
			runner := &routineFixtureRunner{answer: routineFixtureAnswer, instanceError: func(id string) error {
				calls[id]++
				if id == "native" {
					return fmt.Errorf("tool-free role: %w", acp.ErrNativeAgyToolPolicyUnsupported)
				}
				return tc.err
			}}
			in := RoutineInput{
				ProfileID: store.DefaultProfileID, WorkspaceID: h.workspace.ID,
				Now:       time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC),
				AgentName: "coder", InstanceID: "native", Runner: runner, Store: h.db,
				Agents: map[string]string{"coder": "native", "reporter": "instance"},
			}
			wantSupportedCalls := 1
			if tc.allUnsupported {
				in.Agents["reporter"] = "native"
				wantSupportedCalls = 0
			}
			for i, task := range []struct{ agent, text string }{
				{"coder", "List the deployments"},
				{"reporter", "Prepare the weekly report"},
				{"coder", "Send the invoices"},
			} {
				for _, id := range []string{"a", "b"} {
					sessionID := id
					if task.agent == "coder" {
						sessionID = "coder-" + id
					}
					in.Messages = append(in.Messages, RoutineMessage{
						ProfileID: in.ProfileID, WorkspaceID: in.WorkspaceID, AgentName: task.agent,
						SessionID: sessionID, MessageID: fmt.Sprintf("%s-%d", id, i),
						Text: task.text, OccurredAt: in.Now.Add(-time.Duration(i) * time.Hour),
					})
				}
			}
			count, err := SuggestRoutines(h.ctx, in)
			if count != tc.want || !errors.Is(err, tc.err) ||
				errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) != tc.allUnsupported ||
				calls["native"] != 1 || calls["instance"] != wantSupportedCalls {
				t.Fatalf("created=%d calls=%v err=%v", count, calls, err)
			}
		})
	}
	t.Run("Should rotate a bounded confirmation sample across days", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
		groups := make([]routineGroup, maxRoutineAttempts*2)
		for i := range groups {
			groups[i].examples = []RoutineMessage{{Text: fmt.Sprintf("request %d", i)}}
		}
		seen := make(map[string]bool)
		for day := range 2 {
			sample := routineCandidates(groups, &routineExclusions{}, start.AddDate(0, 0, day))
			if len(sample) != maxRoutineAttempts {
				t.Fatalf("sample size = %d", len(sample))
			}
			for _, group := range sample {
				seen[group.examples[0].Text] = true
			}
		}
		if len(seen) != len(groups) {
			t.Fatalf("confirmed %d of %d candidates", len(seen), len(groups))
		}
	})
	t.Run("Should reach a routine after three rejections and a model error on consecutive days", func(t *testing.T) {
		t.Parallel()
		h := newManagerHarness(t)
		failure := errors.New("model unavailable for one request")
		runner := &routineFixtureRunner{reply: func(prompt string) (string, error) {
			switch {
			case strings.Contains(prompt, "Prepare the weekly report"):
				return routineFixtureAnswer, nil
			case strings.Contains(prompt, "Refresh the page"):
				return "", failure
			default:
				return `{"confirmed":false,"name":"","cron":"","sessions":[]}`, nil
			}
		}}
		in := RoutineInput{
			ProfileID: store.DefaultProfileID, WorkspaceID: h.workspace.ID, Now: time.Now().UTC(),
			AgentName: "coder", InstanceID: "instance", Runner: runner, Store: h.db,
		}
		for i, text := range []string{"Continue", "Commit this", "Run the tests", "Refresh the page", "Prepare the weekly report"} {
			for _, id := range []string{"a", "b"} {
				in.Messages = append(in.Messages, RoutineMessage{
					ProfileID:   in.ProfileID,
					WorkspaceID: in.WorkspaceID,
					SessionID:   id,
					MessageID: fmt.Sprintf(
						"%s-%d",
						id,
						i,
					),
					Text:       text,
					OccurredAt: in.Now.Add(-time.Duration(i) * time.Hour),
				})
			}
		}
		for day, want := range []int{1, 0} {
			count, err := SuggestRoutines(h.ctx, in)
			if count != want || !errors.Is(err, failure) {
				t.Fatalf("day %d created %d suggestions: %v", day, count, err)
			}
			in.Existing, err = h.db.ListSuggestions(h.ctx, store.ReadScope{ProfileID: in.ProfileID}, in.WorkspaceID, "")
			if err != nil || len(in.Existing) != 1 || in.Existing[0].Payload.Prompt != "Prepare the weekly report" {
				t.Fatalf("suggestions = %+v, error = %v", in.Existing, err)
			}
			in.Now = in.Now.Add(24 * time.Hour)
		}
	})
	h := newManagerHarness(t)
	runner := &routineFixtureRunner{answer: routineFixtureAnswer}
	in := RoutineInput{
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: h.workspace.ID,
		Now:         time.Now().UTC(),
		AgentName:   "coder",
		InstanceID:  "instance",
		Runner:      runner,
		Store:       h.db,
	}
	for n, text := range []string{"Prepare the report", "Review the project", "Send the invoices", "List the deployments", "Analyze revenue", "Sort the tickets"} {
		for i, id := range []string{"a", "b", "b"} {
			in.Messages = append(
				in.Messages,
				RoutineMessage{
					ProfileID:   in.ProfileID,
					WorkspaceID: in.WorkspaceID,
					SessionID:   id,
					MessageID:   fmt.Sprintf("message-%d-%d", n, i),
					Text:        text,
					OccurredAt:  in.Now.Add(-time.Duration(n+i) * time.Hour),
				},
			)
		}
	}
	for round, want := range []int{3, 2, 0} {
		before := len(runner.prompts)
		count, err := SuggestRoutines(h.ctx, in)
		if err != nil || count != want || len(runner.prompts)-before != want {
			t.Fatalf("round %d created=%d calls=%d error=%v", round, count, len(runner.prompts)-before, err)
		}
		in.Existing, err = h.db.ListSuggestions(
			h.ctx,
			store.ReadScope{ProfileID: in.ProfileID},
			in.WorkspaceID,
			SuggestionStatusPending,
		)
		if err != nil || len(in.Existing) == 0 || len(in.Existing[0].Evidence) != 3 {
			t.Fatalf("occurrences=%+v, error=%v", in.Existing, err)
		}
	}
	if len(in.Existing) != DefaultSuggestionPendingCap {
		t.Fatalf("pending suggestions=%d", len(in.Existing))
	}
}

// IT-027. The stored person-only flag controls the existing editor transaction.
func TestFirstTaskSuggestionAcceptance(t *testing.T) {
	t.Parallel()
	t.Run("Should reject agent acceptance and create one job from the human edit", func(t *testing.T) {
		t.Parallel()
		h := newManagerResourceHarness(t)
		m := h.newResourceManager(t)
		s := suggestionForManagerTest(h.workspace.ID, "first", "first-task:v1:project-overview")
		s.Source = SuggestionSourceCatalog
		s.PersonOnly = true
		if _, err := h.db.CreateSuggestion(h.ctx, &s, 5); err != nil {
			t.Fatal(err)
		}
		accept := func(options SuggestionAcceptanceOptions) error {
			_, err := m.AcceptSuggestion(h.ctx, s.ProfileID, s.WorkspaceID, s.ID, options)
			return err
		}
		if err := accept(SuggestionAcceptanceOptions{}); !errors.Is(err, ErrSuggestionPersonOnly) {
			t.Fatalf("agent: %v", err)
		}
		edit := cloneJob(s.Payload)
		edit.Schedule.Expr = "0 10 * * 3"
		options := SuggestionAcceptanceOptions{Operator: true, Job: &edit}
		if err := accept(options); err != nil {
			t.Fatal(err)
		}
		if err := accept(options); !errors.Is(err, ErrSuggestionResolved) {
			t.Fatalf("replay: %v", err)
		}
		jobs, err := m.ListJobs(h.ctx, JobListQuery{Scope: AutomationScopeWorkspace, WorkspaceID: s.WorkspaceID,
			ReadScope: store.ReadScope{ProfileID: s.ProfileID}, Limit: 5})
		if err != nil || len(jobs.Jobs) != 1 || jobs.Jobs[0].Schedule.Expr != edit.Schedule.Expr {
			t.Fatalf("jobs: %+v, %v", jobs, err)
		}
	})
}
