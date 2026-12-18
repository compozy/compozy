// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	moveFixtureHold           = "Wait at the turn barrier."
	moveFixturePropose        = "Propose moving this session."
	moveFixtureProposeNamed   = "Propose moving to the build computer."
	moveFixtureProposeUnknown = "Propose moving to an unknown computer."
	moveFixtureNamedComputer  = "Review build computer"
	moveFixtureProposeHold    = "Propose a move and wait at the barrier."
	moveFixtureContinuation   = "Continue with the plan from the proposal card."
	moveFixtureKeepSource     = "Stay on the source."
)

type moveACPFixture struct {
	configure func(string)
	entered   <-chan func()
}

func newMoveACPFixture(t *testing.T) moveACPFixture {
	t.Helper()
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan func(), 8)
	barrier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		done := make(chan struct{})
		select {
		case entered <- sync.OnceFunc(func() { close(done) }):
		case <-r.Context().Done():
			return
		}
		select {
		case <-done:
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		case <-t.Context().Done():
		}
	}))
	t.Cleanup(barrier.Close)
	propose := toolspkg.ToolIDSessionComputerMovePropose.String()
	hold := acpmock.Step{Kind: acpmock.StepKindCommand, Command: curl, ExpectExitCode: new(0),
		Args: []string{"--fail", "--silent", "--noproxy", "*", "--max-time", "60", barrier.URL}}
	proposal := acpmock.Step{
		Kind:       acpmock.StepKindNativeToolCall,
		ToolID:     propose,
		ToolCallID: "fixture-move-proposal",
		RawInput: []byte(
			`{"continuation_prompt":"` + moveFixtureContinuation + `","reason":"The devbox can finish this task."}`,
		),
	}
	namedProposal := proposal
	namedProposal.ToolCallID = "fixture-named-move-proposal"
	namedProposal.RawInput = []byte(
		`{"computer":"` + moveFixtureNamedComputer + `","continuation_prompt":"` + moveFixtureContinuation + `"}`,
	)
	unknownProposal := proposal
	unknownProposal.ToolCallID = "fixture-unknown-move-proposal"
	unknownProposal.RawInput = []byte(`{"computer":"Unknown proposal computer"}`)
	heldProposal := proposal
	heldProposal.ToolCallID = "fixture-held-move-proposal"
	fixture := acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{{
		Name: computerFixtureAgent, Provider: acpmock.ProviderName, Permissions: "approve-all",
		Tools: []string{propose},
		Turns: []acpmock.TurnFixture{
			{Name: "hold", Match: acpmock.TurnMatch{UserText: moveFixtureHold}, Steps: []acpmock.Step{
				{Kind: acpmock.StepKindAssistant, Text: "Waiting at the barrier."}, hold,
				{Kind: acpmock.StepKindAssistant, Text: "Barrier released."},
			}},
			{Name: "propose", Match: acpmock.TurnMatch{UserText: moveFixturePropose}, Steps: []acpmock.Step{proposal}},
			{
				Name:  "propose-named",
				Match: acpmock.TurnMatch{UserText: moveFixtureProposeNamed},
				Steps: []acpmock.Step{namedProposal},
			},
			{
				Name:  "propose-unknown",
				Match: acpmock.TurnMatch{UserText: moveFixtureProposeUnknown},
				Steps: []acpmock.Step{unknownProposal},
			},
			{
				Name:  "propose-and-hold",
				Match: acpmock.TurnMatch{UserText: moveFixtureProposeHold},
				Steps: []acpmock.Step{heldProposal, hold},
			},
			{Name: "continue-local", Match: acpmock.TurnMatch{UserTextContains: moveFixtureKeepSource},
				Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Continuing on the source."}}},
		},
	}}}
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "move-acp.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return moveACPFixture{entered: entered, configure: func(home string) {
		registerComputerACP(
			t,
			home,
			acpmock.RegisterOptions{
				FixturePath:  path,
				AgentName:    computerFixtureAgent,
				ProviderName: acpmock.ProviderName,
			},
		)
	}}
}

