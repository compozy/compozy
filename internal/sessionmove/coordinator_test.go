package sessionmove

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/worktree"
)

const testMoveID = "mv_01JF8Q2Z7K4T00000000000001"

type testBridge struct {
	mu         sync.Mutex
	operations []string
	dispatch   func(remoteproto.ComputerID, *http.Request) (any, int)
}

func (b *testBridge) List(context.Context) ([]computers.View, error) {
	return []computers.View{
		{
			ID: "cmp_A", Name: "Source",
			Status: computers.Connected,
			Scopes: remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, false),
		},
		{
			ID: "cmp_B", Name: "Target",
			Status: computers.Connected,
			Scopes: remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, false),
		},
	}, nil
}

func (b *testBridge) RoundTrip(
	_ context.Context,
	computer remoteproto.ComputerID,
	req *http.Request,
) (*http.Response, error) {
	b.mu.Lock()
	b.operations = append(b.operations, req.Method+" "+req.URL.Path)
	b.mu.Unlock()
	data, status := b.dispatch(computer, req)
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
}

func moveCoordinatorFixture(t *testing.T, identity Identity, bridge Bridge) (*Coordinator, *globaldb.GlobalDB) {
	t.Helper()
	return coordinatorWithProjects(t, identity, bridge, nil)
}

func coordinatorWithProjects(
	t *testing.T,
	identity Identity,
	bridge Bridge,
	projects session.MoveWorktrees,
) (*Coordinator, *globaldb.GlobalDB) {
	t.Helper()
	home := t.TempDir()
	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	manager, err := session.NewManager(session.WithHomePaths(paths))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	peer := &Peer{
		Service: session.NewMoveService(
			manager,
			db,
			projects,
			config.DefaultSessionMoveConfig(),
			session.MoveEnvironment{},
		),
		Identity: func() Identity { return identity },
	}
	c := New(t.Context(), peer, bridge, db, time.Second, time.Now, slog.Default(), nil)
	t.Cleanup(c.Close)
	return c, db
}

func linkedFixtureIdentity() Identity {
	return Identity{
		ComputerID: "cmp_C",
		Name:       "Controller",
		AccountID:  "acc_fixture",
		Plan:       "pro",
	}
}

func remoteTestRow(phase string) store.SessionMove {
	return store.SessionMove{
		MoveID:           testMoveID,
		Role:             store.MoveRoleSource,
		Phase:            phase,
		Attempt:          1,
		Generation:       1,
		Protocol:         remoteproto.SessionMoveProtocol,
		SourceComputerID: "cmp_A",
		TargetComputerID: "cmp_B",
		SourceSessionID:  "sess_source",
		PhaseEnteredAt:   time.Now().UTC().Add(-time.Minute),
	}
}

func TestMoveCoordinatorPreflight(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		edit       func(*Identity)
	}{
		{"Should refuse an unlinked controller", "move_requires_linked_computer", func(i *Identity) { i.ComputerID = "" }},
		{"Should refuse a free account", "move_requires_pro", func(i *Identity) { i.Plan = "free" }},
		{"Should refuse a move to the source computer", "move_same_computer", func(*Identity) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			identity := linkedFixtureIdentity()
			tc.edit(&identity)
			c, _ := moveCoordinatorFixture(t, identity, nil)
			result, err := c.Preflight(t.Context(), contract.StartComputerMoveRequest{
				Source: contract.ComputerMoveSourceInput{
					SessionID: "sess_source",
				},
				Target: contract.ComputerMoveTargetInput{Computer: "local"},
			})
			if err != nil || result.Eligible || result.Refusal == nil || result.Refusal.Code != tc.code {
				t.Fatalf("preflight = %+v, %v, want %s", result, err, tc.code)
			}
		})
	}
}

// UT-040. Controller request idempotency is keyed before a repeated admission.
func TestMoveCoordinatorStartReplay(t *testing.T) {
	t.Run("Should replay the same request and refuse a changed request for its key", func(t *testing.T) {
		t.Parallel()
		c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), nil)
		request := contract.StartComputerMoveRequest{
			Target:         contract.ComputerMoveTargetInput{Computer: "cmp_B"},
			IdempotencyKey: "fixture",
		}
		digest, err := session.MoveContentDigest(request)
		if err != nil {
			t.Fatal(err)
		}
		route := store.SessionMoveRoute{
			MoveID:           testMoveID,
			Protocol:         remoteproto.SessionMoveProtocol,
			SourceComputerID: "cmp_A",
			TargetComputerID: "cmp_B",
			Phase:            store.MoveMoved,
			IdempotencyKey:   &request.IdempotencyKey,
		}
		if err := encodeCheckpoint(&route, &checkpoint{RequestDigest: digest}); err != nil {
			t.Fatal(err)
		}
		if err := db.InsertSessionMoveRoute(t.Context(), route); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			result, err := c.Start(t.Context(), request)
			if err != nil || result.MoveID != testMoveID {
				t.Fatalf("replay = %+v, %v", result, err)
			}
		}
		request.Target.Computer = "cmp_other"
		if _, err := c.Start(t.Context(), request); err == nil || Failure(err).Code != "move_conflict" {
			t.Fatalf("changed request = %v", err)
		}
	})
}

