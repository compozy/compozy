package computers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

func TestComputerPlacement(t *testing.T) {
	t.Parallel()
	candidate := func(id remoteproto.ComputerID, occupied, limit int, state CandidateState) PlacementCandidate {
		return PlacementCandidate{
			ComputerID:  id,
			Name:        string(id),
			Preference:  50,
			WorkspaceID: "ws-" + string(id),
			Occupied:    occupied,
			Limit:       limit,
			State:       state,
		}
	}
	local := candidate(LocalID, 4, 12, "")
	full := candidate(LocalID, 12, 12, "")
	off := candidate(LocalID, 0, 12, "local_execution_disabled")
	b := candidate("b", 0, 16, "")
	preferred := b
	preferred.Preference = 100
	battery := candidate("b", 0, 16, "on_battery")
	busy := candidate("c", 8, 8, "")
	for _, tc := range []struct {
		name       string
		candidates []PlacementCandidate
		want       remoteproto.ComputerID
		reason     PlacementReason
	}{

		{
			"Should keep a free local slot [UT-003]",
			[]PlacementCandidate{b, local},
			LocalID, "local_available",
		},

		{
			"Should choose the lowest share [UT-004]",
			[]PlacementCandidate{full, candidate("b", 4, 8, ""), candidate("c", 1, 8, "")},
			"c", "local_full",
		},

		{
			"Should compare free slots for equal shares [UT-004]",
			[]PlacementCandidate{candidate("a", 1, 4, ""), candidate("b", 2, 8, "")},
			"b", LocalUnavailable,
		},

		{
			"Should break a tie by name [UT-004]",
			[]PlacementCandidate{b, candidate("a", 0, 16, "")},
			"a", LocalUnavailable,
		},

		{
			"Should honor a higher preference [UT-005]",
			[]PlacementCandidate{local, preferred},
			"b", "preferred_computer",
		},

		{
			"Should use the last local slot [UT-006]",
			[]PlacementCandidate{candidate(LocalID, 11, 12, ""), b},
			LocalID, "local_available",
		},

		{
			"Should overflow at the limit [UT-006]",
			[]PlacementCandidate{full, b},
			"b", "local_full",
		},

		{
			"Should avoid high CPU load [UT-007]",
			[]PlacementCandidate{candidate(LocalID, 0, 12, "cpu_busy"), b},
			"b", "local_pressure",
		},

		{
			"Should avoid low memory [UT-007]",
			[]PlacementCandidate{candidate(LocalID, 0, 12, "memory_busy"), b},
			"b", "local_pressure",
		},

		{
			"Should queue here when all full [UT-008]",
			[]PlacementCandidate{busy, full},
			LocalID, AllFull,
		},

		{
			"Should queue at the lowest share with local off [UT-008]",
			[]PlacementCandidate{off, candidate("b", 17, 16, ""), busy},
			"c", AllFull,
		},

		{
			"Should skip remote battery even when full [UT-008]",
			[]PlacementCandidate{off, battery, busy},
			"c", AllFull,
		},

		{
			"Should require at least one candidate [UT-008]",
			[]PlacementCandidate{off, battery},
			"", "",
		},

		{
			"Should require a server before queueing here [UT-008]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "mcp_server_unavailable"), busy},
			"c", AllFull,
		},

		{
			"Should skip unsupported work [UT-008]",
			[]PlacementCandidate{off, candidate("b", 0, 8, "model_unavailable")},
			"", "",
		},

		{
			"Should avoid local battery [UT-008]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "on_battery"), b},
			"b", "local_on_battery",
		},

		{
			"Should avoid local low disk [UT-008]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "low_disk"), b},
			"b", "local_low_disk",
		},

		{
			"Should still queue here on battery [UT-008]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "on_battery")},
			LocalID, NoOtherComputer,
		},

		{
			"Should still queue here with low disk [UT-008]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "low_disk")},
			LocalID, NoOtherComputer,
		},
		{
			"Should report the limit when the local computer is also on battery [UT-008]",
			[]PlacementCandidate{candidate(LocalID, 8, 8, "on_battery"), busy},
			LocalID, AllFull,
		},
		{
			"Should report an unavailable manual computer [UT-007]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "manual_only"), b},
			"b", LocalUnavailable,
		},
		{
			"Should report a missing local provider [UT-007]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "provider_unavailable"), b},
			"b", LocalUnavailable,
		},
		{
			"Should report a missing local project [UT-007]",
			[]PlacementCandidate{candidate(LocalID, 0, 8, "project_not_found"), b},
			"b", LocalUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d, err := SelectPlacement(tc.candidates)
			if tc.want == "" {
				failure, ok := errors.AsType[*Failure](err)
				if !ok || failure.Code != "no_eligible_computer" || failure.Status != http.StatusConflict ||
					len(failure.Details) != len(tc.candidates) {
					t.Fatalf("missing candidate reasons: %v", err)
				}
				for _, c := range tc.candidates {
					if failure.Details[string(c.ComputerID)] != string(c.State) {
						t.Fatalf("wrong state: %v", failure.Details)
					}
				}
				return
			}
			if err != nil || d.Chosen.ComputerID != tc.want || d.Chosen.WorkspaceID != "ws-"+string(tc.want) ||
				d.Reason != tc.reason {
				t.Fatalf("choice = %+v, %v", d, err)
			}
		})
	}
	for _, state := range []CandidateState{
		Selected,
		Available,
		AutomaticLimitReached,
		"cpu_busy",
		"memory_busy",
		"low_disk",
		"on_battery",
		"manual_only",
		"computer_offline",
		"computer_disabled",
		"local_execution_disabled",
		"project_not_found",
		"provider_unavailable",
		"model_unavailable",
		"agent_unavailable",
		"skill_unavailable",
		"mcp_server_unavailable",
		"setup_requires_full_access",
		"not_permitted",
		UpdateRequired,
		NoAnswer,
	} {
		t.Run("Should show "+string(state)+" [UT-009]", func(t *testing.T) {
			t.Parallel()
			other := b
			other.State = state
			if state == Selected {
				other = preferred
			}
			d, err := SelectPlacement([]PlacementCandidate{local, other})
			if err != nil || d.Candidates[1].State != state {
				t.Fatalf("decision = %+v, %v", d, err)
			}
		})
	}
	t.Run("Should queue without a grant under local pressure [UT-008]", func(t *testing.T) {
		t.Parallel()
		for _, state := range []CandidateState{"cpu_busy", "memory_busy", "on_battery", "low_disk"} {
			service := PlacementService{
				Candidates: func(context.Context, PlacementRequest) ([]PlacementCandidate, error) {
					return []PlacementCandidate{candidate(LocalID, 2, 8, state), busy}, nil
				},
				Capacity: func(context.Context, PlacementRequest, *PlacementCandidate) {},
				Acquire: func(context.Context, PlacementRequest, PlacementCandidate) (Reservation, CandidateState) {
					t.Fatal("normal admission must not reserve a slot")
					return Reservation{}, NoAnswer
				},
			}
			d, grant, err := service.Reserve(t.Context(), PlacementRequest{})
			if err != nil || d.Reason != NoOtherComputer || d.Chosen.State != state || grant.ID != "" {
				t.Fatalf("state %s: %+v, grant %+v, %v", state, d, grant, err)
			}
		}
	})
	t.Run("Should probe in parallel and skip a silent reservation [IT-012]", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			service := PlacementService{
				Candidates: func(context.Context, PlacementRequest) ([]PlacementCandidate, error) {
					return []PlacementCandidate{
						local,
						b,
						candidate("old", 0, 8, ""),
						candidate("silent", 0, 8, ""),
					}, nil
				},
				Capacity: func(ctx context.Context, _ PlacementRequest, c *PlacementCandidate) {
					switch c.ComputerID {
					case "old":
						c.State = ProbeState(http.StatusNotFound, nil)
					case "silent":
						<-ctx.Done()
						c.State = ProbeState(0, ctx.Err())
					}
				},
				Acquire: func(ctx context.Context, _ PlacementRequest, c PlacementCandidate) (Reservation, CandidateState) {
					if c.ComputerID == LocalID {
						<-ctx.Done()
						return Reservation{}, NoAnswer
					}
					return Reservation{ID: "winner"}, ""
				},
			}
			d, grant, err := service.Reserve(t.Context(), PlacementRequest{})
			if err != nil || grant.ID != "winner" || d.Chosen.ComputerID != "b" ||
				d.Candidates[2].State != UpdateRequired ||
				d.Candidates[3].State != NoAnswer ||
				time.Since(start) != 7*time.Second {
				t.Fatalf("after %v: %+v, %+v, %v", time.Since(start), d, grant, err)
			}
		})
	})
	t.Run("Should release a grant obtained during cancellation [IT-001]", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		released := 0
		service := PlacementService{
			Candidates: func(context.Context, PlacementRequest) ([]PlacementCandidate, error) {
				return []PlacementCandidate{local}, nil
			},
			Capacity: func(context.Context, PlacementRequest, *PlacementCandidate) {},
			Acquire: func(context.Context, PlacementRequest, PlacementCandidate) (Reservation, CandidateState) {
				cancel()
				return Reservation{ID: "unused", Release: func() { released++ }}, ""
			},
		}
		_, grant, err := service.Reserve(ctx, PlacementRequest{})
		if !errors.Is(err, context.Canceled) || released != 1 || grant.ID != "" {
			t.Fatalf("grant %+v, released %d, %v", grant, released, err)
		}
	})
	t.Run("Should try each grant once and queue without a grant [IT-001]", func(t *testing.T) {
		var attempts []remoteproto.ComputerID
		released := 0
		service := PlacementService{
			Candidates: func(context.Context, PlacementRequest) ([]PlacementCandidate, error) {
				return []PlacementCandidate{local, b}, nil
			},
			Capacity: func(context.Context, PlacementRequest, *PlacementCandidate) {},
			Acquire: func(_ context.Context, _ PlacementRequest, c PlacementCandidate) (Reservation, CandidateState) {
				attempts = append(attempts, c.ComputerID)
				if len(attempts) > 2 {
					t.Fatal("retried a refused grant")
				}
				return Reservation{Release: func() { released++ }}, AutomaticLimitReached
			},
		}
		d, grant, err := service.Reserve(t.Context(), PlacementRequest{})
		if err != nil || grant.ID != "" || grant.Release != nil || d.Reason != AllFull ||
			d.Chosen.ComputerID != LocalID ||
			released != 2 ||
			!slices.Equal(attempts, []remoteproto.ComputerID{LocalID, "b"}) {
			t.Fatalf("attempts %v, releases %d, choice %+v, %v", attempts, released, d, err)
		}
	})
}

func TestLocalExecutionSettings(t *testing.T) {
	t.Parallel()

	// Rule 14 requires a remote computer before switching this installation to controller-only.
	t.Run("Should leave execution enabled when no remote computer has been added [UT-101]", func(t *testing.T) {
		t.Parallel()
		initial := config.DefaultComputersConfig()
		next := initial
		next.LocalRunAgents = false
		err := ValidateLocalExecutionChange(initial, next, 0)
		failure, ok := errors.AsType[*Failure](err)
		if !ok || failure.Status != http.StatusBadRequest || failure.Code != "config_invalid" ||
			failure.Message != "Add a computer first" {
			t.Fatalf("turn execution off with no remote computer = %+v", failure)
		}
		if err := ValidateLocalExecutionChange(initial, next, 1); err != nil {
			t.Fatalf("turn execution off with an added computer: %v", err)
		}
	})
}