func moveFixtureSubmitPrompt(t *testing.T, lab moveDaemonLab, id, message string) *http.Response {
	t.Helper()
	input := fixturePrompt(message)
	if message == moveFixtureKeepSource {
		input.Mode = contract.PromptModeQueue
	}
	input.MessageID, input.IdempotencyKey = "m_"+ulid.Make().String(), "k_"+ulid.Make().String()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/workspaces/" + lab.sourceWorkspace + "/sessions/" + id + "/prompt?format=raw"
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"http://localhost"+path,
		bytes.NewReader(data),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := lab.source.udsClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func holdMoveFixtureTurn(t *testing.T, lab moveDaemonLab, fixture moveACPFixture, id string) func() {
	t.Helper()
	response := moveFixtureSubmitPrompt(t, lab, id, moveFixtureHold)
	if response.StatusCode != http.StatusOK {
		details, _ := io.ReadAll(response.Body)
		t.Fatalf("start held turn: %d %s", response.StatusCode, details)
	}
	release := waitMoveFixture(t, fixture.entered, "active turn at the ACP barrier")
	t.Cleanup(release)
	return release
}

func submitMoveFixtureProposal(t *testing.T, lab moveDaemonLab, id string) contract.ComputerMoveRequestPayload {
	t.Helper()
	result := moveFixtureProposalOutput(t, lab, id, moveFixturePropose)
	if result.State != "output-available" || !bytes.Contains(result.Output, []byte("End your turn now.")) {
		t.Fatalf("agent did not receive the move proposal instruction: %s %s", result.State, result.Output)
	}
	return readMoveFixtureProposal(t, lab, id)
}

func moveFixtureProposalOutput(t *testing.T, lab moveDaemonLab, id, prompt string) transcript.UIMessagePart {
	t.Helper()
	response := moveFixtureSubmitPrompt(t, lab, id, prompt)
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("%q: HTTP %d %s %v", prompt, response.StatusCode, raw, err)
	}
	// The raw prompt stream omits the ACP tool result body. The transcript keeps the canonical result.
	reply := lab.source.uds(t, http.MethodGet, moveFixtureTranscriptPath(lab.sourceWorkspace, id), nil)
	reply.expect(t, http.StatusOK, "entries")
	page := authJSON[contract.SessionTranscriptResponse](t, reply)
	for _, entry := range page.Entries {
		for _, part := range entry.Message.Parts {
			if part.Title == toolspkg.ToolIDSessionComputerMovePropose.String() && len(part.Output) != 0 {
				return part
			}
		}
	}
	t.Fatalf("%q: transcript has no move proposal tool result", prompt)
	return transcript.UIMessagePart{}
}

func readMoveFixtureProposal(t *testing.T, lab moveDaemonLab, id string) contract.ComputerMoveRequestPayload {
	t.Helper()
	reply := lab.source.uds(t, http.MethodGet, controllerSessions+"/"+id, nil)
	reply.expect(t, http.StatusOK, "computer_move_request")
	card := authJSON[contract.SessionResponse](t, reply).Session.ComputerMoveRequest
	if card == nil || card.Status != "pending" || card.ContinuationPrompt != moveFixtureContinuation {
		t.Fatalf("agent proposal = %+v", card)
	}
	return *card
}

func waitMoveFixtureTranscript(t *testing.T, daemon daemonAccountFixture, workspaceID, id, text string) {
	t.Helper()
	testutil.Eventually(t, "transcript contains "+text, 15*time.Second, func() bool {
		reply := daemon.uds(t, http.MethodGet, moveFixtureTranscriptPath(workspaceID, id), nil)
		return reply.StatusCode == http.StatusOK && bytes.Contains(reply.body, []byte(text))
	})
}

