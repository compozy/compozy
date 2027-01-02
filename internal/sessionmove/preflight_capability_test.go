package sessionmove

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func tokenInspection() Inspection {
	source := session.MoveSourceInspection{
		Session: session.MoveSessionSummary{
			// "." is the portable workspace-root marker; "add-dir:repo" is the
			// portable extra-directory token defined by the move wire format.
			PermissionPolicy: store.NormalizeSessionPermissionPolicy(store.SessionPermissionPolicy{
				WorkspacePaths: []string{".", "add-dir:repo"},
			}),
		},
	}
	return Inspection{MoveSourceInspection: source}
}

func TestPreflightAddDirTokenCapabilityGate(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse an old target without token capability before check-target", func(t *testing.T) {
		t.Parallel()
		checkTargetCalled := false
		bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/identity"):
				return contract.RuntimeIdentityPayload{
					Capabilities: []string{remoteproto.SessionMoveProtocol},
				}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/inspect"):
				return tokenInspection(), http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/check-target"):
				checkTargetCalled = true
				return ErrorResponse{Code: "move_agent_missing"}, errorStatus("move_agent_missing")
			default:
				return ErrorResponse{Code: "move_target_unavailable"}, http.StatusServiceUnavailable
			}
		}}
		c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		response, err := c.Preflight(t.Context(), contract.StartComputerMoveRequest{
			Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
			Target: contract.ComputerMoveTargetInput{Computer: "cmp_B"},
		})
		if err != nil || response.Eligible || len(response.Targets) != 1 ||
			response.Targets[0].Refusal == nil ||
			response.Targets[0].Refusal.Code != "move_unsupported_version" {
			t.Fatalf("preflight = %+v, %v, want move_unsupported_version", response, err)
		}
		if checkTargetCalled {
			t.Fatal("check-target must not be called for a target that lacks the token capability")
		}
	})

	t.Run("Should proceed to check-target for a target with token capability", func(t *testing.T) {
		t.Parallel()
		bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/identity"):
				return contract.RuntimeIdentityPayload{
					Capabilities: []string{
						remoteproto.SessionMoveProtocol,
						remoteproto.SessionMoveAddDirTokensCapability,
					},
				}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/inspect"):
				return tokenInspection(), http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/check-target"):
				return ErrorResponse{Code: "move_agent_missing", Error: "refused"}, errorStatus("move_agent_missing")
			default:
				return ErrorResponse{Code: "move_target_unavailable"}, http.StatusServiceUnavailable
			}
		}}
		c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		response, err := c.Preflight(t.Context(), contract.StartComputerMoveRequest{
			Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
			Target: contract.ComputerMoveTargetInput{Computer: "cmp_B"},
		})
		if err != nil || response.Eligible || len(response.Targets) != 1 ||
			response.Targets[0].Refusal == nil ||
			response.Targets[0].Refusal.Code != "move_agent_missing" {
			t.Fatalf("preflight = %+v, %v, want to pass capability gate and reach check-target", response, err)
		}
	})
}

func TestInspectCarriesTokenCapabilityIntoAdmission(t *testing.T) {
	t.Parallel()

	request := contract.StartComputerMoveRequest{
		Source: contract.ComputerMoveSourceInput{Computer: "cmp_A", SessionID: "sess_source"},
		Target: contract.ComputerMoveTargetInput{Computer: "cmp_B"},
	}

	t.Run("Should set the admission assertion for a session_move slash two target", func(t *testing.T) {
		t.Parallel()
		bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/identity"):
				return contract.RuntimeIdentityPayload{Capabilities: []string{
					remoteproto.SessionMoveProtocol,
					remoteproto.SessionMoveAddDirTokensCapability,
				}}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/inspect"):
				return tokenInspection(), http.StatusOK
			default:
				return ErrorResponse{Code: "move_agent_missing"}, errorStatus("move_agent_missing")
			}
		}}
		c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		flight := c.inspect(t.Context(), "move_1", request)
		if !flight.addDirTokensSupported {
			t.Fatal("expected the explicit target verdict to record token support")
		}
		admission, err := makeAdmission(&flight, request)
		if err != nil {
			t.Fatalf("makeAdmission: %v", err)
		}
		if !admission.TargetAddDirTokensSupported {
			t.Fatal("admission must carry the session_move/2 capability assertion to the source")
		}
	})

	t.Run("Should leave the assertion false for a session_move slash one target", func(t *testing.T) {
		t.Parallel()
		bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/identity"):
				return contract.RuntimeIdentityPayload{
					Capabilities: []string{remoteproto.SessionMoveProtocol},
				}, http.StatusOK
			case strings.HasSuffix(req.URL.Path, "/inspect"):
				return tokenInspection(), http.StatusOK
			default:
				return ErrorResponse{Code: "move_target_unavailable"}, http.StatusServiceUnavailable
			}
		}}
		c, _ := moveCoordinatorFixture(t, linkedFixtureIdentity(), bridge)
		flight := c.inspect(t.Context(), "move_1", request)
		if flight.addDirTokensSupported {
			t.Fatal("expected an old target to record no token support")
		}
		admission, err := makeAdmission(&flight, request)
		if err != nil {
			t.Fatalf("makeAdmission: %v", err)
		}
		if admission.TargetAddDirTokensSupported {
			t.Fatal("an old target must not assert token support in the admission")
		}
	})
}

