//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	sessionMove      = "session-move"
	moveSessionTitle = "Move release checklist"
	moveProjectName  = "storefront"
	moveWorktreeName = "move-e2e"
)

// The source agent answers the echo, hold, propose and spawn prompts. The target agent answers the
// arrival prompt. "hold" marks its turn as running at the hold-started barrier and keeps it running
// until the hold-release barrier, so input sent meanwhile queues (E2E-005). "propose" calls
// the agent's proposal tool through the hosted native tools, then holds that same turn at the
// propose barrier (E2E-003). "spawn" holds the turn at the spawn barrier, then opens a
// session-owned terminal: a move admitted during the hold sees a new writer at the turn end
// (E2E-006). Move writers come from session terminals and attributed processes, not from a
// background child of a released ACP terminal (`bindSessionMoveRuntime`).
const moveFixtureTemplate = `{
  "version":2,
  "agents":[{"name":"ssh-fixture-agent","provider":"acpmock","permissions":"approve-all",
  "tools":["compozy__session_computer_move_propose","compozy__terminal_exec"],
  "turns":[
    {"name":"side","match":{"raw_user_text_contains":"<compozy_side_chat>"},"steps":[{"kind":"assistant","text":"side chat ready"}]},
    {"name":"echo","match":{"user_text":"echo"},"steps":[{"kind":"assistant","text":"echo from the source"}]},
    {"name":"hold","match":{"user_text":"hold"},"steps":[
      {"kind":"command_exec","command":"sh","args":["-c",{{hold_barrier}}]},
      {"kind":"assistant","text":"held turn done"}]},
    {"name":"propose","match":{"user_text":"propose"},"steps":[
      {"kind":"native_tool_call","tool_id":"compozy__session_computer_move_propose","tool_call_id":"e2e-move-proposal",
        "raw_input":{"continuation_prompt":"echo","reason":"The e2e suite runs faster there."}},
      {"kind":"command_exec","command":"sh","args":["-c",{{propose_barrier}}]},
      {"kind":"assistant","text":"proposal turn done"}]},
    {"name":"spawn","match":{"user_text":"spawn"},"steps":[
      {"kind":"command_exec","command":"sh","args":["-c",{{spawn_barrier}}]},
      {"kind":"native_tool_call","tool_id":"compozy__terminal_exec","tool_call_id":"e2e-move-watcher",
        "raw_input":{"command":"sh","args":["-c","printf 'watcher ready\\n'; exec sleep 300"],"visible":true,"yield_ms":250}},
      {"kind":"assistant","text":"spawned a watcher"}]},
    {"name":"arrival","match":{"raw_user_text_contains":"<compozy-environment-change>"},
      "steps":[{"kind":"assistant","text":"Arrived. Continuing here."}]}
  ]}]
}`

// Fixture barriers are files in the lab's barrier directory (`barrier_dir` in the manifest). A
// gated step waits until the E2E test creates its file, so the test holds a turn or the target's
// setup at an exact point instead of racing a timer.
const (
	// moveProposeRelease releases the proposing turn after the operator confirmed its card.
	moveProposeRelease = "propose-release"
	// moveSpawnRelease lets the "spawn" turn open its terminal after the move is admitted.
	moveSpawnRelease = "spawn-release"
	// moveHoldStarted marks the "hold" turn as running. moveHoldRelease ends that turn.
	moveHoldStarted = "hold-started"
	moveHoldRelease = "hold-release"
	// moveSetupHold makes the target's worktree setup wait: it touches moveSetupStarted, then waits
	// for moveSetupRelease. Without moveSetupHold the setup does nothing.
	moveSetupHold    = "setup-hold"
	moveSetupStarted = "setup-started"
	moveSetupRelease = "setup-release"
)