func TestDaemonSessionMovePending(t *testing.T) {
	t.Parallel()
	// IT-004. A live turn keeps the source writable until A atomically closes the gate.
	t.Run("Should cancel by input or move after the turn drains", func(t *testing.T) {
		fixture := newMoveACPFixture(t)
		lab := newMoveDaemonLab(t, t.TempDir(), nil, moveLabOptions{sourceACP: fixture.configure})
		for _, cancelByInput := range []bool{true, false} {
			id := lab.session(t, "Pending move")
			release := holdMoveFixtureTurn(t, lab, fixture, id)
			move := startMoveFixtureWithReviewedWriters(t, lab.source, lab.request(id, id))
			if move.Phase != "pending" {
				t.Fatalf("start phase = %q", move.Phase)
			}
			if cancelByInput {
				response := moveFixtureSubmitPrompt(t, lab, id, moveFixtureKeepSource)
				if response.StatusCode != http.StatusAccepted {
					t.Fatalf("queue human prompt: HTTP %d", response.StatusCode)
				}
				status := lab.wait(t, move.MoveID, "aborted")
				if status.Error == nil || status.Error.Code != "move_cancelled_by_input" {
					t.Fatalf("cancelled move = %+v", status)
				}
				release()
				waitMoveFixtureTranscript(t, lab.source, lab.sourceWorkspace, id, "Continuing on the source.")
				continue
			}
			release()
			lab.wait(t, move.MoveID, "moved")
		}
	})

	// IT-014. The controller is absent when A admits the input and signs the abort.
	t.Run("Should cancel on the remote source while the controller is offline", func(t *testing.T) {
		fixture := newMoveACPFixture(t)
		root := t.TempDir()
		lab := newMoveDaemonLab(t, root, nil, moveLabOptions{sourceACP: fixture.configure, remoteController: true})
		home := filepath.Join(root, "controller")
		controller, keys := lab.controller(t, home, "")
		id := lab.session(t, "Offline controller")
		release := holdMoveFixtureTurn(t, lab, fixture, id)
		input := lab.request(id, id)
		input.Source.Computer = string(lab.sourceID)
		move := startMoveFixtureWithReviewedWriters(t, controller, input)
		waitMovePeerPhase(t, controller, lab.sourceID, move.MoveID, "pending")
		controller.stop()

		response := moveFixtureSubmitPrompt(t, lab, id, moveFixtureKeepSource)
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("queue human prompt: HTTP %d", response.StatusCode)
		}
		release()
		waitMoveFixtureTranscript(t, lab.source, lab.sourceWorkspace, id, "Continuing on the source.")
		reconnected, _ := bootMoveComputer(
			t,
			lab.cloud,
			home,
			daemonAccountBoot{keyring: keys, direct: true},
		)
		waitComputerRoute(t, reconnected, lab.sourceID, "direct")
		moveStatus := waitMoveControllerPhase(t, reconnected, move.MoveID, "aborted")
		if moveStatus.Error == nil || moveStatus.Error.Code != "move_cancelled_by_input" {
			t.Fatalf("reconnected controller read %+v", moveStatus)
		}
	})
}

// IT-009. The proposal is made through the real hosted MCP transport of the provider.
func TestDaemonSessionMoveAgentProposal(t *testing.T) {
	t.Parallel()
	t.Run("Should accept named and omitted suggestions and reject an unknown computer", func(t *testing.T) {
		fixture := newMoveACPFixture(t)
		lab := newMoveDaemonLab(t, t.TempDir(), nil, moveLabOptions{sourceACP: fixture.configure})
		lab.source.uds(t, http.MethodPatch, "/api/computers/"+string(lab.targetID), contract.PatchComputerRequest{
			Name: new(moveFixtureNamedComputer),
		}).expect(t, http.StatusOK, moveFixtureNamedComputer)
		for _, prompt := range []string{moveFixtureProposeNamed, moveFixtureProposeUnknown, moveFixturePropose} {
			id := lab.session(t, prompt)
			result := moveFixtureProposalOutput(t, lab, id, prompt)
			if prompt == moveFixtureProposeUnknown {
				if result.State != "output-error" || (!bytes.Contains(result.Output, []byte("computer_not_found")) &&
					!bytes.Contains(result.Output, []byte("This computer doesn't exist."))) {
					t.Fatalf("unknown computer result = %s %s", result.State, result.Output)
				}
				reply := lab.source.uds(t, http.MethodGet, controllerSessions+"/"+id, nil)
				reply.expect(t, http.StatusOK, id)
				if card := authJSON[contract.SessionResponse](t, reply).Session.ComputerMoveRequest; card != nil {
					t.Fatalf("unknown computer created a card: %+v", card)
				}
				continue
			}
			if result.State != "output-available" || !bytes.Contains(result.Output, []byte("End your turn now.")) {
				t.Fatalf("agent did not receive the move proposal instruction: %s %s", result.State, result.Output)
			}
			card := readMoveFixtureProposal(t, lab, id)
			if prompt == moveFixtureProposeNamed {
				if card.Computer == nil || card.Computer.ID != string(lab.targetID) {
					t.Fatalf("named suggestion = %+v", card.Computer)
				}
			} else if card.Computer != nil {
				t.Fatalf("omitted suggestion = %+v", card.Computer)
			}
		}
	})

	t.Run("Should start on confirmation with the agent's continuation prompt", func(t *testing.T) {
		fixture := newMoveACPFixture(t)
		lab := newMoveDaemonLab(t, t.TempDir(), nil, moveLabOptions{sourceACP: fixture.configure})
		id := lab.session(t, "Agent proposal")
		card := submitMoveFixtureProposal(t, lab, id)
		request := lab.request(id, "confirm-proposal")
		request.RequestID = card.RequestID
		accepted := startFixtureMove(t, lab.source, request)
		moved := lab.wait(t, accepted.MoveID, "moved")
		waitMoveFixtureTranscript(t, lab.target, lab.targetWorkspace, moved.Target.SessionID, moveFixtureContinuation)
		waitMoveFixtureTranscript(t, lab.source, lab.sourceWorkspace, id, "Moved to")
	})
}

