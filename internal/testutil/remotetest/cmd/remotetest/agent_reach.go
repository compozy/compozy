//go:build integration

package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	agentReach        = "agent-reach"
	reachSessionTitle = "Plan the release"
	reachHostTitle    = "Check the protected notes"
	reachPrompt       = "request permission"
	// The map shows a message for one minute. A lab has no way to know when the test opens the map,
	// so the message is ahead of the clock and stays new for the whole test.
	reachMessageAhead = 30 * time.Minute
)

// The agent asks for one permission. The answer goes back to the turn, which then ends.
const reachFixture = `{
  "version":2,
  "agents":[{"name":"ssh-fixture-agent","provider":"acpmock","permissions":"approve-reads",
  "turns":[{"name":"permission","match":{"user_text":"request permission"},"steps":[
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
	configureLocalAgent(f, controller, mock)
	startDaemon(f, controller, cloudURL)
	controller.DeviceID = signIn(f, controller)
	cliJSON[contract.OnboardingStatusResponse](f, controller, cloudURL, "onboarding", "complete")
	controllerLink := cliJSON[contract.RemoteLinkResponse](f, controller, cloudURL, "remote", "link")
	awaitDirectLease(f, controller)
	cliJSON[contract.Computer](f, controller, cloudURL, "computer", "add", "account", string(hostLink.ComputerID))
	awaitComputerConnected(f, controller, hostLink.ComputerID)

	sender := createReachSession(f, controller, cloudURL, reachSessionTitle)
	receiver := createReachSession(f, host, cloudURL, reachHostTitle)
	seedReachMessage(f, host, &receiver, &sender, controllerLink)
	startPermissionTurn(f, host, &receiver)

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

// seedReachMessage records the delivery of one message from another computer, as the daemon of the
// receiver does.
func seedReachMessage(
	f *fixture, host daemonInstance, receiver, sender *contract.SessionPayload, from contract.RemoteLinkResponse,
) {
	f.Helper()
	paths, err := config.ResolveHomePathsFrom(host.Home)
	if err != nil {
		f.Fatal(err)
	}
	db, err := store.OpenSQLiteDatabase(f.Context(), paths.DatabaseFile, nil)
	if err != nil {
		f.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			f.Error(err)
		}
	}()
	computerID := string(from.ComputerID)
	if _, err := db.ExecContext(f.Context(), `INSERT INTO session_message_receipts
		(item_id, kind, created_at, receiver_session_id, receiver_workspace_id, sender_kind, sender_key,
		 sender_computer_id, sender_computer_name, sender_session_id, sender_workspace_id, sender_title,
		 sender_agent_name)
		VALUES ('msg_agent_reach_e2e', 'message', ?, ?, ?, 'computer', ?, ?, ?, ?, ?, ?, ?)`,
		store.FormatTimestamp(time.Now().Add(reachMessageAhead)), receiver.ID, receiver.WorkspaceID,
		"cmp:"+computerID+"/"+sender.ID, computerID, from.Name, sender.ID, sender.WorkspaceID,
		reachSessionTitle, remotetest.SSHAgent); err != nil {
		f.Fatal(err)
	}
}

// startPermissionTurn returns when the session waits for the answer of its owner. The response of
// the prompt ends with the turn, so the request stays open for the life of the lab.
func startPermissionTurn(f *fixture, host daemonInstance, session *contract.SessionPayload) {
	f.Helper()
	path := "/api/workspaces/" + session.WorkspaceID + "/sessions/" + session.ID
	body, err := json.Marshal(contract.SendPromptRequest{Message: reachPrompt})
	if err != nil {
		f.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.Context())
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, "http://localhost"+path+"/prompt", strings.NewReader(string(body)))
	if err != nil {
		cancel()
		f.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", host.Socket)
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := transport.RoundTrip(req)
		if err == nil {
			// The turn is over at the end of the body. The test reads the session, not this stream.
			_, err = io.Copy(io.Discard, resp.Body)
			err = errors.Join(err, resp.Body.Close())
			f.Logf("permission turn: HTTP %d", resp.StatusCode)
		}
		if err != nil && ctx.Err() == nil {
			f.Logf("permission turn: %v", err)
		}
	}()
	f.Cleanup(func() {
		cancel()
		<-done
		transport.CloseIdleConnections()
	})

	client := httpClientFor(host)
	defer client.CloseIdleConnections()
	remotetest.Await(f, "permission request of the host session", 30*time.Second, func(ctx context.Context) bool {
		var view contract.SessionResponse
		return requestJSON(ctx, client, http.MethodGet, path, nil, &view) == nil &&
			len(view.Session.PendingInteractions) == 1
	})
}