// UT-126, UT-140. Reads merge routes and live journals without invoking a write.
func TestMoveCoordinatorReads(t *testing.T) {
	for _, tc := range []struct {
		name, controller string
		seen             time.Duration
		route            bool
	}{
		{"Should report an owned route as this", "this", 0, true},
		{"Should report a live peer controller as other", "other", 30 * time.Second, false},
		{"Should report an expired controller as none", "none", 3 * time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := remoteTestRow(store.MoveExporting)
			row.ControllerComputerID, row.ControllerSeenAt = "cmp_other", time.Now().Add(-tc.seen)
			bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, req *http.Request) (any, int) {
				if computer == "cmp_A" {
					if strings.HasSuffix(req.URL.Path, "list-open") {
						return []Journal{journalView(&row)}, http.StatusOK
					}
					return journalView(&row), http.StatusOK
				}
				return ErrorResponse{Code: "move_not_found"}, http.StatusNotFound
			}}
			c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
			if tc.route {
				if err := db.InsertSessionMoveRoute(
					t.Context(),
					store.SessionMoveRoute{
						MoveID:           testMoveID,
						Protocol:         row.Protocol,
						Phase:            row.Phase,
						SourceComputerID: row.SourceComputerID,
						TargetComputerID: row.TargetComputerID,
					},
				); err != nil {
					t.Fatal(err)
				}
			}
			result, err := c.Status(t.Context(), testMoveID, false)
			if err != nil || result.Controller != tc.controller {
				t.Fatalf("status = %+v,%v", result, err)
			}
			list, err := c.List(t.Context(), true, false)
			if err != nil || len(list.Moves) != 1 || list.Moves[0].Controller != tc.controller {
				t.Fatalf("list = %+v,%v", list, err)
			}
			if _, found, err := db.SessionMoveRoute(t.Context(), testMoveID); err != nil || found != tc.route {
				t.Fatalf("route found after reads = %t, %v", found, err)
			}
			if slices.ContainsFunc(
				bridge.operations,
				func(call string) bool { return !strings.HasPrefix(call, "GET ") },
			) {
				t.Fatalf("read sent driving calls: %v", bridge.operations)
			}
		})
	}
}

func testMoveToken(t *testing.T, decision string, attempt int64) string {
	t.Helper()
	return testMoveTokenForID(t, testMoveID, decision, attempt)
}

func testMoveTokenForID(t *testing.T, id, decision string, attempt int64) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, err := remoteproto.SignMoveDecision(
		key,
		remoteproto.SignedDecision{
			Protocol:              remoteproto.SessionMoveProtocol,
			AccountID:             "acc_fixture",
			MoveID:                id,
			Generation:            1,
			Decision:              decision,
			Attempt:               attempt,
			ManifestDigest:        strings.Repeat("a", 64),
			PreparedReceiptDigest: strings.Repeat("b", 64),
			IssuedAt:              time.Now().Unix(),
			Source:                remoteproto.MoveDecisionSource{ComputerID: "cmp_A", SessionID: "sess_source"},
			Target:                remoteproto.MoveDecisionTarget{ComputerID: "cmp_B"},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// UT-048, UT-140. Recovery adopts an expired controller's committed move and completes it.
func TestMoveCoordinatorRecoversRecordedCommit(t *testing.T) {
	t.Run("Should resume a recorded decision without a transfer or another decide call", func(t *testing.T) {
		t.Parallel()
		row := remoteTestRow(store.MoveCommitted)
		row.DecisionToken = testMoveToken(t, "commit", 1)
		bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "list-open") && computer == "cmp_A":
				return []Journal{journalView(&row)}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "list-open"):
				return []Journal{}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "activate"):
				return session.MoveActivationReceipt{MoveID: testMoveID, SessionID: "sess_target"}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "complete"):
				return struct{}{}, http.StatusOK
			case req.Method == http.MethodGet && computer == "cmp_A":
				done := row
				done.Phase, done.TargetSessionID = store.MoveMoved, "sess_target"
				return journalView(&done), http.StatusOK
			default:
				return ErrorResponse{Code: "move_conflict"}, http.StatusConflict
			}
		}}
		c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		c.recover(t.Context())
		testutil.Eventually(t, "adopted move completed", 2*time.Second, func() bool {
			route, found, err := db.SessionMoveRoute(t.Context(), testMoveID)
			return err == nil && found && route.Phase == store.MoveMoved && route.Adopted == 1
		})
		bridge.mu.Lock()
		defer bridge.mu.Unlock()
		if slices.ContainsFunc(bridge.operations, func(call string) bool {
			return strings.HasPrefix(call, "POST ") && !strings.HasSuffix(call, "activate") &&
				!strings.HasSuffix(call, "complete")
		}) {
			t.Fatalf("recovery issued an unexpected mutation: %v", bridge.operations)
		}
	})
}