func TestMoveTargetSupportsAddDirTokens(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		capabilities []string
		want         bool
	}{
		{
			name:         "Should treat a nil in-process capability list as supported",
			capabilities: nil,
			want:         true,
		},
		{
			name:         "Should not treat session_move slash one alone as token support",
			capabilities: []string{remoteproto.SessionMoveProtocol},
			want:         false,
		},
		{
			name: "Should treat the session_move slash two capability as supported",
			capabilities: []string{
				remoteproto.SessionMoveProtocol,
				remoteproto.SessionMoveAddDirTokensCapability,
			},
			want: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := moveTargetSupportsAddDirTokens(tc.capabilities); got != tc.want {
				t.Fatalf("moveTargetSupportsAddDirTokens(%v) = %v, want %v", tc.capabilities, got, tc.want)
			}
		})
	}
}

// Root-only moves must keep the pre-feature admission wire shape: the capability
// assertion is omitted entirely so an older source (which drops the unknown field)
// and the controller compute the same request fingerprint across a lost-reply retry.
func TestMakeAdmissionOmitsTokenAssertionForRootOnlyPolicy(t *testing.T) {
	t.Parallel()

	rootSource := session.MoveSourceInspection{
		Session: session.MoveSessionSummary{
			PermissionPolicy: store.SessionPermissionPolicy{WorkspacePaths: []string{"."}},
		},
	}
	rootOnly := Inspection{MoveSourceInspection: rootSource}
	flight := &preflight{
		source:                session.MoveIdentity{MoveComputer: session.MoveComputer{Name: "src"}},
		inspection:            rootOnly,
		addDirTokensSupported: true, // target advertises /2; the policy simply has no tokens
	}
	admission, err := makeAdmission(flight, contract.StartComputerMoveRequest{})
	if err != nil {
		t.Fatalf("makeAdmission: %v", err)
	}
	if admission.TargetAddDirTokensSupported {
		t.Fatal("root-only admission must not carry the token capability assertion")
	}
	raw, err := json.Marshal(admission)
	if err != nil {
		t.Fatalf("marshal admission: %v", err)
	}
	if strings.Contains(string(raw), "target_add_dir_tokens_supported") {
		t.Fatalf("root-only admission JSON must omit the assertion, got %s", raw)
	}
}

// UT-030. Session transfers have their own version and must keep working without agent transfers.
func TestAgentMovePreflightCapability(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"", "agent_instance_move/2"} {
		t.Run("Should refuse an unsupported agent move version "+version, func(t *testing.T) {
			t.Parallel()
			bridge := &testBridge{dispatch: func(_ remoteproto.ComputerID, req *http.Request) (any, int) {
				if req.URL.Path != "/api/status/identity" {
					t.Fatal("an incompatible peer received a move request")
				}
				return contract.RuntimeIdentityPayload{Capabilities: []string{
					remoteproto.SessionMoveProtocol, remoteproto.SessionMoveAddDirTokensCapability, version,
				}}, http.StatusOK
			}}
			c := instancemove.New(t.Context(), instancemove.Options{
				Local: func() instancemove.Computer {
					return instancemove.Computer{ID: "cmp_A", AccountID: "account", Plan: "pro"}
				},
				Lookup: func(context.Context, string) (remoteproto.AccountComputer, error) {
					return remoteproto.AccountComputer{ID: "cmp_B", AccountID: "account"}, nil
				},
				Config: func() instancemove.Config { return instancemove.Config{PhaseTimeout: time.Minute} },
				Peer:   instancemove.Client{Bridge: bridge},
			})
			t.Cleanup(c.Close)
			_, err := c.Preflight(
				t.Context(),
				&instancemove.Transfer{Target: instancemove.Endpoint{ComputerID: "cmp_B"}},
			)
			if instancemove.Code(err) != "move_unsupported_version" {
				t.Fatalf("agent preflight error = %v", err)
			}
		})
	}
}
