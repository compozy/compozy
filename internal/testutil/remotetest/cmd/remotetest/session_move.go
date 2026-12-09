//go:build integration

package main

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	sessionMove      = "session-move"
	moveSessionTitle = "Move release checklist"
	moveProjectName  = "storefront"
	moveWorktreeName = "move-e2e"
)

// The source agent answers the echo, hold, propose and spawn prompts. The target agent answers the
// arrival prompt. "hold" keeps the turn running, so a move waits for it (E2E-003). "propose" calls
// the agent's proposal tool through the hosted native tools (E2E-003). "spawn" holds the turn, then
// opens a session-owned terminal: an admitted move sees a new writer at the turn end (E2E-006).
// Move writers come from session terminals and attributed processes, not from a background child
// of a released ACP terminal (`bindSessionMoveRuntime`).
const moveFixture = `{
  "version":2,
  "agents":[{"name":"ssh-fixture-agent","provider":"acpmock","permissions":"approve-all",
  "tools":["compozy__session_computer_move_propose","compozy__terminal_exec"],
  "turns":[
    {"name":"echo","match":{"user_text":"echo"},"steps":[{"kind":"assistant","text":"echo from the source"}]},
    {"name":"hold","match":{"user_text":"hold"},"steps":[
      {"kind":"command_exec","command":"sleep","args":["8"]},
      {"kind":"assistant","text":"held turn done"}]},
    {"name":"propose","match":{"user_text":"propose"},"steps":[
      {"kind":"native_tool_call","tool_id":"compozy__session_computer_move_propose","tool_call_id":"e2e-move-proposal",
        "raw_input":{"continuation_prompt":"echo","reason":"The e2e suite runs faster there."}}]},
    {"name":"spawn","match":{"user_text":"spawn"},"steps":[
      {"kind":"command_exec","command":"sleep","args":["12"]},
      {"kind":"native_tool_call","tool_id":"compozy__terminal_exec","tool_call_id":"e2e-move-watcher",
        "raw_input":{"command":"sh","args":["-c","printf 'watcher ready\\n'; exec sleep 300"],"visible":true,"yield_ms":250}},
      {"kind":"assistant","text":"spawned a watcher"}]},
    {"name":"arrival","match":{"raw_user_text_contains":"<compozy-environment-change>"},
      "steps":[{"kind":"assistant","text":"Arrived. Continuing here."}]}
  ]}]
}`

// prepareSessionMove builds two linked Pro computers of one account with a shared loopback Git
// origin: the controller ("This computer") holds a dirty managed-worktree session, and the
// linked host has the same project. The cloud's account directory carries each computer's
// signing key, as the move contract requires (`_dx.md`).
func prepareSessionMove(f *fixture, db *remotetest.Database) scenarioManifest {
	f.Helper()
	cloudURL := startCloudWith(f, db, "", nil, moveDirectoryHandler).Server.URL
	mock := filepath.Join(f.TempDir(), "move.json")
	writeFile(f, mock, moveFixture)
	origin := startMoveOrigin(f)

	host := prepareDaemon(f, true)
	configureLocalAgent(f, host, mock)
	startDaemon(f, host, cloudURL, moveLoopbackEnv+"=1")
	signIn(f, host)
	grantMovePro(f, db)
	hostLink := cliJSON[contract.RemoteLinkResponse](f, host, cloudURL, "remote", "link")
	awaitDirectLease(f, host)

	controller := prepareDaemon(f, true)
	configureLocalAgent(f, controller, mock)
	startDaemon(f, controller, cloudURL, moveLoopbackEnv+"=1")
	result := scenarioManifest{Scenario: sessionMove, CloudURL: cloudURL, Controller: controller, Email: fixtureEmail}
	result.Controller.DeviceID = signIn(f, controller)
	cliJSON[contract.OnboardingStatusResponse](f, controller, cloudURL, "onboarding", "complete")
	controllerLink := cliJSON[contract.RemoteLinkResponse](f, controller, cloudURL, "remote", "link")
	awaitDirectLease(f, controller)
	cliJSON[contract.Computer](f, controller, cloudURL, "computer", "add", "account", string(hostLink.ComputerID))
	awaitComputerConnected(f, controller, hostLink.ComputerID)

	targetProject := cloneMoveProject(f, origin, host.OperatorHome)
	cliJSON[map[string]any](f, host, cloudURL, "workspace", "add", targetProject)
	sourceProject := cloneMoveProject(f, origin, controller.OperatorHome)
	cliJSON[map[string]any](f, controller, cloudURL, "workspace", "add", sourceProject)
	session := cliJSON[contract.SessionPayload](f, controller, cloudURL, "session", "new",
		"--workspace", sourceProject, "--new-worktree", moveWorktreeName,
		"--agent", remotetest.SSHAgent, "--name", moveSessionTitle)
	if session.ID == "" {
		f.Fatal("session move fixture returned no session ID")
	}
	worktree := moveWorktreePath(f, sourceProject)
	// One unstaged change and one ignored file: the move copies the first and leaves the second.
	writeFile(f, filepath.Join(worktree, "README.md"), "# Storefront\n\nChecklist changed before the move.\n")
	writeFile(f, filepath.Join(worktree, ".env"), "TOKEN=local-only\n")

	result.Computers = []computerTarget{{ID: hostLink.ComputerID, Name: hostLink.Name, Socket: host.Socket}}
	result.SessionID, result.SessionTitle, result.WorkspaceID = session.ID, moveSessionTitle, session.WorkspaceID
	result.SourceComputer, result.SourceWorktree, result.TargetProject = controllerLink.Name, worktree, targetProject
	return result
}