// UT-042 and UT-140. An unknown id can be adopted by explicit cancellation.
func TestMoveCoordinatorCancelAdoption(t *testing.T) {
	t.Run("Should ask the source to decide and relay its signed abort", func(t *testing.T) {
		t.Parallel()
		row := remoteTestRow(store.MoveExporting)
		token := testMoveToken(t, "abort", 1)
		var decided atomic.Bool
		var aborts atomic.Int64
		bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/decide"):
				decided.Store(true)
				return DecisionResponse{Decision: "abort", Token: token}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/abort"):
				if !decided.Load() {
					return ErrorResponse{Code: "move_decision_invalid"}, http.StatusConflict
				}
				aborts.Add(1)
				return struct{}{}, http.StatusOK
			case computer == "cmp_A" && req.Method == http.MethodGet:
				current := row
				if decided.Load() {
					current.Phase, current.DecisionToken = store.MoveAborted, token
				}
				return journalView(&current), http.StatusOK
			default:
				return ErrorResponse{Code: "move_not_found"}, http.StatusNotFound
			}
		}}
		c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		result, err := c.Cancel(t.Context(), row.MoveID)
		if err != nil || result.Phase != store.MoveAborted || aborts.Load() == 0 {
			t.Fatalf("cancel = %+v, %v, target abort calls = %d", result, err, aborts.Load())
		}
		route, found, err := db.SessionMoveRoute(t.Context(), row.MoveID)
		if err != nil || !found || route.Adopted != 1 {
			t.Fatalf("cancel route = %+v, %t, %v", route, found, err)
		}
	})
}

// UT-123. Transfer retry carries a new attempt and an explicitly self-contained bundle request.
func TestMoveCoordinatorRetriesMissingPrerequisite(t *testing.T) {
	t.Run("Should request and relay a self-contained second attempt", func(t *testing.T) {
		t.Parallel()
		row := remoteTestRow(store.MoveExporting)
		row.DeadlineAt = time.Now().Add(time.Minute)
		token := testMoveToken(t, "commit", 2)
		var export ExportRequest
		var payloadAttempt string
		bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/export"):
				if err := json.UnmarshalRead(req.Body, &export); err != nil {
					return ErrorResponse{Code: "invalid_request"}, http.StatusBadRequest
				}
				return session.MoveManifest{Attempt: export.Attempt}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/payload"):
				payloadAttempt = req.URL.Query().Get("attempt")
				return struct{}{}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/prepare"):
				if payloadAttempt == "1" {
					return ErrorResponse{Code: "move_bundle_prerequisite_missing"}, http.StatusConflict
				}
				if payloadAttempt != "2" || !export.SelfContained {
					return ErrorResponse{Code: "move_conflict"}, http.StatusConflict
				}
				return session.MovePreparedReceipt{
					MoveID:         row.MoveID,
					Attempt:        2,
					ManifestDigest: strings.Repeat("a", 64),
				}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/decide"):
				var input DecideRequest
				if err := json.UnmarshalRead(
					req.Body,
					&input,
				); err != nil || input.Decision != "commit" ||
					input.PreparedReceipt.Attempt != 2 {
					return ErrorResponse{Code: "move_decision_invalid"}, http.StatusConflict
				}
				return DecisionResponse{Decision: "commit", Token: token}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/activate"):
				return session.MoveActivationReceipt{MoveID: row.MoveID, SessionID: "sess_target"}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/complete"):
				row.Phase = store.MoveMoved
				return struct{}{}, http.StatusOK
			default:
				return journalView(&row), http.StatusOK
			}
		}}
		c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		route := store.SessionMoveRoute{
			MoveID:           row.MoveID,
			Protocol:         row.Protocol,
			Phase:            row.Phase,
			Attempt:          1,
			SourceComputerID: row.SourceComputerID,
			TargetComputerID: row.TargetComputerID,
			SourceSessionID:  row.SourceSessionID,
		}
		if err := db.InsertSessionMoveRoute(t.Context(), route); err != nil {
			t.Fatal(err)
		}
		if err := c.drive(t.Context(), route); err != nil {
			t.Fatal(err)
		}
		if row.Phase != store.MoveMoved || export.Attempt != 2 || !export.SelfContained || payloadAttempt != "2" {
			t.Fatalf("retry: phase %s, export %+v, payload attempt %q", row.Phase, export, payloadAttempt)
		}
	})
}

func TestMovePreflightRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code, hint string
	}{
		{"move_policy_unsupported", "permissions"},
		{"move_live_descendants", "side chats"},
		{"move_worktree_shared", "Archive"},
		{"move_capture_unstable", "Pause edits"},
		{"move_shallow_repository", "git fetch"},
	} {
		t.Run("Should explain a legacy source refusal for "+tc.code, func(t *testing.T) {
			t.Parallel()
			bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
				if strings.HasSuffix(req.URL.Path, "/identity") {
					return contract.RuntimeIdentityPayload{
						Capabilities: []string{remoteproto.SessionMoveProtocol},
					}, http.StatusOK
				}
				phrase := strings.ReplaceAll(strings.TrimPrefix(tc.code, "move_"), "_", " ")
				return ErrorResponse{Code: tc.code, Error: phrase}, http.StatusConflict
			}}
			c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
			response, err := c.Preflight(t.Context(), contract.StartComputerMoveRequest{
				Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
			})
			if err != nil || response.Eligible || response.Refusal == nil ||
				response.Refusal.Code != tc.code || !strings.Contains(response.Refusal.Message, tc.hint) {
				t.Fatalf("preflight = %+v, %v", response, err)
			}
		})
	}
	t.Run("Should block only the destination missing shallow history", func(t *testing.T) {
		t.Parallel()
		bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/identity"):
				return contract.RuntimeIdentityPayload{
					Capabilities: []string{remoteproto.SessionMoveProtocol},
				}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/inspect"):
				var inspection Inspection
				inspection.Git = worktree.MoveEstimate{
					Head:         "local",
					ShallowRoots: []string{"base"},
					Candidates:   []string{"base"},
				}
				return inspection, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/check-target"):
				var target session.MoveTargetInspection
				if computer == "cmp_B" {
					target.Prerequisites.KnownCommits = []string{"base"}
				} else {
					target.Prerequisites.Fetch = "failed"
				}
				return target, http.StatusOK
			default:
				return ErrorResponse{Code: "move_target_unavailable"}, http.StatusServiceUnavailable
			}
		}}
		c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		request := contract.StartComputerMoveRequest{
			Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
			Target: contract.ComputerMoveTargetInput{Computer: "cmp_B"},
		}
		response, err := c.Preflight(t.Context(), request)
		if err != nil || !response.Eligible {
			t.Fatalf("shared boundary preflight = %+v, %v", response, err)
		}
		request.Source.Computer, request.Target.Computer = "cmp_B", "cmp_A"
		response, err = c.Preflight(t.Context(), request)
		if err != nil || response.Eligible || len(response.Targets) != 1 ||
			response.Targets[0].Refusal == nil || response.Targets[0].Refusal.Code != "move_shallow_repository" ||
			!strings.Contains(response.Targets[0].Refusal.Message, "access to origin") {
			t.Fatalf("missing boundary preflight = %+v, %v", response, err)
		}
	})
}

func TestMoveCoordinatorTargetRefusals(t *testing.T) {
	for _, code := range []string{"move_agent_missing", "move_provider_unauthenticated", "move_target_runs_no_agents", "move_target_not_admitting"} {
		t.Run("Should preserve the target refusal "+code, func(t *testing.T) {
			t.Parallel()
			bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
				switch {
				case strings.HasSuffix(req.URL.Path, "/identity"):
					return contract.RuntimeIdentityPayload{
						Capabilities: []string{remoteproto.SessionMoveProtocol},
					}, http.StatusOK
				case strings.HasSuffix(req.URL.Path, "/inspect"):
					return Inspection{}, http.StatusOK
				default:
					return ErrorResponse{Code: code, Error: "Target refused preflight."}, errorStatus(code)
				}
			}}
			c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
			response, err := c.Preflight(t.Context(), contract.StartComputerMoveRequest{
				Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
				Target: contract.ComputerMoveTargetInput{Computer: "cmp_B"},
			})
			if err != nil || response.Eligible || len(response.Targets) != 1 ||
				response.Targets[0].Refusal == nil || response.Targets[0].Refusal.Code != code {
				t.Fatalf("target preflight = %+v, %v, want %s", response, err, code)
			}
		})
	}
}