// IT-016. A remote operator can reconfirm revisions and dismiss proposals via each controller surface.
func TestDaemonSessionMoveReconfirmAndDismiss(t *testing.T) {
	t.Parallel()
	t.Run("Should re-ask for remote writers and relay card dismissal", func(t *testing.T) {
		fixture := newMoveACPFixture(t)
		root := t.TempDir()
		terminalServices := make(chan terminal.Manager, 2)
		lab := newMoveDaemonLab(t, root, nil, moveLabOptions{
			remoteController: true,
			sourceACP:        fixture.configure,
			daemonOptions: []daemon.Option{
				daemon.WithMoveFixtureRuntime(moveFixtureForge{}, func(manager terminal.Manager) {
					terminalServices <- manager
				}),
			},
		})
		<-terminalServices
		terminals := <-terminalServices
		controller, _ := lab.controller(t, filepath.Join(root, "controller"), "")
		for _, surface := range []string{"HTTP", "CLI", "native"} {
			t.Run(surface, func(t *testing.T) {
				owner := lab.createSession(t, "Writer reconfirmation", nil)
				release := holdMoveFixtureTurn(t, lab, fixture, owner.ID)
				input := lab.request(owner.ID, owner.ID)
				input.Source.Computer = string(lab.sourceID)
				move := startMoveFixtureWithReviewedWriters(t, controller, input)
				if move.Phase != "pending" {
					t.Fatalf("admission = %+v", move)
				}
				startMoveFixtureWriter(t, terminals, owner)
				release()
				view := waitFixtureWriterRevision(t, controller, move.MoveID, 2)
				reply := lab.source.uds(t, http.MethodGet, controllerSessions+"/"+owner.ID, nil)
				reply.expect(t, http.StatusOK, "writers_changed")
				ownerMove := authJSON[contract.SessionResponse](t, reply).Session.ComputerMove
				if ownerMove == nil || ownerMove.Writers == nil || len(ownerMove.Writers.Current) != 1 ||
					ownerMove.Writers.Current[0].ID != view.Writers.Current[0].ID {
					t.Fatalf("source session review = %+v, controller review = %+v", ownerMove, view.Writers)
				}
				if surface == "HTTP" {
					startMoveFixtureWriter(t, terminals, owner)
					reply := controller.request(t, http.MethodPost, move.StatusURL+"/confirm", writerConfirmation(view))
					reply.expect(t, http.StatusConflict, "move_writers_changed")
					failure := authJSON[sessionmove.ErrorResponse](t, reply)
					if failure.WritersRevision != 3 {
						t.Fatalf("stale revision response = %+v", failure)
					}
					view = waitFixtureWriterRevision(t, controller, move.MoveID, 3)
				}
				var accepted contract.ComputerMoveStatusResponse
				switch surface {
				case "HTTP":
					reply := controller.request(t, http.MethodPost, move.StatusURL+"/confirm", writerConfirmation(view))
					reply.expect(t, http.StatusOK, move.MoveID)
					accepted = authJSON[contract.ComputerMoveStatusResponse](t, reply)
				case "CLI":
					readMoveCLI(t, controller.home, &accepted, "confirm", move.MoveID, "--yes")
				case "native":
					input := struct {
						MoveID string `json:"move_id"`
						contract.ConfirmComputerMoveRequest
					}{MoveID: move.MoveID, ConfirmComputerMoveRequest: writerConfirmation(view)}
					raw := invokeMoveTool(t, controller, "session_computer_move_confirm", "", "", input)
					if err := json.Unmarshal(raw, &accepted); err != nil {
						t.Fatal(err)
					}
				}
				if accepted.MoveID != move.MoveID || accepted.Phase != "freezing" ||
					accepted.Source.ComputerID != string(lab.sourceID) {
					t.Fatalf("%s reconfirmed = %+v", surface, accepted)
				}
				waitMoveControllerPhase(t, controller, move.MoveID, "moved")
			})
		}

		id := lab.session(t, "Dismiss remotely")
		card := submitMoveFixtureProposal(t, lab, id)
		var dismissed contract.DismissComputerMoveResponse
		readMoveCLI(t, controller.home, &dismissed, "dismiss", card.RequestID)
		if dismissed.Status != "dismissed" {
			t.Fatalf("dismiss response = %+v", dismissed)
		}
		waitMoveFixtureTranscript(t, lab.source, lab.sourceWorkspace, id, "Dismissed")

		id = lab.session(t, "Dismiss through native tool")
		card = submitMoveFixtureProposal(t, lab, id)
		raw := invokeMoveTool(
			t,
			controller,
			"session_computer_move_cancel",
			"",
			"",
			map[string]string{"request_id": card.RequestID},
		)
		if !bytes.Contains(raw, []byte(`"dismissed"`)) {
			t.Fatalf("cancel proposal tool result = %s", raw)
		}
		id = lab.session(t, "Cancel confirmed remote proposal")
		response := moveFixtureSubmitPrompt(t, lab, id, moveFixtureProposeHold)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("start proposal and held turn: HTTP %d", response.StatusCode)
		}
		release := waitMoveFixture(t, fixture.entered, "held turn after the agent's proposal")
		t.Cleanup(release)
		card = readMoveFixtureProposal(t, lab, id)
		input := lab.request(id, card.RequestID)
		input.Source.Computer, input.RequestID = string(lab.sourceID), card.RequestID
		move := startMoveFixtureWithReviewedWriters(t, controller, input)
		reply := controller.uds(t, http.MethodPost, fixtureMovePath+"/requests/"+card.RequestID+"/dismiss",
			contract.DismissComputerMoveRequest{Computer: string(lab.sourceID), SessionID: id})
		reply.expect(t, http.StatusConflict, `"status":"confirmed"`)
		controller.uds(t, http.MethodPost, move.StatusURL+"/cancel", nil).expect(t, http.StatusOK, "aborted")
		release()
		waitMoveFixtureTranscript(t, lab.source, lab.sourceWorkspace, id, "Dismissed")
	})
}

