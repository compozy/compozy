//go:build integration

package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	"github.com/compozy/compozy/internal/tools"
)

const (
	agentReach        = "agent-reach"
	reachSessionTitle = "Plan the release"
	reachHostTitle    = "Check the protected notes"
	reachPrompt       = "request permission"
	reachChildTitle   = "Review the release plan"
)

const reachSenderFixture = `{
  "version":2,
  "agents":[{"name":"ssh-fixture-agent","provider":"acpmock","permissions":"approve-all",
  "turns":[{"name":"forward","match":{"user_text":"plan release"},"steps":[
    {"kind":"assistant","text":"Planning the release."},
    {"kind":"driver_control","driver_control":{"action":"block_until_cancel"}}]}]}]
}`

// The agent asks for one permission. The answer goes back to the turn, which then ends.
const reachFixture = `{
  "version":2,
  "agents":[{"name":"ssh-fixture-agent","provider":"acpmock","permissions":"approve-reads",
  "turns":[{"name":"permission","match":{"user_text_contains":"request permission"},"steps":[
    {"kind":"permission","tool_call_id":"reach-permission","title":"Modify protected file",
      "tool_kind":"edit","path":"protected.txt","status":"pending","expect_decision":"allow-once",
      "emit_decision":true},
    {"kind":"assistant","text":"protected file changed"}]}]}]
}`

// prepareAgentReach builds two linked computers of one account. The session of the host has a
// message from the session of the controller and one permission request that waits for its owner.
func prepareAgentReach(f *fixture, db *remotetest.Database) scenarioManifest {
	f.Helper()
	cloudURL := startCloudWith(f, db, "", nil, moveDirectoryHandler).Server.URL
	mock := filepath.Join(f.TempDir(), "reach.json")
	writeFile(f, mock, reachFixture)

	host := prepareDaemon(f, true)
	configureLocalAgent(f, host, mock)
	startDaemon(f, host, cloudURL)
	signIn(f, host)
	grantMovePro(f, db)
	hostLink := cliJSON[contract.RemoteLinkResponse](f, host, cloudURL, "remote", "link")
	awaitDirectLease(f, host)

	controller := prepareDaemon(f, true)
	senderMock := filepath.Join(f.TempDir(), "sender.json")
	writeFile(f, senderMock, reachSenderFixture)
	configureLocalAgent(f, controller, senderMock)
	startDaemon(f, controller, cloudURL)
	controller.DeviceID = signIn(f, controller)
	cliJSON[contract.OnboardingStatusResponse](f, controller, cloudURL, "onboarding", "complete")
	controllerLink := cliJSON[contract.RemoteLinkResponse](f, controller, cloudURL, "remote", "link")
	awaitDirectLease(f, controller)
	cliJSON[contract.Computer](f, controller, cloudURL, "computer", "add", "account", string(hostLink.ComputerID))
	awaitComputerConnected(f, controller, hostLink.ComputerID)

	sender := createReachSession(f, controller, cloudURL, reachSessionTitle)
	receiver := createReachSession(f, host, cloudURL, reachHostTitle)
	startSenderTurn(f, controller, &sender)
	sendReachWork(f, controller, host, hostLink, &sender, &receiver)

	return scenarioManifest{
		Scenario: agentReach, CloudURL: cloudURL, Controller: controller, Email: fixtureEmail,
		Computers: []computerTarget{{ID: hostLink.ComputerID, Name: hostLink.Name, Socket: host.Socket}},
		SessionID: sender.ID, SessionTitle: reachSessionTitle, WorkspaceID: sender.WorkspaceID,
		SourceComputer: controllerLink.Name, RemoteSessionID: receiver.ID, RemoteSessionTitle: reachHostTitle,
		RemoteWorkspaceID: receiver.WorkspaceID,
	}
}

func createReachSession(f *fixture, d daemonInstance, cloudURL, title string) contract.SessionPayload {
	f.Helper()
	dir := filepath.Join(d.OperatorHome, "project")
	if err := os.Mkdir(dir, 0o700); err != nil {
		f.Fatal(err)
	}
	session := cliJSON[contract.SessionPayload](f, d, cloudURL, "session", "new",
		"--cwd", dir, "--agent", remotetest.SSHAgent, "--name", title)
	if session.ID == "" {
		f.Fatal("agent reach fixture returned no session ID")
	}
	return session
}