// grantMovePro gives the fixture account Pro: moves need it on the controller.
func grantMovePro(f *fixture, db *remotetest.Database) {
	f.Helper()
	db.Exec(f, `INSERT INTO %[1]s.subscriptions (id, source, account_id, status, ends_at)
		SELECT 'sub_session_move_e2e', 'complimentary', id, 'active', now() + interval '1 day'
		FROM %[1]s.accounts WHERE email = $1`, fixtureEmail)
}

func awaitDirectLease(f *fixture, d daemonInstance) {
	f.Helper()
	client := httpClientFor(d)
	defer client.CloseIdleConnections()
	remotetest.Await(f, "linked computer's direct route and lease", 20*time.Second, func(ctx context.Context) bool {
		var status contract.RemoteStatusResponse
		return requestJSON(ctx, client, http.MethodGet, "/api/remote", nil, &status) == nil &&
			status.Entitlement != nil && len(status.Direct.Addresses) > 0
	})
}

func awaitComputerConnected(f *fixture, d daemonInstance, id remoteproto.ComputerID) {
	f.Helper()
	client := httpClientFor(d)
	defer client.CloseIdleConnections()
	path := contract.ComputersPath + "/" + string(id)
	remotetest.Await(f, "controller's direct connection to the move target", 20*time.Second,
		func(ctx context.Context) bool {
			var view contract.Computer
			return requestJSON(ctx, client, http.MethodGet, path, nil, &view) == nil && view.Status == "connected"
		})
}

// startMoveOrigin serves one bare repository over loopback HTTP with `git http-backend`. The
// daemons accept this origin only with the integration-only loopback option.
func startMoveOrigin(f *fixture) string {
	f.Helper()
	root := f.TempDir()
	seed := filepath.Join(root, "seed")
	runMoveFixtureGit(f, root, "init", "-q", "-b", "main", seed)
	writeFile(f, filepath.Join(seed, "README.md"), "# Storefront\n")
	writeFile(f, filepath.Join(seed, ".gitignore"), ".env\n")
	runMoveFixtureGit(f, seed, "add", ".")
	runMoveFixtureGit(f, seed, "commit", "-q", "-m", "Seed storefront")
	runMoveFixtureGit(f, root, "clone", "-q", "--bare", seed, filepath.Join(root, "origin.git"))
	git, err := exec.LookPath("git")
	if err != nil {
		f.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{Path: git, Root: "/", Dir: root, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}})
	f.Cleanup(server.Close)
	return server.URL + "/origin.git"
}

func cloneMoveProject(f *fixture, origin, home string) string {
	f.Helper()
	dir := filepath.Join(home, moveProjectName)
	runMoveFixtureGit(f, home, "clone", "-q", origin, dir)
	runMoveFixtureGit(f, dir, "config", "user.name", "Compozy E2E")
	runMoveFixtureGit(f, dir, "config", "user.email", "e2e@example.com")
	return dir
}

// moveWorktreePath finds the session's managed worktree: the checkout that is not the project root.
func moveWorktreePath(f *fixture, project string) string {
	f.Helper()
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		f.Fatal(err)
	}
	for line := range strings.SplitSeq(runMoveFixtureGit(f, project, "worktree", "list", "--porcelain"), "\n") {
		path, found := strings.CutPrefix(line, "worktree ")
		if !found {
			continue
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil && resolved != root {
			return path
		}
	}
	f.Fatalf("no managed worktree for the move session in %s", project)
	return ""
}

func runMoveFixtureGit(f *fixture, dir string, args ...string) string {
	f.Helper()
	ctx, cancel := context.WithTimeout(f.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Compozy E2E", "GIT_AUTHOR_EMAIL=e2e@example.com",
		"GIT_COMMITTER_NAME=Compozy E2E", "GIT_COMMITTER_EMAIL=e2e@example.com", "GIT_TERMINAL_PROMPT=0")
	output, err := cmd.CombinedOutput()
	if err != nil {
		f.Fatalf("git %v: %v: %s", args, err, output)
	}
	return string(output)
}

// moveDirectoryHandler adds each account computer's public link key to `GET /v1/computers`. The
// Cloud rollout of signing keys is external, as in the S4 multi-daemon suite.
func moveDirectoryHandler(app *cloud.App) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/computers" {
			app.ServeHTTP(w, req)
			return
		}
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		for name, values := range response.Header() {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		if response.Code != http.StatusOK {
			w.WriteHeader(response.Code)
			_, _ = io.Copy(w, response.Body)
			return
		}
		var list struct {
			Computers []remoteproto.AccountComputer `json:"computers"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
			http.Error(w, "decode account computers", http.StatusInternalServerError)
			return
		}
		for i := range list.Computers {
			computer := &list.Computers[i]
			pc, err := app.Store.ControlComputer(req.Context(), computer.ID)
			if err != nil {
				http.Error(w, "load account computer", http.StatusInternalServerError)
				return
			}
			kid, err := pc.Key.Thumbprint()
			if err != nil {
				http.Error(w, "read signing key id", http.StatusInternalServerError)
				return
			}
			computer.SigningJWK, computer.SigningKID = &pc.Key, kid
		}
		w.Header().Del("Content-Length")
		_ = json.MarshalWrite(w, list)
	})
}