func moveFixture(f *fixture, barriers string) string {
	f.Helper()
	encode := func(script string) string {
		raw, err := json.Marshal(script)
		if err != nil {
			f.Fatal(err)
		}
		return string(raw)
	}
	return strings.NewReplacer(
		"{{propose_barrier}}", encode(moveBarrierWait(barriers, moveProposeRelease)),
		"{{spawn_barrier}}", encode(moveBarrierWait(barriers, moveSpawnRelease)),
		"{{hold_barrier}}", encode(fmt.Sprintf("touch %s; %s",
			shellQuote(filepath.Join(barriers, moveHoldStarted)), moveBarrierWait(barriers, moveHoldRelease))),
	).Replace(moveFixtureTemplate)
}

// moveBarrierWait is a shell loop that returns once the named barrier file exists.
func moveBarrierWait(barriers, name string) string {
	return fmt.Sprintf("while [ ! -e %s ]; do sleep 0.1; done", shellQuote(filepath.Join(barriers, name)))
}

// moveSetupCommand is the target's `worktrees.setup_command`. It runs while the target prepares
// a moved worktree (`setup_running`) and holds only when the test created moveSetupHold (E2E-004).
func moveSetupCommand(barriers string) string {
	return fmt.Sprintf("if [ -e %s ]; then touch %s; %s; fi",
		shellQuote(filepath.Join(barriers, moveSetupHold)),
		shellQuote(filepath.Join(barriers, moveSetupStarted)),
		moveBarrierWait(barriers, moveSetupRelease))
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// prepareSessionMove builds two linked Pro computers of one account with a shared loopback Git
// origin: the controller ("This computer") holds a dirty managed-worktree session, and the
// linked host has the same project. The cloud's account directory carries each computer's
// signing key, as the move contract requires (`_dx.md`).
func prepareSessionMove(f *fixture, db *remotetest.Database) scenarioManifest {
	f.Helper()
	barriers := f.TempDir()
	wrap := withAgentMoveBarrier(barriers, moveDirectoryHandler)
	cloudURL := startCloudWith(f, db, "", nil, wrap).Server.URL
	mock := filepath.Join(f.TempDir(), "move.json")
	writeFile(f, mock, moveFixture(f, barriers))
	origin := startMoveOrigin(f)

	host := prepareDaemon(f, true)
	configureLocalAgent(f, host, mock)
	appendMoveSetupCommand(f, host, barriers)
	startDaemon(f, host, cloudURL, moveLoopbackEnv+"=1")
	signIn(f, host)
	grantMovePro(f, db)
	// The host signed in before the account received Pro. Admission reads its cached plan.
	client := httpClientFor(host)
	defer client.CloseIdleConnections()
	var account contract.AccountStatusResponse
	if err := requestJSON(
		f.Context(),
		client,
		http.MethodGet,
		contract.AccountPath+"?refresh=true",
		nil,
		&account,
	); err != nil {
		f.Fatal(err)
	}
	if account.Plan != "pro" {
		f.Fatal("The target account needs Pro for the agent move.")
	}
	hostLink := cliJSON[contract.RemoteLinkResponse](f, host, cloudURL, "remote", "link")
	awaitDirectLease(f, host)

	controller := prepareDaemon(f, true)
	configureLocalAgent(f, controller, mock)
	configureMoveCompanion(f, controller, mock)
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
		"--workspace", sourceProject, "--new-worktree="+moveWorktreeName,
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
	result.BarrierDir = barriers
	return result
}

// appendMoveSetupCommand gives the move target a worktree setup command that the E2E test can hold.
func appendMoveSetupCommand(f *fixture, host daemonInstance, barriers string) {
	f.Helper()
	path := filepath.Join(host.Home, "config.toml")
	original, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	paths, err := config.ResolveHomePathsFrom(host.Home)
	if err != nil {
		f.Fatal(err)
	}
	def, err := config.LoadAgentDefFile(filepath.Join(paths.AgentsDir, remotetest.SSHAgent, "AGENT.md"))
	if err != nil {
		f.Fatal(err)
	}
	const marker = "[providers.acpmock]\ncommand = "
	before, after, found := strings.Cut(string(original), marker)
	if !found {
		f.Fatal("The target has no acpmock command.")
	}
	_, rest, _ := strings.Cut(after, "\n")
	content := before + marker + fmt.Sprintf("%q\n", def.Command) + rest
	writeFile(f, path, content+fmt.Sprintf("\n[worktrees]\nsetup_command = %q\n", moveSetupCommand(barriers)))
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
	return startMoveOriginWithFiles(f, "origin", nil)
}

func startMoveOriginWithFiles(f *fixture, name string, files fs.FS) string {
	f.Helper()
	root := f.TempDir()
	seed := filepath.Join(root, "seed")
	runMoveFixtureGit(f, root, "init", "-q", "-b", "main", seed)
	if files == nil {
		writeFile(f, filepath.Join(seed, "README.md"), "# Storefront\n")
	} else if err := os.CopyFS(seed, files); err != nil {
		f.Fatal(err)
	}
	writeFile(f, filepath.Join(seed, ".gitignore"), ".env\n")
	runMoveFixtureGit(f, seed, "add", ".")
	runMoveFixtureGit(f, seed, "commit", "-q", "-m", "Add project sources")
	origin := filepath.Join(root, "fixtures", name+".git")
	if err := os.Mkdir(filepath.Dir(origin), 0o700); err != nil {
		f.Fatal(err)
	}
	runMoveFixtureGit(f, root, "clone", "-q", "--bare", seed, origin)
	git, err := exec.LookPath("git")
	if err != nil {
		f.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{Path: git, Root: "/", Dir: root, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}})
	f.Cleanup(server.Close)
	return server.URL + "/fixtures/" + name + ".git"
}