// A message hides the family line for the same pair. Use a different session for each line.
func sendReachWork(
	f *fixture,
	controller, host daemonInstance,
	link contract.RemoteLinkResponse,
	sender, receiver *contract.SessionPayload,
) {
	f.Helper()
	client := httpClientFor(controller)
	defer client.CloseIdleConnections()
	client.Timeout = 20 * time.Second
	invoke := func(id tools.ToolID, input map[string]any, output any) {
		f.Helper()
		input["computer"] = string(link.ComputerID)
		payload, err := json.Marshal(input)
		if err != nil {
			f.Fatal(err)
		}
		var result contract.ToolInvokeResponse
		req := contract.ToolInvokeRequest{SessionID: sender.ID, Input: payload}
		if err := requestJSON(
			f.Context(),
			client,
			http.MethodPost,
			"/api/tools/"+id.String()+"/invoke",
			req,
			&result,
		); err != nil {
			f.Fatal(err)
		}
		if result.Meta == nil || result.Meta.ComputerID != link.ComputerID || result.ToolID != id {
			f.Fatalf("unexpected destination or tool for %s", id)
		}
		if err := json.Unmarshal(result.Result.Structured, output); err != nil {
			f.Fatalf("decode %s: %v", id, err)
		}
	}
	var child contract.SessionResponse
	invoke(tools.ToolIDSessionCreate, map[string]any{
		"workspace": receiver.WorkspaceID, "agent": remotetest.SSHAgent, "name": reachChildTitle,
	}, &child)
	if child.Session.ID == "" || child.Session.ID == receiver.ID {
		f.Fatal("expected a separate remote child")
	}
	var sent contract.SendPromptResultResponse
	invoke(tools.ToolIDSessionPrompt, map[string]any{
		"session_id": receiver.ID, "message": reachPrompt,
		"runtime":    contract.PromptRuntimeSelectionPayload{Provider: acpmock.ProviderName},
		"message_id": "reach-message", "idempotency_key": "reach-retry",
	}, &sent)
	if sent.Prompt.MessageID == "" {
		f.Fatal("missing remote message ID")
	}
	target := httpClientFor(host)
	defer target.CloseIdleConnections()
	path := "/api/workspaces/" + receiver.WorkspaceID + "/sessions/" + receiver.ID
	remotetest.Await(f, "permission request of the host session", 30*time.Second, func(ctx context.Context) bool {
		var view contract.SessionResponse
		return requestJSON(ctx, target, http.MethodGet, path, nil, &view) == nil &&
			len(view.Session.PendingInteractions) == 1
	})
}

// Keep the source prompt active during both tool calls.
func startSenderTurn(f *fixture, controller daemonInstance, session *contract.SessionPayload) {
	f.Helper()
	path := "/api/workspaces/" + session.WorkspaceID + "/sessions/" + session.ID
	body, err := json.Marshal(contract.SendPromptRequest{
		Message: "plan release", MessageID: "reach-plan", IdempotencyKey: "reach-plan",
		Runtime: &contract.PromptRuntimeSelectionPayload{Provider: acpmock.ProviderName},
	})
	if err != nil {
		f.Fatal(err)
	}
	req, err := http.NewRequestWithContext(
		f.Context(), http.MethodPost, "http://localhost"+path+"/prompt", strings.NewReader(string(body)))
	if err != nil {
		f.Fatal(err)
	}
	// Request the admission result. The mock keeps the turn open until daemon teardown.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := httpClientFor(controller)
	defer client.CloseIdleConnections()
	client.Timeout = 20 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		f.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		f.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		f.Fatalf("sender turn: HTTP %d: %s", resp.StatusCode, data)
	}
	remotetest.Await(f, "active sender turn", 30*time.Second, func(ctx context.Context) bool {
		var status contract.SessionStatusResponse
		return requestJSON(ctx, client, http.MethodGet, path+"/status", nil, &status) == nil && status.ActivePrompt
	})
}