func startMoveFixtureWithReviewedWriters(
	t *testing.T,
	host daemonAccountFixture,
	input contract.StartComputerMoveRequest,
) contract.StartComputerMoveResponse {
	t.Helper()
	reply := host.uds(t, http.MethodPost, fixtureMovePath+"/preflight", input)
	reply.expect(t, http.StatusOK, `"eligible":true`)
	for _, writer := range authJSON[contract.ComputerMovePreflightResponse](t, reply).Writers {
		input.ConfirmedWriters = append(input.ConfirmedWriters, writer.ID)
	}
	return startFixtureMove(t, host, input)
}

func writerConfirmation(view contract.ComputerMoveStatusResponse) contract.ConfirmComputerMoveRequest {
	input := contract.ConfirmComputerMoveRequest{WritersRevision: view.Writers.Revision, ConfirmedWriters: []string{}}
	for _, writer := range view.Writers.Current {
		input.ConfirmedWriters = append(input.ConfirmedWriters, writer.ID)
	}
	return input
}

func waitFixtureWriterRevision(
	t *testing.T,
	controller daemonAccountFixture,
	id string,
	revision int64,
) contract.ComputerMoveStatusResponse {
	t.Helper()
	var status contract.ComputerMoveStatusResponse
	testutil.Eventually(t, "updated writer confirmation", 15*time.Second, func() bool {
		reply := controller.uds(t, http.MethodGet, fixtureMovePath+"/"+id, nil)
		reply.expect(t, http.StatusOK, id)
		status = authJSON[contract.ComputerMoveStatusResponse](t, reply)
		return status.PendingReason == "writers_changed" && status.Writers != nil && status.Writers.Revision == revision
	})
	if len(status.Writers.Current) == 0 || status.Error != nil || len(status.Stopped) != 0 {
		t.Fatalf("writer re-ask did not leave the writers running: %+v", status)
	}
	return status
}
