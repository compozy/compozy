package automation

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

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
				)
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
		if _, err := manager.AcceptSuggestion(h.ctx, created.ProfileID, h.workspace.ID, created.ID); err != nil {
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
		); !errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) {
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
		); !errors.Is(err, ErrDaemonLifecycleCommandBlocked) {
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
