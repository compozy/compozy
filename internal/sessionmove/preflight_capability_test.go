package sessionmove

import (
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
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

	t.Run("old target without token capability is refused before check-target", func(t *testing.T) {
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

	t.Run("target with token capability proceeds to check-target", func(t *testing.T) {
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

func TestMoveTargetSupportsAddDirTokens(t *testing.T) {
	t.Parallel()
	if !moveTargetSupportsAddDirTokens(nil) {
		t.Fatal("nil capabilities denote the in-process current build and must support tokens")
	}
	if moveTargetSupportsAddDirTokens([]string{remoteproto.SessionMoveProtocol}) {
		t.Fatal("session_move/1 alone must not imply token support")
	}
	if !moveTargetSupportsAddDirTokens([]string{
		remoteproto.SessionMoveProtocol,
		remoteproto.SessionMoveAddDirTokensCapability,
	}) {
		t.Fatal("session_move/2 capability must imply token support")
	}
}
