package loop_test

import (
	"errors"
	"testing"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop"
)

func TestProfileIsolation(t *testing.T) {
	t.Parallel()

	t.Run("Should never widen missing ReadScope in NormalizeNodeInventoryQuery", func(t *testing.T) {
		t.Parallel()

		if _, err := loop.NormalizeNodeInventoryQuery(loop.NodeInventoryQuery{
			WorkspaceID: "ws-1",
			State:       loop.NodeInventoryQuarantined,
		}); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("NormalizeNodeInventoryQuery(empty ReadScope) error = %v, want ErrValidation", err)
		}

		// User-scoped (empty WorkspaceID) with explicit single profile succeeds.
		norm, err := loop.NormalizeNodeInventoryQuery(loop.NodeInventoryQuery{
			ReadScope:    actorpkg.ReadScope{ProfileID: "profile-a"},
			WorkspaceIDs: []loop.WorkspaceID{" ws-1 ", "ws-2"},
			State:        loop.NodeInventoryAttention,
		})
		if err != nil {
			t.Fatalf("NormalizeNodeInventoryQuery(user scope) error = %v", err)
		}
		if norm.ReadScope.AllProfiles || norm.ReadScope.ProfileID != "profile-a" || len(norm.WorkspaceIDs) != 2 {
			t.Fatalf("normalized query = %#v, want profile-a without AllProfiles", norm)
		}
	})

	t.Run("Should authorize both run_id and against_run in DiffRun", func(t *testing.T) {
		t.Parallel()

		store := newTimeTravelFakeStore()
		base := loop.Run{
			ID: "run-base", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: "delivery",
			Status: loop.StatusDone, Generation: 1, DefinitionDigest: "dig-1",
		}
		againstOther := loop.Run{
			ID: "run-other", ProfileID: "profile-b", WorkspaceID: "ws-1", LoopName: "delivery",
			Status: loop.StatusDone, Generation: 1, DefinitionDigest: "dig-1",
		}
		store.seed(base)
		store.seed(againstOther)
		svc := newTestServiceWithOptions(t, store, validDefinition()).(loop.TimeTravelService)

		// Empty ReadScope rejected.
		if _, err := svc.DiffRun(t.Context(), "ws-1", loop.DiffQuery{
			RunID: "run-base",
		}); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("DiffRun(empty ReadScope) error = %v, want ErrValidation", err)
		}

		// Cross-profile base masked as ErrRunNotFound.
		if _, err := svc.DiffRun(t.Context(), "ws-1", loop.DiffQuery{
			ReadScope: actorpkg.ReadScope{ProfileID: "profile-b"},
			RunID:     "run-base",
		}); !errors.Is(err, loop.ErrRunNotFound) {
			t.Fatalf("DiffRun(cross-profile base) error = %v, want ErrRunNotFound", err)
		}

		// Cross-profile against_run masked as ErrRunNotFound even when base matches.
		if _, err := svc.DiffRun(t.Context(), "ws-1", loop.DiffQuery{
			ReadScope:    actorpkg.ReadScope{ProfileID: "profile-a"},
			RunID:        "run-base",
			AgainstRunID: "run-other",
		}); !errors.Is(err, loop.ErrRunNotFound) {
			t.Fatalf("DiffRun(cross-profile against) error = %v, want ErrRunNotFound", err)
		}
	})

	t.Run("Should require profileID in GetConfig", func(t *testing.T) {
		t.Parallel()

		store := newFakeLoopStore()
		svc := newTestService(t, store, validDefinition())
		if _, err := svc.GetConfig(t.Context(), "ws-1", "   ", "delivery"); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("GetConfig(empty profileID) error = %v, want ErrValidation", err)
		}
	})

	t.Run("Should enforce single-profile ownership before side effects in shared mutations", func(t *testing.T) {
		t.Parallel()

		store := newTimeTravelFakeStore()
		run := loop.Run{
			ID: "run-a", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: "delivery",
			Status: loop.StatusRunning, Generation: 1,
		}
		store.seed(run)
		svc := newTestServiceWithOptions(t, store, validDefinition())
		ttSvc := svc.(loop.TimeTravelService)

		allProfilesActor := humanActorForProfile(t, "profile-a")
		allProfilesActor.ReadScope = actorpkg.ReadScope{AllProfiles: true}
		emptyScopeActor := humanActorForProfile(t, "profile-a")
		emptyScopeActor.ReadScope = actorpkg.ReadScope{}
		wrongProfileActor := humanActorForProfile(t, "profile-b")

		if err := svc.Pause(t.Context(), "ws-1", "run-a", allProfilesActor); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("Pause(AllProfiles) error = %v, want ErrValidation", err)
		}
		if err := svc.Pause(t.Context(), "ws-1", "run-a", emptyScopeActor); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("Pause(empty scope) error = %v, want ErrValidation", err)
		}
		if err := svc.Pause(t.Context(), "ws-1", "run-a", wrongProfileActor); !errors.Is(err, loop.ErrRunNotFound) {
			t.Fatalf("Pause(wrong profile) error = %v, want ErrRunNotFound", err)
		}
		if err := svc.CancelRun(t.Context(), "ws-1", "run-a", "stop", wrongProfileActor); !errors.Is(
			err,
			loop.ErrRunNotFound,
		) {
			t.Fatalf("CancelRun(wrong profile) error = %v, want ErrRunNotFound", err)
		}
		if err := svc.CancelNode(t.Context(), "ws-1", "run-a", "worker", nil, "stop", wrongProfileActor); !errors.Is(
			err,
			loop.ErrRunNotFound,
		) {
			t.Fatalf("CancelNode(wrong profile) error = %v, want ErrRunNotFound", err)
		}
		if _, err := ttSvc.RerunFromNode(t.Context(), loop.RerunInput{
			WorkspaceID: "ws-1", RunID: "run-a", FromNode: "worker", Reason: "retry",
			RequestID: "req-1", Actor: wrongProfileActor,
		}); !errors.Is(err, loop.ErrRunNotFound) {
			t.Fatalf("RerunFromNode(wrong profile) error = %v, want ErrRunNotFound", err)
		}
		if len(store.cancellationRequests) != 0 {
			t.Fatalf("store received %d cancellation mutations despite profile mismatch, want 0",
				len(store.cancellationRequests))
		}
	})
}