// Verify the controller relays the setup milestone while prepare is still open.
func TestMoveCoordinatorRelaysSetupAllowance(t *testing.T) {
	t.Run("Should relay setup_running for the active attempt before accepting the receipt", func(t *testing.T) {
		t.Parallel()
		row := remoteTestRow(store.MoveExporting)
		row.DeadlineAt = time.Now().Add(time.Minute)
		setup := make(chan ProgressRequest, 1)
		bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/payload"):
				return struct{}{}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/prepare"):
				select {
				case request := <-setup:
					if request.Step == "setup_running" && request.Attempt == 1 {
						return session.MovePreparedReceipt{MoveID: row.MoveID, Attempt: 1}, http.StatusOK
					}
					return ErrorResponse{Code: "move_conflict"}, http.StatusConflict
				case <-req.Context().Done():
					return ErrorResponse{Code: "move_timeout"}, http.StatusGatewayTimeout
				}
			case strings.HasSuffix(req.URL.Path, "/progress"):
				var request ProgressRequest
				if err := json.UnmarshalRead(req.Body, &request); err != nil {
					return ErrorResponse{Code: "invalid_request"}, http.StatusBadRequest
				}
				setup <- request
				return struct{}{}, http.StatusOK
			case computer == "cmp_B":
				target := row
				target.Role, target.Phase, target.PrepareStep = store.MoveRoleTarget, store.MovePreparing, "setup_running"
				return journalView(&target), http.StatusOK
			default:
				return journalView(&row), http.StatusOK
			}
		}}
		c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		route := store.SessionMoveRoute{MoveID: row.MoveID, Protocol: row.Protocol, Phase: row.Phase, Attempt: 1,
			SourceComputerID: row.SourceComputerID, TargetComputerID: row.TargetComputerID}
		if err := db.InsertSessionMoveRoute(t.Context(), route); err != nil {
			t.Fatal(err)
		}
		var seen bool
		receipt, err := c.prepare(t.Context(), &route, new(checkpoint), &session.MoveManifest{
			Attempt: 1, SetupAllowanceMS: 5000,
		}, &seen)
		if err != nil || receipt.MoveID != row.MoveID || !seen {
			t.Fatalf("receipt = %+v, setup relayed = %t, error = %v", receipt, seen, err)
		}
	})
}

// UT-122. A cancel racing an already recorded commit cannot cause a target abort.
func TestMoveCoordinatorCancelAfterLostCommitReply(t *testing.T) {
	t.Run("Should deliver the recorded commit after the canceling controller loses the race", func(t *testing.T) {
		t.Parallel()
		var cases sync.Map
		bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, req *http.Request) (any, int) {
			key, operation, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, PeerPath+"/"), "/")
			value, ok := cases.Load(key)
			if !ok {
				return ErrorResponse{Code: "move_not_found"}, http.StatusNotFound
			}
			return value.(*commitRace).dispatch(computer, operation, req)
		}}
		first, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		other := linkedFixtureIdentity()
		other.ComputerID = "cmp_D"
		second, _ := moveCoordinatorFixture(t, other, bridge)
		for range 200 {
			race := &commitRace{
				row: remoteTestRow(
					store.MoveExporting,
				),
				abortArrived:   make(chan struct{}),
				commitRecorded: make(chan struct{}),
			}
			race.row.MoveID = newMoveID()
			race.token = testMoveTokenForID(t, race.row.MoveID, "commit", 1)
			cases.Store(race.row.MoveID, race)
			assertCommitWinsRace(t, first, second, db, race)
		}
	})
}

type commitRace struct {
	row                          store.SessionMove
	token                        string
	abortArrived, commitRecorded chan struct{}
	activated, aborted           atomic.Bool
}