func cloneMoveProject(f *fixture, origin, home string) string {
	f.Helper()
	return cloneMoveProjectAs(f, origin, home, moveProjectName)
}

func cloneMoveProjectAs(f *fixture, origin, home, name string) string {
	f.Helper()
	dir := filepath.Join(home, name)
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

// Only the controller has the definition. The destination uses its local provider
// command because an agent move never copies a command from the source.
func configureMoveCompanion(f *fixture, controller daemonInstance, mock string) {
	f.Helper()
	paths, err := config.ResolveHomePathsFrom(controller.Home)
	if err != nil {
		f.Fatal(err)
	}
	reg, err := acpmock.Register(paths, acpmock.RegisterOptions{
		FixturePath: mock, FixtureAgent: remotetest.SSHAgent, AgentName: "companion",
	})
	if err != nil {
		f.Fatal(err)
	}
	body, err := os.ReadFile(reg.AgentDefPath)
	if err != nil {
		f.Fatal(err)
	}
	writeFile(
		f,
		reg.AgentDefPath,
		strings.Replace(string(body), "name: companion\n", "name: companion\nkind: always_on\n", 1),
	)
	writeFile(f, filepath.Join(filepath.Dir(reg.AgentDefPath), "HEARTBEAT.md"), `---
version: 1
enabled: false
summary: "Manual checks only"
---
Wait for an instruction from the operator.
`)
}

// E2E-005 needs a definite refusal. A lost response must keep the source frozen.
func withAgentMoveBarrier[T http.Handler](barriers string, wrap func(T) http.Handler) func(T) http.Handler {
	return func(app T) http.Handler {
		next := wrap(app)
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method != http.MethodPost || !strings.HasPrefix(req.URL.Path, "/v1/computers/") ||
				!strings.HasSuffix(req.URL.Path, "/agent-instance-moves/reserve") {
				next.ServeHTTP(w, req)
				return
			}
			if _, err := os.Stat(filepath.Join(barriers, "agent-move-refuse")); err != nil {
				next.ServeHTTP(w, req)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusConflict)
			if err := json.NewEncoder(w).Encode(map[string]string{
				"code": remoteproto.AgentMoveInProgress, "error": "A computer is moving this agent.",
			}); err != nil {
				// The response already has a status. Never forward a refused reservation.
				return
			}
		})
	}
}