func (r *commitRace) dispatch(computer remoteproto.ComputerID, operation string, req *http.Request) (any, int) {
	switch operation {
	case "decide":
		var input DecideRequest
		if err := json.UnmarshalRead(req.Body, &input); err != nil {
			return ErrorResponse{Code: "invalid_request"}, http.StatusBadRequest
		}
		if input.Decision == "abort" {
			close(r.abortArrived)
			select {
			case <-r.commitRecorded:
				return ErrorResponse{Code: "move_committed"}, http.StatusConflict
			case <-req.Context().Done():
				return ErrorResponse{Code: "move_timeout"}, http.StatusGatewayTimeout
			}
		}
		select {
		case <-r.abortArrived:
			close(r.commitRecorded)
			return ErrorResponse{}, http.StatusBadGateway
		case <-req.Context().Done():
			return ErrorResponse{Code: "move_timeout"}, http.StatusGatewayTimeout
		}
	case "activate":
		r.activated.Store(true)
		return session.MoveActivationReceipt{MoveID: r.row.MoveID, SessionID: "sess_target"}, http.StatusOK
	case "abort":
		r.aborted.Store(true)
		return struct{}{}, http.StatusOK
	case "complete":
		return struct{}{}, http.StatusOK
	}
	if computer != "cmp_A" {
		return ErrorResponse{Code: "move_not_found"}, http.StatusNotFound
	}
	current := r.row
	select {
	case <-r.commitRecorded:
		current.Phase, current.DecisionToken = store.MoveCommitted, r.token
	default:
	}
	return journalView(&current), http.StatusOK
}

func assertCommitWinsRace(t *testing.T, first, second *Coordinator, db *globaldb.GlobalDB, race *commitRace) {
	t.Helper()
	row := race.row
	route := store.SessionMoveRoute{
		MoveID:           row.MoveID,
		Protocol:         row.Protocol,
		Phase:            row.Phase,
		Attempt:          1,
		SourceComputerID: row.SourceComputerID,
		TargetComputerID: row.TargetComputerID,
		SourceSessionID:  row.SourceSessionID,
	}
	if err := db.InsertSessionMoveRoute(t.Context(), route); err != nil {
		t.Fatal(err)
	}
	var commitErr error
	var workers sync.WaitGroup
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	workers.Go(func() {
		commitErr = first.commit(
			ctx,
			&route,
			new(checkpoint),
			session.MovePreparedReceipt{Attempt: 1, ManifestDigest: strings.Repeat("a", 64)},
		)
	})
	_, err := second.Cancel(ctx, row.MoveID)
	workers.Wait()
	if err == nil || Failure(err).Code != "move_committed" || commitErr != nil || !race.activated.Load() ||
		race.aborted.Load() {
		t.Fatalf(
			"cancel %v, commit %v, activated %t, aborted %t",
			err,
			commitErr,
			race.activated.Load(),
			race.aborted.Load(),
		)
	}
}

// UT-052. A proposal cannot create a card when plan or computer validation fails.
func TestComputerMoveProposalRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, plan, code string
	}{
		{"Should refuse a free plan", "free", "move_requires_pro"},
		{"Should refuse an unknown computer", "pro", "computer_not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			identity := linkedFixtureIdentity()
			identity.Plan = tc.plan
			coordinator, _ := moveCoordinatorFixture(t, identity, &testBridge{})
			id, target, err := coordinator.Propose(t.Context(), "sess_fixture", "unknown-computer", "Continue.", "")
			if id != "" || target != nil || err == nil || Failure(err).Code != tc.code {
				t.Fatalf("proposal = %q %+v %v, want %s", id, target, err, tc.code)
			}
			if tc.code == "computer_not_found" {
				linked := Failure(err).Computers
				if len(linked) != 2 || linked[1].Name != "Target" {
					t.Fatalf("proposal resolution choices = %+v", linked)
				}
			}
		})
	}
}

func TestMoveStatusPreservesCurrentAttemptTransferProgress(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		checkpoint int64
		wantDone   int64
		wantTotal  int64
	}{
		{"Should preserve the current attempt's byte counts", 2, 128, 512},
		{"Should discard byte counts from an older attempt", 1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source := remoteTestRow(store.MoveExporting)
			source.Attempt = 2
			target := source
			target.Role, target.Phase, target.PrepareStep = store.MoveRoleTarget, store.MovePreparing, "restoring"
			bridge := &testBridge{dispatch: func(computer remoteproto.ComputerID, _ *http.Request) (any, int) {
				if computer == "cmp_A" {
					return journalView(&source), http.StatusOK
				}
				return journalView(&target), http.StatusOK
			}}
			c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
			route := store.SessionMoveRoute{
				MoveID:           source.MoveID,
				Protocol:         source.Protocol,
				Phase:            store.MovePreparing,
				Attempt:          2,
				SourceComputerID: source.SourceComputerID,
				TargetComputerID: source.TargetComputerID,
			}
			point := checkpoint{}
			point.Facts.Progress = contract.ComputerMoveProgress{MoveID: source.MoveID, Phase: store.MovePreparing,
				Attempt: tc.checkpoint, PrepareStep: "importing", BytesDone: 128, BytesTotal: 512}
			if err := encodeCheckpoint(&route, &point); err != nil {
				t.Fatal(err)
			}
			if err := db.InsertSessionMoveRoute(t.Context(), route); err != nil {
				t.Fatal(err)
			}
			status, err := c.Status(t.Context(), route.MoveID, false)
			want := contract.ComputerMoveProgress{MoveID: source.MoveID, Phase: store.MovePreparing, Attempt: 2,
				PrepareStep: "restoring", BytesDone: tc.wantDone, BytesTotal: tc.wantTotal}
			if err != nil || status.Progress != want || status.Phase != want.Phase {
				t.Fatalf("status = %+v, %v, want progress %+v", status, err, want)
			}
		})
	}
}

func TestMoveStartRejectsReusedWriterPID(t *testing.T) {
	t.Parallel()
	writer := session.MoveWriter{ID: "42", Kind: "process", PID: 42, StartedAt: time.Now()}
	bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/identity"):
			return contract.RuntimeIdentityPayload{
				Capabilities: []string{remoteproto.SessionMoveProtocol},
			}, http.StatusOK
		case strings.HasSuffix(req.URL.Path, "/inspect"):
			return Inspection{
				Writers: []session.MoveWriter{writer},
			}, http.StatusOK
		case strings.HasSuffix(req.URL.Path, "/check-target"):
			return session.MoveTargetInspection{Target: session.MoveTarget{
				MoveComputer: session.MoveComputer{ComputerID: "cmp_B"}, ProfileID: "profile_reviewed",
			}}, http.StatusOK
		default:
			t.Errorf("unexpected peer operation: %s", req.URL.Path)
			return ErrorResponse{Code: "move_conflict"}, http.StatusConflict
		}
	}}
	c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
	input := contract.StartComputerMoveRequest{
		Source:         contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
		Target:         contract.ComputerMoveTargetInput{Computer: "cmp_B"},
		IdempotencyKey: "writer-approval",
	}
	review, err := c.Preflight(t.Context(), input)
	if err != nil || !review.Eligible || len(review.Writers) != 1 {
		t.Fatalf("preflight = %+v, %v", review, err)
	}
	input.ConfirmedWriters = []string{review.Writers[0].ID}
	writer.StartedAt = writer.StartedAt.Add(time.Second)
	_, err = c.Start(t.Context(), input)
	failure := Failure(err)
	if failure.Code != "move_writers_changed" || len(failure.Writers) != 1 ||
		failure.Writers[0].ID == review.Writers[0].ID {
		t.Fatalf("start after PID reuse = %+v", failure)
	}
	if _, found, err := db.SessionMoveRouteByKey(t.Context(), input.IdempotencyKey); err != nil || found {
		t.Fatalf("route after refused approval = %t, %v", found, err)
	}
}

func TestMoveStartDoesNotBlockUnrelatedCommands(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
		if strings.HasSuffix(req.URL.Path, "/identity") {
			return contract.RuntimeIdentityPayload{
				Capabilities: []string{remoteproto.SessionMoveProtocol},
			}, http.StatusOK
		}
		var input InspectRequest
		if err := json.UnmarshalRead(req.Body, &input); err != nil {
			t.Errorf("decode inspect request: %v", err)
			return ErrorResponse{Code: "invalid_request"}, http.StatusBadRequest
		}
		if input.SessionID == "slow" {
			close(entered)
			select {
			case <-release:
			case <-req.Context().Done():
			}
		}
		return ErrorResponse{Code: "move_not_eligible"}, http.StatusConflict
	}}
	c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
	c.timeout = 10 * time.Second
	input := contract.StartComputerMoveRequest{
		Source:         contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "slow"},
		Target:         contract.ComputerMoveTargetInput{Computer: "cmp_B"},
		IdempotencyKey: "slow",
	}
	done := make(chan error, 1)
	go func(request contract.StartComputerMoveRequest) {
		_, err := c.Start(t.Context(), request)
		done <- err
	}(input)
	t.Cleanup(func() {
		unblock()
		<-done
	})
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first start did not enter the peer call")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	independent := make(chan error, 1)
	go func(request contract.StartComputerMoveRequest) {
		_, err := c.Start(ctx, request)
		independent <- err
	}(contract.StartComputerMoveRequest{Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "other"},
		Target: input.Target, IdempotencyKey: "other"})
	select {
	case err := <-independent:
		if Failure(err).Code != "move_not_eligible" {
			t.Fatalf("unrelated start = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("unrelated start blocked on the slow peer")
	}
	route, err := c.adopt(ctx, new(journalView(new(remoteTestRow(store.MoveCommitted)))), false)
	if err != nil || route.MoveID != testMoveID {
		t.Fatalf("unrelated adoption = %+v, %v", route, err)
	}
}

func TestMoveAdoptionHonorsCancellation(t *testing.T) {
	t.Parallel()
	c, db := moveCoordinatorFixture(t, linkedFixtureIdentity(), nil)
	unlock, err := c.lockCommand(t.Context(), moveCommandKey{id: testMoveID})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.adopt(
		ctx,
		new(journalView(new(remoteTestRow(store.MoveCommitted)))),
		false,
	); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("canceled adoption = %v", err)
	}
	if _, found, err := db.SessionMoveRoute(t.Context(), testMoveID); err != nil || found {
		t.Fatalf("route after canceled adoption = %t, %v", found, err)
	}
}

type sourceProjectFixture struct {
	session.MoveWorktrees
	origin string
}

func (f sourceProjectFixture) ProjectOrigin(context.Context, string) (string, error) {
	if f.origin == "" {
		return "", worktree.ErrMoveNoOrigin
	}
	return f.origin, new(worktree.Service).ValidateMoveOrigin(f.origin)
}

func TestAddComputerProject(t *testing.T) {
	t.Parallel()
	const public = "https://example.test/org/repo.git"
	const private = "https://fixture-user:fixture-token@example.test/org/repo.git"
	for _, tc := range []struct {
		name, origin, code string
		older              bool
	}{
		{"Should send only the public origin on the free plan [UT-043]", private, "", false},
		{"Should preserve an unknown result on an older target [UT-038]", public, "", true},
		{"Should reject unsupported transports without any request [UT-043]",
			"file:///org/repo.git", "move_origin_transport_unsupported", false},
		{"Should refuse a project without origin before any request [UT-038]", "", "project_no_origin", false},
		{"Should remove credentials from the Git diagnostic [UT-043]", private, projectCloneFailed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			identity := linkedFixtureIdentity()
			identity.Plan = "free"
			bridge := &testBridge{}
			c, _ := coordinatorWithProjects(t, identity, bridge, sourceProjectFixture{origin: tc.origin})
			var logs strings.Builder
			c.logger = slog.New(slog.NewTextHandler(&logs, nil))
			target := computers.View{
				Computer: store.Computer{ID: "cmp_B", AccountID: identity.AccountID, Name: "Target", Weight: 25},
			}
			bridge.dispatch = func(id remoteproto.ComputerID, req *http.Request) (any, int) {
				if req.URL.Path == "/api/status/identity" {
					caps := []string{remoteproto.SessionMoveProtocol}
					if !tc.older {
						caps = append(caps, contract.CapabilityProjectAdd)
					}
					return contract.RuntimeIdentityPayload{Capabilities: caps}, 200
				}
				var in AddProjectRequest
				if err := json.UnmarshalRead(req.Body, &in); err != nil || id != target.ID || in.OriginURL != public ||
					in.RepositoryKey != "example.test/org/repo" || in.ReportCreated == tc.older ||
					req.URL.Path != PeerPath+"/add-project" {
					t.Fatalf("invalid project request: %+v, %v", in, err)
				}
				if tc.code != "" {
					return ErrorResponse{
						Code: tc.code, Error: "Git failed for " + private + " and https://fixture-token@example.test",
					}, 502
				}
				reply := contract.ComputerMoveProject{WorkspaceID: "remote", Path: "/code/repo"}
				if tc.older {
					return reply, 200
				}
				reply.Created = new(false)
				return reply, 200
			}
			got, _, err := c.AddComputerProject(t.Context(), &target, "repo", "/local")
			if tc.code != "" {
				if err == nil || Failure(err).Code != tc.code ||
					strings.Contains(err.Error()+logs.String(), "fixture-") {
					t.Fatalf("unexpected project error or log: %v, %q", err, logs.String())
				}
				if tc.code == projectCloneFailed && !strings.Contains(err.Error(), "Git failed for "+public) {
					t.Fatalf("missing Git diagnostic: %v", err)
				}
				if tc.code != projectCloneFailed && len(bridge.operations) != 0 {
					t.Fatalf("requests = %v", bridge.operations)
				}
				return
			}
			if err != nil || got.WorkspaceID != "remote" || got.Path != "/code/repo" || got.Preference != 25 ||
				(got.Created == nil) != tc.older || got.Created != nil && *got.Created || got.Missing != nil {
				t.Fatalf("project = %+v, %v", got, err)
			}
		})
	}
}
