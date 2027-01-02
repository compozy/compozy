// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	fixtureMovePath       = "/api/session-moves"
	fixtureMoveOriginPath = "/fixtures/origin.git"
)

type moveDaemonLab struct {
	cloud                            authFixture
	clock                            *clockwork.FakeClock
	directory                        *moveTestDirectory
	origin                           *httptest.Server
	originRepo                       string
	sourceKeys                       *daemonAccountKeyring
	sourcePromptIdle                 func(string) bool
	sourceDevice                     remoteproto.DeviceID
	targetProject                    string
	source, target                   daemonAccountFixture
	sourceHome                       string
	targetID                         remoteproto.ComputerID
	sourceID                         remoteproto.ComputerID
	sourceWorkspace, targetWorkspace string
	sourceProject                    string
}

type moveLabOptions struct {
	sourceACP          func(string)
	targetEdit         func(*config.OverlayEditor) error
	seedGitignore      string
	phaseTimeout       string
	remoteController   bool
	independentClock   bool
	daemonOptions      []daemon.Option
	targetUnregistered bool
}

func newMoveDaemonLab(
	t *testing.T,
	root string,
	wrap func(http.Handler) http.Handler,
	options ...moveLabOptions,
) moveDaemonLab {
	t.Helper()
	reserveDaemonLab(t)
	var settings moveLabOptions
	if len(options) != 0 {
		settings = options[0]
	}
	directory := &moveTestDirectory{keys: make(map[remoteproto.ComputerID]*remoteproto.JWK)}
	fixture := newAuthFixtureWithReplica(
		t,
		func(t *testing.T, cfg cloud.Config, register func(*cloud.App)) *remotetest.Replica {
			return remotetest.StartLocalReplicaWithHandler(t, cfg, register, directory.handler)
		},
	)
	clock := fixture.clock
	if settings.independentClock {
		// Advancing move deadlines must not expire the bridge's credentials.
		clock = clockwork.NewFakeClockAt(fixture.clock.Now())
	}
	clockOption := daemon.WithMoveFixtureClocks(clock.Now, fixture.clock.Now)
	targetOptions := append(
		[]daemon.Option{daemon.WithMoveLoopbackHTTP(), clockOption},
		settings.daemonOptions...)
	if wrap != nil {
		targetOptions = append(targetOptions, daemon.WithRemoteTunnelMiddleware(wrap))
	}
	phaseEdit := movePhaseEdit(settings.phaseTimeout)
	// Register project cleanup first so both daemons stop before their workspaces disappear.
	sourceProject, targetProject, origin, originRepo := newMoveGitProjects(t, settings.seedGitignore)
	targetHome := filepath.Join(root, "target")
	target, _ := startMoveComputer(t, fixture, targetHome, true, daemonAccountBoot{
		options: targetOptions, edit: func(editor *config.OverlayEditor) error {
			if err := phaseEdit(editor); err != nil {
				return err
			}
			if settings.targetEdit != nil {
				return settings.targetEdit(editor)
			}
			return nil
		},
	})
	provisionRegistryPro(t, fixture)
	sourceHome := filepath.Join(root, "source")
	var sourceAccount *account.Service
	var sourcePromptIdle func(string) bool
	sourceOptions := append([]daemon.Option{daemon.WithMoveLoopbackHTTP(),
		clockOption,
		func(d *daemon.Daemon) { sourcePromptIdle = d.MoveFixturePromptIdle },
		daemon.WithAccountOptions(func(a *account.Service) { sourceAccount = a })}, settings.daemonOptions...)
	if settings.sourceACP != nil {
		settings.sourceACP(sourceHome)
	}
	source, sourceKeys := startMoveComputer(
		t,
		fixture,
		sourceHome,
		settings.sourceACP == nil,
		daemonAccountBoot{options: sourceOptions, edit: phaseEdit},
	)
	sourceDevice := sourceAccount.Status().Profile.Device.ID
	sourceID := linkSessionComputer(t, source)
	targetID := linkSessionComputer(t, target)
	if !settings.remoteController {
		addAccountComputer(t, source, targetID)
		waitComputerRoute(t, source, targetID, remoteproto.RouteDirect)
	}
	var targetWorkspace string
	if !settings.targetUnregistered {
		targetWorkspace = registerOperatorWorkspace(t, target, targetProject)
	}
	return moveDaemonLab{cloud: fixture, clock: clock, directory: directory, origin: origin, originRepo: originRepo,
		sourcePromptIdle: sourcePromptIdle,
		sourceKeys:       sourceKeys, sourceID: sourceID, sourceDevice: sourceDevice, targetProject: targetProject,
		source: source, target: target, sourceHome: sourceHome, targetID: targetID, sourceProject: sourceProject,
		sourceWorkspace: registerOperatorWorkspace(t, source, sourceProject),
		targetWorkspace: targetWorkspace}
}

func movePhaseEdit(timeout string) func(*config.OverlayEditor) error {
	return func(editor *config.OverlayEditor) error {
		if timeout == "" {
			return nil
		}
		return editor.SetValue([]string{"session", "move", "phase_timeout"}, timeout)
	}
}

func startMoveComputer(
	t *testing.T,
	fixture authFixture,
	home string,
	acp bool,
	boot daemonAccountBoot,
) (daemonAccountFixture, *daemonAccountKeyring) {
	t.Helper()
	if acp {
		configureComputerACP(t, home)
	}
	host, keys := bootMoveComputer(t, fixture, home, boot)
	progress := host.stream(t, contract.AccountSignInEventsPath, "")
	signInAccountDevice(t, fixture, host, progress, registryTestEmail)
	progress.cancel()
	return host, keys
}

func bootMoveComputer(
	t *testing.T, fixture authFixture, home string, boot daemonAccountBoot,
) (daemonAccountFixture, *daemonAccountKeyring) {
	t.Helper()
	boot.direct = true
	edit := boot.edit
	boot.edit = func(editor *config.OverlayEditor) error {
		if err := editor.SetValue([]string{"model_catalog", "sources", "models_dev", "enabled"}, false); err != nil {
			return err
		}
		if edit != nil {
			return edit(editor)
		}
		return nil
	}
	binary := e2etest.BuildCompozyBinary(t)
	boot.options = append(boot.options, daemon.WithCompozyExecutableResolver(func() (string, error) {
		return binary, nil
	}))
	return startConfiguredDaemonAccount(t, fixture, home, boot)
}

func (lab moveDaemonLab) controller(
	t *testing.T,
	home, phaseTimeout string,
) (daemonAccountFixture, *daemonAccountKeyring) {
	t.Helper()
	host, keys := startMoveComputer(t, lab.cloud, home, false, daemonAccountBoot{
		edit:    movePhaseEdit(phaseTimeout),
		options: []daemon.Option{daemon.WithMoveFixtureClocks(lab.clock.Now, lab.cloud.clock.Now)},
	})
	linkSessionComputer(t, host)
	for _, id := range []remoteproto.ComputerID{lab.sourceID, lab.targetID} {
		addAccountComputer(t, host, id)
		waitComputerRoute(t, host, id, remoteproto.RouteDirect)
	}
	return host, keys
}

type moveTestDirectory struct {
	mu          sync.RWMutex
	keys        map[remoteproto.ComputerID]*remoteproto.JWK
	unavailable atomic.Bool
	requests    atomic.Int64
}

func (d *moveTestDirectory) override(id remoteproto.ComputerID, key *remoteproto.JWK) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.keys[id] = key
}

// The fixture serves the real Cloud account list. It changes only the computers
// that a scenario overrides, to simulate a missing or rotated signing key.
func (d *moveTestDirectory) handler(app *cloud.App) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/computers" {
			app.ServeHTTP(w, req)
			return
		}
		d.requests.Add(1)
		if d.unavailable.Load() {
			http.Error(w, "account computer directory offline", http.StatusServiceUnavailable)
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
			http.Error(w, "decode account computers", 500)
			return
		}
		var computers []remoteproto.AccountComputer
		for _, computer := range list.Computers {
			d.mu.RLock()
			key, overridden := d.keys[computer.ID]
			d.mu.RUnlock()
			if !overridden {
				computers = append(computers, computer)
				continue
			}
			if key == nil {
				continue
			}
			kid, err := key.Thumbprint()
			if err != nil {
				http.Error(w, "read signing key id", http.StatusInternalServerError)
				return
			}
			computer.SigningJWK, computer.SigningKID = key, kid
			computers = append(computers, computer)
		}
		list.Computers = computers
		w.Header().Del("Content-Length")
		_ = json.MarshalWrite(w, list)
	})
}

func newMoveGitProjects(t *testing.T, gitignore string) (string, string, *httptest.Server, string) {
	t.Helper()
	root := t.TempDir()
	seed := prepareOperatorProjectWithIgnore(t, root, gitignore)
	origin := filepath.Join(root, "fixtures", "origin.git")
	if err := os.Mkdir(filepath.Dir(origin), 0o700); err != nil {
		t.Fatal(err)
	}
	runMoveGit(t, root, "clone", "--bare", seed, origin)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&cgi.Handler{Path: git, Root: "/", Dir: root, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}})
	t.Cleanup(server.Close)
	src, dst := filepath.Join(root, "source"), filepath.Join(root, "target")
	runMoveGit(t, root, "clone", server.URL+fixtureMoveOriginPath, src)
	runMoveGit(t, root, "clone", server.URL+fixtureMoveOriginPath, dst)
	return src, dst, server, origin
}

func runMoveGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return string(output)
}

func (lab moveDaemonLab) session(t *testing.T, name string) string {
	t.Helper()
	return lab.createSession(t, name, nil).ID
}

func (lab moveDaemonLab) createSession(
	t *testing.T,
	name string,
	checkout *contract.NewSessionWorktreeRequest,
) contract.SessionPayload {
	t.Helper()
	reply := lab.source.uds(t, http.MethodPost, controllerSessions, contract.CreateSessionRequest{
		Scope: "workspace", Workspace: lab.sourceWorkspace, AgentName: computerFixtureAgent, Name: name,
		NewWorktree: checkout,
	})
	reply.expect(t, http.StatusCreated, name)
	return authJSON[contract.SessionResponse](t, reply).Session
}

func (lab moveDaemonLab) request(id, key string) contract.StartComputerMoveRequest {
	return contract.StartComputerMoveRequest{Source: contract.ComputerMoveSourceInput{Computer: "local", SessionID: id},
		Target: contract.ComputerMoveTargetInput{Computer: string(lab.targetID)}, IdempotencyKey: key}
}

func (lab moveDaemonLab) wait(t *testing.T, id, phase string) contract.ComputerMoveStatusResponse {
	t.Helper()
	var result contract.ComputerMoveStatusResponse
	testutil.Eventually(t, "session move "+phase, 30*time.Second, func() bool {
		reply := lab.source.uds(t, http.MethodGet, fixtureMovePath+"/"+id, nil)
		reply.expect(t, http.StatusOK, id)
		result = authJSON[contract.ComputerMoveStatusResponse](t, reply)
		if result.Phase == "aborted" && phase != "aborted" {
			t.Fatalf("move aborted: %s", reply.body)
		}
		return result.Phase == phase
	})
	return result
}

func TestDaemonSessionComputerMove(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// IT-001. The account, links, source and target are the existing real daemon fixtures.
	t.Run("Should continue a dirty session through the CLI and bridge", func(t *testing.T) {
		setupLog := filepath.Join(t.TempDir(), "setup.log")
		terminalServices := make(chan terminal.Manager, 2)
		monitorServices := make(chan *monitor.Service, 2)
		lab := newMoveDaemonLab(t, filepath.Join(root, "happy"), nil, moveLabOptions{
			daemonOptions: []daemon.Option{
				daemon.WithMoveFixtureRuntime(moveFixtureForge{}, func(manager terminal.Manager) {
					terminalServices <- manager
				}, func(service *monitor.Service) {
					monitorServices <- service
				}),
			},
			targetEdit: func(editor *config.OverlayEditor) error {
				return editor.SetValue(
					[]string{"worktrees", "setup_command"},
					"cat notes.txt >> "+strconv.Quote(setupLog),
				)
			},
		})
		identity := lab.target.uds(t, http.MethodGet, "/api/status/identity", nil)
		identity.expect(t, http.StatusOK, remoteproto.SessionMoveProtocol)
		<-terminalServices // The target boots first.
		terminals := <-terminalServices
		<-monitorServices
		sourceMonitors := <-monitorServices
		lab.source.uds(t, http.MethodGet, bridgeAPI(lab.targetID, "/c/local"+fixtureMovePath+"/peer/list-open"), nil).
			expect(t, http.StatusForbidden, "remote_bridge_not_transitive")
		other := filepath.Join(t.TempDir(), "also-matched")
		origin := strings.TrimSpace(runMoveGit(t, lab.targetProject, "remote", "get-url", "origin"))
		runMoveGit(t, filepath.Dir(other), "clone", origin, other)
		otherRegistration := lab.target.uds(t, http.MethodPost, "/api/workspaces", contract.CreateWorkspaceRequest{
			Name: "Another checkout of the same project", RootDir: other,
		})
		otherRegistration.expect(t, http.StatusCreated, "workspace")
		otherWorkspace := authJSON[contract.WorkspaceResponse](t, otherRegistration).Workspace.ID
		sourceInfo := lab.createSession(
			t,
			"Move with indexed changes",
			&contract.NewSessionWorktreeRequest{Name: "move-topic"},
		)
		id := sourceInfo.ID
		sourceCheckout := lab.source.uds(
			t,
			http.MethodGet,
			"/api/workspaces/"+lab.sourceWorkspace+"/worktrees/"+sourceInfo.WorktreeID,
			nil,
		)
		sourceCheckout.expect(t, http.StatusOK, sourceInfo.WorktreeID)
		sourcePath := authJSON[contract.WorktreeResponse](t, sourceCheckout).Worktree.Path
		branch := strings.TrimSpace(runMoveGit(t, sourcePath, "branch", "--show-current"))
		if err := os.WriteFile(filepath.Join(sourcePath, "notes.txt"), []byte("staged\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runMoveGit(t, sourcePath, "add", "notes.txt")
		if err := os.WriteFile(
			filepath.Join(sourcePath, "notes.txt"),
			[]byte("staged and unstaged\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		wantIndex := runMoveGit(t, sourcePath, "show", ":notes.txt")
		writer := startMoveFixtureWriter(t, terminals, sourceInfo)
		createMoveMonitor(t, lab.source, lab.sourceWorkspace, id, map[string]any{
			"kind": "pull_request", "branch": branch, "description": "Watch the move fixture PR",
		})
		testutil.Eventually(t, "the source monitor has bound PR 42", 10*time.Second, func() bool {
			watches := sourceMonitors.MoveWatches(id)
			return len(watches) == 1 && watches[0].Number == 42
		})
		preflight := lab.source.request(t, http.MethodPost, fixtureMovePath+"/preflight", lab.request(id, ""))
		preflight.expect(t, http.StatusOK, `"eligible":true`)
		preview := authJSON[contract.ComputerMovePreflightResponse](t, preflight)
		if preview.Targets[0].Fetch != "ok" || len(preview.Writers) != 1 ||
			!strings.HasPrefix(preview.Writers[0].ID, string(writer.Info().ID)+":") {
			t.Fatalf("target fetch = %+v", preview.Targets[0])
		}
		wantWorkspace, wantPath := lab.targetWorkspace, lab.targetProject
		if otherWorkspace < wantWorkspace {
			wantWorkspace, wantPath = otherWorkspace, other
		}
		// Registration stores the canonical root, including on systems with a symlinked temp directory.
		wantPath, err := filepath.EvalSymlinks(wantPath)
		if err != nil {
			t.Fatal(err)
		}
		if project := preview.Targets[0].Project; project == nil || project.WorkspaceID != wantWorkspace ||
			project.Path != wantPath {
			t.Fatalf("matched target = %+v, want %s at %s", project, wantWorkspace, wantPath)
		}
		lab.targetWorkspace = wantWorkspace
		var stdout, stderr bytes.Buffer
		code := cli.ExecuteContextInHome(
			t.Context(),
			lab.source.home,
			[]string{"session", "move-to-computer", id, "--to", string(lab.targetID), "--yes", "--json"},
			&stdout,
			&stderr,
		)
		var move contract.ComputerMoveStatusResponse
		if err := json.Unmarshal(
			stdout.Bytes(),
			&move,
		); err != nil || code != 0 || move.Phase != "moved" ||
			move.Attempt != 1 {
			t.Fatalf("move exit %d, stdout %s, stderr %s, decode %v", code, &stdout, &stderr, err)
		}
		status := lab.source.request(t, http.MethodGet, fixtureMovePath+"/"+move.MoveID, nil)
		status.expect(t, http.StatusOK, `"phase":"moved"`)
		fromHTTP := authJSON[contract.ComputerMoveStatusResponse](t, status)
		rawToolInput, err := json.Marshal(map[string]string{"move_id": move.MoveID})
		if err != nil {
			t.Fatal(err)
		}
		tool := lab.source.uds(t, http.MethodPost, "/api/tools/compozy__session_computer_move_status/invoke",
			contract.ToolInvokeRequest{Input: rawToolInput})
		tool.expect(t, http.StatusOK, move.MoveID)
		toolResponse := authJSON[contract.ToolInvokeResponse](t, tool)
		var fromTool contract.ComputerMoveStatusResponse
		if err := json.Unmarshal(
			toolResponse.Result.Structured,
			&fromTool,
		); err != nil ||
			fromTool.Target.SessionID != move.Target.SessionID {
			t.Fatalf("native status = %+v, %v", fromTool, err)
		}
		if fromHTTP.Target.SessionID != move.Target.SessionID || move.StagedFiles != 1 || move.UnstagedFiles != 1 {
			t.Fatalf("CLI and HTTP disagree on target or capture: %+v, %+v", move, fromHTTP)
		}
		source := lab.source.uds(t, http.MethodGet, controllerSessions+"/"+id, nil)
		source.expect(t, http.StatusOK, `"phase":"moved"`)
		if snap := authJSON[contract.SessionResponse](t, source).Session; snap.ArchivedAt == nil {
			t.Fatalf("moved source %s was not archived", snap.ID)
		}
		lab.source.uds(t, http.MethodPost, "/api/workspaces/"+lab.sourceWorkspace+"/sessions/"+id+"/prompt",
			fixturePrompt("This archived copy must stay sealed.")).expect(t, http.StatusConflict, "session_moved")
		target := lab.target.uds(t, http.MethodGet, controllerSessions+"/"+move.Target.SessionID, nil)
		target.expect(t, http.StatusOK, `"kind":"move"`)
		targetSession := authJSON[contract.SessionResponse](t, target).Session
		if targetSession.State != session.StateActive {
			t.Fatalf("target session state = %s", targetSession.State)
		}
		if lineage := targetSession.Lineage; lineage == nil ||
			!slices.Equal(lineage.PermissionPolicy.WorkspacePaths, []string{wantPath}) {
			t.Fatalf("expected the target workspace permission for %s, got %+v", wantPath, lineage)
		}
		derivation := targetSession.Derivation
		if derivation == nil || derivation.Kind != "move" || derivation.SourceSessionID != id ||
			derivation.CopyOmittedCount == nil || *derivation.CopyOmittedCount != 0 {
			t.Fatalf("moved session derivation = %+v", derivation)
		}
		checkout := lab.target.uds(
			t,
			http.MethodGet,
			"/api/workspaces/"+lab.targetWorkspace+"/worktrees/"+targetSession.WorktreeID,
			nil,
		)
		checkout.expect(t, http.StatusOK, branch)
		wt := authJSON[contract.WorktreeResponse](t, checkout).Worktree
		if index := runMoveGit(t, wt.Path, "show", ":notes.txt"); index != wantIndex {
			t.Fatalf("target index = %q, want %q", index, wantIndex)
		}
		raw, err := os.ReadFile(filepath.Join(wt.Path, "notes.txt"))
		if err != nil || string(raw) != "staged and unstaged\n" {
			t.Fatalf("target raw bytes = %q, %v", raw, err)
		}
		if log, err := os.ReadFile(setupLog); err != nil || !bytes.Equal(log, raw) {
			t.Fatalf("setup should read the restored checkout exactly once: %q, %v", log, err)
		}
		if move.Setup == nil || move.Setup.State != "ok" {
			t.Fatalf("target setup status = %+v", move.Setup)
		}
		// The target recreates the monitor in its arrival task, which runs after the move reads "moved".
		watches := awaitMoveMonitors(t, lab.target, lab.targetWorkspace, move.Target.SessionID,
			"the target recreates the pull request monitor", 30*time.Second,
			func(items []contract.SessionMonitorPayload) bool { return len(items) > 0 })
		if len(watches) != 1 || watches[0].Kind != "pull_request" || watches[0].Branch != branch ||
			watches[0].Description != "Watch the move fixture PR" || watches[0].Status != "active" {
			t.Fatalf("target monitors = %+v", watches)
		}
		if writer.Info().Exit == nil ||
			!slices.ContainsFunc(move.Stopped, func(p contract.ComputerMoveWriterPayload) bool {
				return p.ID == preview.Writers[0].ID
			}) {
			t.Fatalf("source dev server did not exit: %+v, stopped = %+v", writer.Info(), move.Stopped)
		}
		if move.SourceWorktree == nil || move.SourceWorktree.Disposition != "removed" ||
			!move.RetainedUntil.Equal(lab.cloud.clock.Now().Add(config.DefaultSessionMoveConfig().Retention)) {
			t.Fatalf(
				"source worktree disposition or bundle retention = %+v, %v",
				move.SourceWorktree,
				move.RetainedUntil,
			)
		}
		if _, err := os.Stat(sourcePath); !os.IsNotExist(err) {
			t.Fatalf("snapshot-matching source still exists: %v", err)
		}
		runMoveGit(t, lab.sourceProject, "show-ref", "--verify", "refs/heads/"+branch)
		if data := readMoveBundle(t, lab, id, move.MoveID, 1); len(data) == 0 {
			t.Fatal("retained bundle is empty")
		}
		lab.source.uds(t, http.MethodPost, fixtureMovePath+"/"+move.MoveID+"/cancel", nil).
			expect(t, http.StatusConflict, "move_committed")
		lab.source.uds(t, http.MethodGet, moveFixtureTranscriptPath(lab.sourceWorkspace, id), nil).
			expect(t, http.StatusOK, "transcript_marker.session_moved")
		testutil.Eventually(t, "target receives the divider and continuation prompt", 12*time.Second, func() bool {
			reply := lab.target.uds(
				t,
				http.MethodGet,
				moveFixtureTranscriptPath(lab.targetWorkspace, move.Target.SessionID),
				nil,
			)
			return reply.StatusCode == http.StatusOK &&
				bytes.Contains(reply.body, []byte("transcript_marker.session_moved")) &&
				bytes.Contains(reply.body, []byte("Check the moved changes first."))
		})
		assertCommittedMoveReplay(t, lab, move.MoveID, id)
	})

	// IT-003. The target finishes prepare, but the controller loses that response before deciding.
	t.Run("Should cancel a prepared move after losing its response", func(t *testing.T) {
		prepared := make(chan struct{})
		var dropped atomic.Bool
		lab := newMoveDaemonLab(t, filepath.Join(root, "cancel"), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/prepare") {
					next.ServeHTTP(w, r)
					return
				}
				receipt := httptest.NewRecorder()
				next.ServeHTTP(receipt, r)
				if receipt.Code == http.StatusOK && dropped.CompareAndSwap(false, true) {
					close(prepared)
				}
				http.Error(w, "lost response", http.StatusBadGateway)
			})
		})
		id := lab.session(t, "Keep source writable")
		branches := runMoveGit(t, lab.targetProject, "for-each-ref", "refs/heads")
		checkouts := runMoveGit(t, lab.targetProject, "worktree", "list", "--porcelain")
		// This operator-owned terminal is independent of the source's frozen runtime.
		releaseWake := filepath.Join(t.TempDir(), "release")
		terminalReply := lab.source.uds(t, http.MethodPost, "/api/workspaces/"+lab.sourceWorkspace+"/terminals/exec",
			contract.TerminalExecRequest{Command: "sh", Args: []string{"-c", fmt.Sprintf(
				"while [ ! -f %q ]; do sleep 0.05; done", releaseWake)}, YieldMs: 250, Visible: true})
		terminalReply.expect(t, http.StatusAccepted, `"still_running":true`)
		wake := authJSON[contract.TerminalExecResponse](t, terminalReply)
		if wake.TerminalID == nil {
			t.Fatal("the wake trigger did not get a terminal")
		}
		createMoveMonitor(t, lab.source, lab.sourceWorkspace, id, map[string]any{
			"kind":        "terminal",
			"description": "Wake deferred by the move",
			"terminal_id": *wake.TerminalID,
			"until":       "exit",
		})
		start := lab.source.uds(t, http.MethodPost, fixtureMovePath, lab.request(id, "cancel"))
		start.expect(t, http.StatusAccepted, "move_id")
		move := authJSON[contract.StartComputerMoveResponse](t, start)
		select {
		case <-prepared:
		case <-time.After(20 * time.Second):
			t.Fatal("target never prepared")
		}
		if err := os.WriteFile(releaseWake, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		awaitMoveMonitors(t, lab.source, lab.sourceWorkspace, id,
			"monitor wake is deferred while the source is frozen", 15*time.Second,
			func(items []contract.SessionMonitorPayload) bool {
				return len(items) == 1 && items[0].Status == "delivering"
			})
		target := readMovePeer(t, lab.source, lab.targetID, move.MoveID)
		if target.Row.Phase != "prepared" || target.Row.TargetSessionID == "" {
			t.Fatalf("target before cancel = %+v", target.Row)
		}
		lab.source.uds(t, http.MethodPost, move.StatusURL+"/cancel", nil).expect(t, http.StatusOK, `"phase":"aborted"`)
		lab.wait(t, move.MoveID, "aborted")
		lab.source.uds(t, http.MethodGet, bridgeAPI(lab.targetID, fixtureMovePath+"/peer/"+move.MoveID), nil).
			expect(t, http.StatusOK, `"aborted"`)
		lab.source.uds(t, http.MethodGet, controllerSessions+"/"+id, nil).expect(t, http.StatusOK, `"phase":"aborted"`)
		testutil.Eventually(t, "source receives the deferred monitor wake after resume", 15*time.Second, func() bool {
			items := readMoveMonitors(t, lab.source, lab.sourceWorkspace, id)
			log := lab.source.uds(t, http.MethodGet, moveFixtureTranscriptPath(lab.sourceWorkspace, id), nil)
			return len(items) == 1 && items[0].Status == "fired" &&
				bytes.Contains(log.body, []byte("Wake deferred by the move"))
		})
		// The monitor input can be visible before dispatch. Require the agent's reply
		// and a settled turn before testing immediate source admission.
		waitMoveIdle(t, lab.source, lab.sourceWorkspace, id, "The deferred terminal wake arrived.")
		testutil.Eventually(t, "the monitor releases the prompt slot", 15*time.Second, func() bool {
			return lab.sourcePromptIdle(id)
		})
		assertMoveSourceWritable(t, lab, id)
		lab.target.uds(t, http.MethodGet, controllerSessions+"/"+target.Row.TargetSessionID, nil).
			expect(t, http.StatusNotFound, "")
		if got := runMoveGit(t, lab.targetProject, "for-each-ref", "refs/heads"); got != branches {
			t.Fatalf("target branch changed after abort: %s", got)
		}
		if got := runMoveGit(t, lab.targetProject, "worktree", "list", "--porcelain"); got != checkouts {
			t.Fatalf("target checkout remains after abort: %s", got)
		}
	})
}

// IT-003. A signed abort fences an in-flight payload even when Cloud is temporarily unavailable.
func TestDaemonSessionMoveAbortBeforePrepare(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name         string
		cloudOffline bool
	}{
		{"Should refuse late prepare after a verified abort", false},
		{"Should defer late prepare until Cloud can verify the abort", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			arrived := make(chan moveWirePayload, 1)
			lab := newMoveDaemonLab(t, t.TempDir(), holdMoveFixturePrepare(t, arrived))
			id := lab.session(t, "Abort before the target prepares")
			branches := runMoveGit(t, lab.targetProject, "for-each-ref", "refs/heads")
			checkouts := runMoveGit(t, lab.targetProject, "worktree", "list", "--porcelain")
			started := startFixtureMove(t, lab.source, lab.request(id, "early-abort"))
			payload := waitMoveFixture(t, arrived, "held prepare")
			lab.directory.unavailable.Store(scenario.cloudOffline)
			lab.source.uds(t, http.MethodPost, started.StatusURL+"/cancel", nil).
				expect(t, http.StatusOK, `"phase":"aborted"`)
			if scenario.cloudOffline {
				pending := readMovePeer(t, lab.source, lab.targetID, started.MoveID).Row
				if pending.Phase != "abort_unverified" || pending.TargetSessionID != "" || pending.DecisionToken == "" {
					t.Fatalf("unverified tombstone = %+v", pending)
				}
				replayMovePayload(
					t,
					lab,
					payload,
				).expect(t, http.StatusServiceUnavailable, "move_source_key_unavailable")
				lab.directory.unavailable.Store(false)
			}
			replayMovePayload(t, lab, payload).expect(t, http.StatusConflict, "move_aborted")
			tombstone := readMovePeer(t, lab.source, lab.targetID, started.MoveID).Row
			if tombstone.Phase != "aborted" || tombstone.TargetSessionID != "" || tombstone.DecisionToken == "" {
				t.Fatalf("verified tombstone = %+v", tombstone)
			}
			if got := runMoveGit(t, lab.targetProject, "for-each-ref", "refs/heads"); got != branches {
				t.Fatalf("late prepare changed target branches: %s", got)
			}
			if got := runMoveGit(t, lab.targetProject, "worktree", "list", "--porcelain"); got != checkouts {
				t.Fatalf("late prepare created a worktree: %s", got)
			}
			assertMoveSourceWritable(t, lab, id)
		})
	}
}

func holdMoveFixturePrepare(t *testing.T, arrived chan<- moveWirePayload) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/prepare") || r.Header.Get(moveReplayHeader) != "" {
				next.ServeHTTP(w, r)
				return
			}
			payload, err := captureMovePayload(r)
			if err != nil {
				t.Error(err)
				http.Error(w, "capture fixture payload", http.StatusInternalServerError)
				return
			}
			select {
			case arrived <- payload:
			default:
			}
			http.Error(w, "hold fixture prepare", http.StatusBadGateway)
		})
	}
}

func assertMoveSourceWritable(t *testing.T, lab moveDaemonLab, id string) {
	t.Helper()
	path := "/api/workspaces/" + lab.sourceWorkspace + "/sessions/" + id + "/prompt"
	reply := lab.source.uds(t, http.MethodPost, path, fixturePrompt("hello reviewer"))
	reply.expect(t, http.StatusOK, `"type":"finish"`)
	if !bytes.Contains(reply.body, []byte("Ready to review.")) {
		t.Fatal("source finished without the expected assistant reply")
	}
}

type moveFixtureForge struct{}

func (moveFixtureForge) ResolvePullRequest(_ context.Context, spec monitor.Spec) (monitor.PullRequestTarget, error) {
	return monitor.PullRequestTarget{WorkspaceID: spec.WorkspaceID, RepoKey: "fixture/repo", Branch: spec.Branch}, nil
}

func (moveFixtureForge) ReadPullRequest(
	context.Context,
	monitor.PullRequestTarget,
) (monitor.PullRequestObservation, error) {
	return monitor.PullRequestObservation{
		Lookup: monitor.PullRequestFound, Number: 42, State: "open", Head: "fixture-head",
		URL: "https://forge.test/fixture/repo/pull/42", Checks: &monitor.PullRequestChecks{Pending: 1},
	}, nil
}

func startMoveFixtureWriter(t *testing.T, manager terminal.Manager, owner contract.SessionPayload) terminal.Handle {
	t.Helper()
	cmd, err := manager.Exec(t.Context(), terminal.ExecRequest{
		WS:       owner.WorkspaceID,
		Worktree: owner.WorktreeID,
		YieldMs:  250,
		Visible:  true,
		Command:  "sh",
		Args:     []string{"-c", "printf 'dev server ready\\n'; exec sleep 300"},
		Actor: terminal.Actor{
			Kind:      terminal.ActorKindSystem,
			ID:        "move-fixture",
			ProfileID: owner.ProfileID,
			SessionID: owner.ID,
		},
	})
	if err != nil || cmd == nil || !cmd.StillRunning || cmd.TerminalID == nil {
		t.Fatalf("start dev server: %+v, %v", cmd, err)
	}
	handle, err := manager.Handle(t.Context(), owner.WorkspaceID, owner.ProfileID, *cmd.TerminalID)
	if err != nil {
		t.Fatal(err)
	}
	return handle
}

func invokeMoveTool(t *testing.T, host daemonAccountFixture, name, workspace, owner string, input any) []byte {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	reply := host.uds(t, http.MethodPost, "/api/tools/compozy__"+name+"/invoke", contract.ToolInvokeRequest{
		WorkspaceID: workspace, SessionID: owner, Input: raw,
	})
	reply.expect(t, http.StatusOK, "")
	return authJSON[contract.ToolInvokeResponse](t, reply).Result.Structured
}

func createMoveMonitor(t *testing.T, host daemonAccountFixture, workspace, owner string, spec map[string]any) {
	t.Helper()
	invokeMoveTool(t, host, "monitor_create", workspace, owner, spec)
}

func readMoveMonitors(
	t *testing.T,
	host daemonAccountFixture,
	workspace, owner string,
) []contract.SessionMonitorPayload {
	t.Helper()
	reply := host.uds(t, http.MethodGet, "/api/workspaces/"+workspace+"/sessions/"+owner+"/monitors", nil)
	reply.expect(t, http.StatusOK, "")
	return authJSON[contract.SessionMonitorsResponse](t, reply).Monitors
}

// awaitMoveMonitors waits until the owner's monitors are ready and logs the last read on a timeout.
func awaitMoveMonitors(
	t *testing.T,
	host daemonAccountFixture,
	workspace, owner, label string,
	budget time.Duration,
	ready func([]contract.SessionMonitorPayload) bool,
) []contract.SessionMonitorPayload {
	t.Helper()
	var last []contract.SessionMonitorPayload
	defer func() {
		if t.Failed() {
			t.Logf("last monitors of %s = %+v", owner, last)
		}
	}()
	testutil.Eventually(t, label, budget, func() bool {
		last = readMoveMonitors(t, host, workspace, owner)
		return ready(last)
	})
	return last
}

func readMoveBundle(t *testing.T, lab moveDaemonLab, owner, moveID string, attempt int64) []byte {
	t.Helper()
	paths, err := config.ResolveHomePathsFrom(lab.sourceHome)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(paths.SessionsDir, owner, "moves", fmt.Sprintf("%s.%d.bundle", moveID, attempt))
	bundle, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

type moveWirePayload struct {
	contentType string
	controller  string
	manifest    session.MoveManifest
	raw         []byte
}

const moveReplayHeader = "X-Move-Fixture-Replay"

func captureMovePayload(r *http.Request) (moveWirePayload, error) {
	payload := moveWirePayload{
		contentType: r.Header.Get("Content-Type"),
		controller:  r.Header.Get(sessionmove.ControllerHeader),
	}
	var err error
	payload.raw, err = io.ReadAll(r.Body)
	if err != nil {
		return payload, err
	}
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(payload.raw))
	_, params, err := mime.ParseMediaType(payload.contentType)
	if err != nil {
		return payload, err
	}
	part, err := multipart.NewReader(bytes.NewReader(payload.raw), params["boundary"]).NextRawPart()
	if err != nil {
		return payload, err
	}
	err = json.UnmarshalRead(part, &payload.manifest)
	return payload, err
}

func replayMovePayload(t *testing.T, lab moveDaemonLab, p moveWirePayload) authReply {
	t.Helper()
	url := "http://localhost" + bridgeAPI(lab.targetID, fixtureMovePath+"/peer/"+p.manifest.MoveID+"/prepare")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(p.raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", p.contentType)
	req.Header.Set(sessionmove.ControllerHeader, p.controller)
	req.Header.Set(sessionmove.ProtocolHeader, remoteproto.SessionMoveProtocol)
	req.Header.Set(moveReplayHeader, "true")
	reply, err := lab.source.udsClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	data, err := io.ReadAll(reply.Body)
	if err != nil {
		t.Fatal(err)
	}
	return authReply{Response: reply, body: data}
}

func waitMoveFixture[T any](t *testing.T, input <-chan T, description string) T {
	t.Helper()
	return testutil.Receive(t, description, 30*time.Second, input)
}

func readMovePeer(
	t *testing.T,
	host daemonAccountFixture,
	computer remoteproto.ComputerID,
	id string,
) sessionmove.Journal {
	t.Helper()
	reply := host.uds(t, http.MethodGet, bridgeAPI(computer, fixtureMovePath+"/peer/"+id), nil)
	reply.expect(t, http.StatusOK, id)
	return authJSON[sessionmove.Journal](t, reply)
}

// IT-002. Exercise the target's real object store and the source's immutable attempts over the bridge.
func TestDaemonSessionMoveBundlePrerequisites(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name        string
		fetch       string
		wantAttempt int64
	}{
		{"Should fetch a missing commit", "ok", 1},
		{"Should reuse only locally known objects when origin is offline", "failed", 1},
		{"Should recover a lost prerequisite with a second immutable attempt", "ok", 2},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			type repository struct{ path, pushed string }
			project := make(chan repository, 1)
			check := make(chan session.MoveTargetInspection, 2)
			prepares := make(chan moveWirePayload, 2)
			missing := make(chan string, 1)
			release := make(chan struct{})
			var repo repository
			var receiveRepo sync.Once
			var pruned sync.Once
			lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch {
					case strings.HasSuffix(r.URL.Path, "/check-target"):
						receiveRepo.Do(func() { repo = <-project })
						reply := httptest.NewRecorder()
						next.ServeHTTP(reply, r)
						if reply.Code == http.StatusOK {
							var inspection session.MoveTargetInspection
							if err := json.Unmarshal(reply.Body.Bytes(), &inspection); err != nil {
								t.Error(err)
								http.Error(w, "inspect fixture prerequisites", http.StatusInternalServerError)
								return
							}
							if scenario.wantAttempt == 2 {
								pruned.Do(func() { pruneMovePrerequisite(t, r.Context(), repo.path, repo.pushed) })
							}
							check <- inspection
						}
						writeMoveFixtureResponse(w, reply)
					case strings.HasSuffix(r.URL.Path, "/prepare") && r.Header.Get(moveReplayHeader) == "":
						payload, err := captureMovePayload(r)
						if err != nil {
							t.Error(err)
							http.Error(w, "capture fixture payload", http.StatusInternalServerError)
							return
						}
						prepares <- payload
						if payload.manifest.Attempt == 2 {
							select {
							case <-release:
							case <-r.Context().Done():
								return
							}
						}
						reply := httptest.NewRecorder()
						next.ServeHTTP(reply, r)
						if scenario.wantAttempt == 2 && payload.manifest.Attempt == 1 {
							if reply.Code != http.StatusConflict {
								t.Errorf("attempt 1 returned %d: %s", reply.Code, reply.Body)
							}
							missing <- reply.Body.String()
						}
						writeMoveFixtureResponse(w, reply)
					default:
						next.ServeHTTP(w, r)
					}
				})
			})
			base := strings.TrimSpace(runMoveGit(t, lab.targetProject, "rev-parse", "HEAD"))
			runMoveGit(t, lab.sourceProject, "switch", "-c", "prerequisite")
			addMoveFixtureCommit(t, lab.sourceProject, "pushed prerequisite")
			runMoveGit(t, lab.sourceProject, "push", lab.originRepo, "HEAD:refs/heads/prerequisite")
			runMoveGit(t, lab.sourceProject, "fetch", "origin")
			pushed := strings.TrimSpace(runMoveGit(t, lab.sourceProject, "rev-parse", "HEAD"))
			runMoveGit(t, lab.sourceProject, "switch", "-c", "move-topic")
			addMoveFixtureCommit(t, lab.sourceProject, "local change")
			if scenario.fetch == "failed" {
				lab.origin.Close()
			}
			id := lab.session(t, "Move a commit with Git prerequisites")
			project <- repository{lab.targetProject, pushed}
			started := startFixtureMove(t, lab.source, lab.request(id, "prerequisites"))
			known := waitMoveFixture(t, check, "target fetch").Prerequisites
			wantKnown := []string{base}
			if scenario.fetch == "ok" {
				wantKnown = append(wantKnown, pushed)
				slices.Sort(wantKnown)
			}
			if known.Fetch != scenario.fetch || !slices.Equal(known.KnownCommits, wantKnown) {
				t.Fatalf("target known prerequisites = %+v", known)
			}
			first := waitMoveFixture(t, prepares, "first transfer")
			wantPrerequisite := pushed
			if scenario.fetch == "failed" {
				wantPrerequisite = base
			}
			if first.manifest.Attempt != 1 || first.manifest.MoveID != started.MoveID ||
				first.manifest.Git.SelfContained ||
				!slices.Equal(first.manifest.Git.Prerequisites, []string{wantPrerequisite}) {
				t.Fatalf("first bundle = %+v", first.manifest.Git)
			}
			if scenario.wantAttempt == 1 {
				if result := lab.wait(t, started.MoveID, "moved"); result.Attempt != 1 {
					t.Fatalf("move used %d attempts", result.Attempt)
				}
				return
			}
			firstBundle := readMoveBundle(t, lab, id, started.MoveID, 1)
			if body := waitMoveFixture(
				t,
				missing,
				"missing prerequisite",
			); !strings.Contains(
				body,
				"move_bundle_prerequisite_missing",
			) {
				t.Fatalf("attempt 1 refusal = %s", body)
			}
			second := waitMoveFixture(t, prepares, "second transfer")
			secondBundle := readMoveBundle(t, lab, id, started.MoveID, 2)
			digest1, err1 := session.MoveContentDigest(first.manifest)
			digest2, err2 := session.MoveContentDigest(second.manifest)
			if second.manifest.MoveID != started.MoveID || second.manifest.Attempt != 2 ||
				!second.manifest.Git.SelfContained || len(second.manifest.Git.Prerequisites) != 0 ||
				err1 != nil || err2 != nil || digest1 == digest2 || bytes.Equal(firstBundle, secondBundle) ||
				!bytes.Equal(firstBundle, readMoveBundle(t, lab, id, started.MoveID, 1)) ||
				fmt.Sprintf("%x", sha256.Sum256(firstBundle)) != first.manifest.Parts[0].SHA256 ||
				fmt.Sprintf("%x", sha256.Sum256(secondBundle)) != second.manifest.Parts[0].SHA256 {
				t.Fatalf("attempt 2 did not preserve two immutable bundles: %+v", second.manifest.Git)
			}
			close(release)
			moved := lab.wait(t, started.MoveID, "moved")
			testutil.Eventually(t, "second attempt starts the target runtime", 15*time.Second, func() bool {
				reply := lab.target.uds(t, http.MethodGet, controllerSessions+"/"+moved.Target.SessionID, nil)
				return reply.StatusCode == http.StatusOK && bytes.Contains(reply.body, []byte(`"state":"active"`))
			})
			addAccountComputer(t, lab.target, lab.sourceID)
			waitComputerRoute(t, lab.target, lab.sourceID, remoteproto.RouteDirect)
			journal := readMovePeer(t, lab.target, lab.sourceID, started.MoveID)
			decision, err := remoteproto.ReadMoveDecisionHint(journal.Row.DecisionToken)
			if err != nil || decision.Decision != "commit" || decision.Attempt != 2 ||
				decision.ManifestDigest != digest2 {
				t.Fatalf("signed decision = %+v, %v", decision, err)
			}
			replayMovePayload(t, lab, first).expect(t, http.StatusConflict, "move_conflict")
		})
	}
}

func startFixtureMove(
	t *testing.T,
	controller daemonAccountFixture,
	input contract.StartComputerMoveRequest,
) contract.StartComputerMoveResponse {
	t.Helper()
	reply := controller.uds(t, http.MethodPost, fixtureMovePath, input)
	reply.expect(t, http.StatusAccepted, "move_id")
	return authJSON[contract.StartComputerMoveResponse](t, reply)
}

func addMoveFixtureCommit(t *testing.T, dir, message string) {
	t.Helper()
	runMoveGit(t, dir, "-c", "user.name=Move Fixture", "-c", "user.email=move@example.test",
		"commit", "--allow-empty", "-m", message)
}

func pruneMovePrerequisite(t *testing.T, ctx context.Context, dir, oid string) {
	t.Helper()
	git := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		return cmd.CombinedOutput()
	}
	for _, args := range [][]string{
		{"update-ref", "-d", "refs/remotes/origin/prerequisite"},
		{"reflog", "expire", "--expire=now", "--all"},
		{"gc", "--prune=now"},
	} {
		if out, err := git(args...); err != nil {
			t.Errorf("git %v: %v: %s", args, err, out)
			return
		}
	}
	if _, err := git("cat-file", "-e", oid); err == nil {
		t.Errorf("prerequisite %s still exists", oid)
	}
}

func writeMoveFixtureResponse(w http.ResponseWriter, reply *httptest.ResponseRecorder) {
	maps.Copy(w.Header(), reply.Header())
	w.WriteHeader(reply.Code)
	_, _ = w.Write(reply.Body.Bytes())
}

// IT-011. Each surface controls its own move of the same idle session.
func TestDaemonSessionMoveSurfaceParity(t *testing.T) {
	t.Parallel()
	arrived := make(chan moveWirePayload, 8)
	lab := newMoveDaemonLab(t, t.TempDir(), holdMoveFixturePrepare(t, arrived))
	id := lab.session(t, "Compare controller surfaces")
	type journalFacts struct {
		Source, Target            contract.ComputerMoveParty
		Phase, Branch, Controller string
		Attempt                   int64
	}
	facts := func(status contract.ComputerMoveStatusResponse) journalFacts {
		return journalFacts{
			status.Source,
			status.Target,
			status.Phase,
			status.Branch,
			status.Controller,
			status.Attempt,
		}
	}
	var firstStart, firstCancel journalFacts
	for _, surface := range []string{"HTTP", "CLI", "native tool"} {
		t.Run(surface, func(t *testing.T) {
			req := lab.request(id, "parity-"+surface)
			var accepted contract.StartComputerMoveResponse
			var native contract.ComputerMoveStatusResponse
			switch surface {
			case "HTTP":
				reply := lab.source.request(t, http.MethodPost, fixtureMovePath, req)
				reply.expect(t, http.StatusAccepted, "move_id")
				accepted = authJSON[contract.StartComputerMoveResponse](t, reply)
			case "CLI":
				readMoveCLI(t, lab.source.home, &accepted, id, "--to", string(lab.targetID), "--yes", "--no-wait")
			case "native tool":
				raw := invokeMoveTool(t, lab.source, "session_computer_move_start", "", "", req)
				if err := json.Unmarshal(raw, &native); err != nil {
					t.Fatal(err)
				}
				accepted = contract.StartComputerMoveResponse{
					MoveID: native.MoveID, Phase: native.Phase, StatusURL: fixtureMovePath + "/" + native.MoveID,
				}
			}
			if accepted.MoveID == "" || accepted.StatusURL != fixtureMovePath+"/"+accepted.MoveID ||
				(surface != "native tool" && accepted.Phase != "freezing") {
				t.Fatalf("start = %+v", accepted)
			}
			timedOut := time.NewTimer(30 * time.Second)
			defer timedOut.Stop()
		transfer:
			for {
				select {
				case wire := <-arrived:
					if wire.manifest.MoveID == accepted.MoveID {
						break transfer
					}
				case <-timedOut.C:
					t.Fatal("started move did not reach the target")
				}
			}
			started := lab.wait(t, accepted.MoveID, "exporting")
			if surface == "HTTP" {
				firstStart = facts(started)
			} else if facts(started) != firstStart {
				t.Fatalf("start record = %+v, HTTP = %+v", facts(started), firstStart)
			}
			if surface == "native tool" &&
				(native.Source != started.Source || native.Target.ComputerID != started.Target.ComputerID) {
				t.Fatalf("native start record = %+v, status = %+v", native, started)
			}
			var cancelled contract.CancelComputerMoveResponse
			switch surface {
			case "HTTP":
				reply := lab.source.request(t, http.MethodPost, accepted.StatusURL+"/cancel", nil)
				reply.expect(t, http.StatusOK, "aborted")
				cancelled = authJSON[contract.CancelComputerMoveResponse](t, reply)
			case "CLI":
				readMoveCLI(t, lab.source.home, &cancelled, "cancel", accepted.MoveID)
			case "native tool":
				raw := invokeMoveTool(
					t,
					lab.source,
					"session_computer_move_cancel",
					"",
					"",
					map[string]string{"move_id": accepted.MoveID},
				)
				if err := json.Unmarshal(raw, &native); err != nil {
					t.Fatal(err)
				}
				cancelled.Phase = native.Phase
			}
			if cancelled.Phase != "aborted" {
				t.Fatalf("cancel = %+v", cancelled)
			}
			stopped := lab.wait(t, accepted.MoveID, "aborted")
			if surface == "HTTP" {
				firstCancel = facts(stopped)
			} else if facts(stopped) != firstCancel {
				t.Fatalf("cancel record = %+v, HTTP = %+v", facts(stopped), firstCancel)
			}
			if surface == "native tool" && facts(native) != facts(stopped) {
				t.Fatalf("native cancel record = %+v, status = %+v", native, stopped)
			}
		})
	}
	assertMoveSourceWritable(t, lab, id)
}

func readMoveCLI(t *testing.T, home string, result any, args ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	command := append([]string{"session", "move-to-computer"}, args...)
	command = append(command, "--json")
	if code := cli.ExecuteContextInHome(t.Context(), home, command, &stdout, &stderr); code != 0 {
		t.Fatalf("move CLI %v: exit %d, stdout %s, stderr %s", args, code, &stdout, &stderr)
	}
	if err := json.Unmarshal(stdout.Bytes(), result); err != nil {
		t.Fatalf("decode move CLI output %s: %v", &stdout, err)
	}
}

// IT-005. After the source records commitment, boot is allowed to deliver only that decision.
func TestDaemonSessionMoveCommitRecovery(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	t.Run("Should activate the prepared target after controller restart", func(t *testing.T) {
		var allowActivation atomic.Bool
		lab := newMoveDaemonLab(t, root, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/activate") && !allowActivation.Load() {
					http.Error(w, "activation temporarily unavailable", http.StatusBadGateway)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		id := lab.session(t, "Recover a committed move")
		start := lab.source.uds(t, http.MethodPost, fixtureMovePath, lab.request(id, "recover"))
		start.expect(t, http.StatusAccepted, "move_id")
		accepted := authJSON[contract.StartComputerMoveResponse](t, start)
		before := lab.wait(t, accepted.MoveID, "committed")
		if before.Target.SessionID == "" {
			t.Fatal("committed move has no prepared session")
		}
		lab.source.uds(t, http.MethodPost, accepted.StatusURL+"/cancel", nil).
			expect(t, http.StatusConflict, "move_committed")
		lab.source.stop()
		allowActivation.Store(true)
		lab.source, _ = bootMoveComputer(t, lab.cloud, lab.sourceHome, daemonAccountBoot{
			direct: true, keyring: lab.sourceKeys, options: []daemon.Option{daemon.WithMoveLoopbackHTTP()},
		})
		after := lab.wait(t, accepted.MoveID, "moved")
		if after.Target.SessionID != before.Target.SessionID {
			t.Fatalf("recovery changed arrival identity from %q to %q", before.Target.SessionID, after.Target.SessionID)
		}
		lab.target.uds(t, http.MethodGet, controllerSessions+"/"+after.Target.SessionID, nil).
			expect(t, http.StatusOK, `"phase":"active"`)
	})
}

// UT-127. A controller device with sessions:operate does not gain file or terminal authority.
func TestDaemonSessionMovePeerScopes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	t.Run("Should require the file and terminal scopes on their own peer operations", func(t *testing.T) {
		lab := newMoveDaemonLab(t, root, nil)
		lab.target.uds(t, http.MethodPatch, contract.RemotePath+"/devices/"+string(lab.sourceDevice),
			map[string]any{"scopes": []string{"sessions:operate"}}).expect(t, http.StatusOK, "sessions:operate")
		waitMoveFixtureScopes(t, lab, remoteproto.ScopeSessions)
		peer := bridgeAPI(lab.targetID, fixtureMovePath+"/peer")
		const moveID = "/mv_01JF8Q2Z7K4T00000000000001"
		for _, probe := range []struct{ method, path, scope string }{
			{http.MethodPost, "/check-target", "files:write"},
			{http.MethodPost, moveID + "/admit", "terminal:operate"},
			{http.MethodPost, moveID + "/reconfirm", "terminal:operate"},
			{http.MethodPost, moveID + "/decide", "terminal:operate"},
			{http.MethodPost, moveID + "/export", "files:write"},
			{http.MethodGet, moveID + "/payload?attempt=1", "files:read"},
			{http.MethodPost, moveID + "/prepare", "files:write"},
			{http.MethodPost, moveID + "/activate", "files:write"},
			{http.MethodPost, moveID + "/abort", "files:write"},
			{http.MethodPost, moveID + "/complete", "files:write"},
		} {
			reply := lab.source.uds(t, probe.method, peer+probe.path, nil)
			reply.expect(t, http.StatusForbidden, "remote_scope_denied")
			failure := authJSON[contract.ErrorPayload](t, reply)
			if failure.Details["scope"] != probe.scope {
				t.Fatalf(
					"scope for %s %s = %q, want %q",
					probe.method,
					probe.path,
					failure.Details["scope"],
					probe.scope,
				)
			}
		}
		lab.source.uds(t, http.MethodGet, peer+moveID, nil).expect(t, http.StatusNotFound, "move_not_found")
		lab.source.uds(t, http.MethodPost, bridgeAPI(lab.targetID, fixtureMovePath), nil).
			expect(t, http.StatusForbidden, "remote_bridge_not_transitive")
		for _, path := range []string{moveID + "/confirm", "/requests/mvr_fixture/dismiss"} {
			lab.source.uds(t, http.MethodPost, bridgeAPI(lab.targetID, fixtureMovePath+path), nil).
				expect(t, http.StatusForbidden, "remote_bridge_not_transitive")
		}
		lab.target.uds(t, http.MethodPatch, contract.RemotePath+"/devices/"+string(lab.sourceDevice),
			map[string]any{"scopes": []string{"files:read"}}).expect(t, http.StatusOK, "files:read")
		waitMoveFixtureScopes(t, lab, remoteproto.ScopeFilesR)
		lab.source.uds(t, http.MethodPost, peer+"/requests/mvr_fixture/dismiss", nil).
			expect(t, http.StatusForbidden, "sessions:operate")
	})
}

func waitMoveFixtureScopes(t *testing.T, lab moveDaemonLab, want ...remoteproto.Scope) {
	t.Helper()
	matches := func(actual []remoteproto.Scope) bool {
		return slices.Equal(slices.Sorted(slices.Values(actual)), slices.Sorted(slices.Values(want)))
	}
	// The device patch returns when the cloud saves it. One clock advance runs one health check, so
	// the target must apply the new scopes first or that check still accepts the old credential.
	testutil.Eventually(t, "target applies the device scopes", 10*time.Second, func() bool {
		return slices.ContainsFunc(remoteDaemonDevices(t, lab.target), func(device contract.RemoteDeviceResponse) bool {
			return device.ID == lab.sourceDevice && matches(device.Scopes)
		})
	})
	lab.cloud.clock.Advance(3 * time.Second)
	testutil.Eventually(t, "scope update reached the active computer tunnel", 10*time.Second, func() bool {
		view := readControllerComputer(t, lab.source, lab.targetID)
		return matches(view.Scopes)
	})
}

// IT-015. The controller checkpoints the signed commit before attempting activation.
func TestDaemonSessionMoveActivatesWithSourceOffline(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name    string
		offline bool
	}{
		{"Should activate with the source offline and its key absent from Cloud", true},
		{"Should activate with the prepared key after rotation in Cloud", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			var allowActivation atomic.Bool
			activation := make(chan struct{}, 1)
			lab := newMoveDaemonLab(t, root, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/activate") && !allowActivation.Load() {
						select {
						case activation <- struct{}{}:
						default:
						}
						http.Error(w, "keep the destination prepared", http.StatusBadGateway)
						return
					}
					next.ServeHTTP(w, r)
				})
			}, moveLabOptions{remoteController: true})
			controller, _ := lab.controller(t, filepath.Join(root, "controller"), "")
			addAccountComputer(t, lab.target, lab.sourceID)
			waitComputerRoute(t, lab.target, lab.sourceID, remoteproto.RouteDirect)
			id := lab.session(t, "Activate from a stored decision")
			input := lab.request(id, "offline-source")
			input.Source.Computer = string(lab.sourceID)
			move := startFixtureMove(t, controller, input)
			waitMoveFixture(t, activation, "commit delivery")
			status := controller.uds(t, http.MethodGet, move.StatusURL, nil)
			status.expect(t, http.StatusOK, `"phase":"committed"`)
			committed := authJSON[contract.ComputerMoveStatusResponse](t, status)
			source := readMovePeer(t, controller, lab.sourceID, move.MoveID).Row
			prepared := readMovePeer(t, controller, lab.targetID, move.MoveID).Row
			if prepared.Phase != "prepared" || prepared.TargetSessionID != committed.Target.SessionID ||
				prepared.PreparedReceiptJSON == "" || prepared.PreparedReceiptJSON != source.PreparedReceiptJSON {
				t.Fatalf("commit did not bind the target's prepared receipt: %+v", prepared)
			}
			if scenario.offline {
				lab.source.stop()
				lab.directory.override(lab.sourceID, nil)
			} else {
				lab.directory.override(lab.sourceID, newMoveFixtureSigningKey(t))
			}
			before := lab.directory.requests.Load()
			allowActivation.Store(true)
			testutil.Eventually(t, "target activates from its persisted receipt and key", 20*time.Second, func() bool {
				response := lab.target.uds(t, http.MethodGet, controllerSessions+"/"+committed.Target.SessionID, nil)
				return response.StatusCode == http.StatusOK && bytes.Contains(response.body, []byte(`"phase":"active"`))
			})
			if got := lab.directory.requests.Load(); got != before {
				t.Fatalf("activation called Cloud's computer directory %d times", got-before)
			}
			active := readMovePeer(t, controller, lab.targetID, move.MoveID).Row
			if active.TargetSessionID != prepared.TargetSessionID ||
				active.PreparedReceiptJSON != prepared.PreparedReceiptJSON ||
				active.DecisionToken != source.DecisionToken ||
				active.Phase != "active" {
				t.Fatalf("active journal = %+v", active)
			}
			assertMoveContinuationOnce(t, lab, active.TargetSessionID)
		})
	}
}

// IT-015. Only preparation consults the current source signing key.
func TestDaemonSessionMoveRefusesInvalidSigningKey(t *testing.T) {
	t.Parallel()
	for _, rotate := range []bool{false, true} {
		name := "Should refuse a revoked source key before prepare"
		if rotate {
			name = "Should refuse a rotated source key before prepare"
		}
		t.Run(name, func(t *testing.T) {
			changeKey := make(chan func(), 1)
			prepared := make(chan authReply, 1)
			var changed sync.Once
			lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !strings.HasSuffix(r.URL.Path, "/prepare") {
						next.ServeHTTP(w, r)
						return
					}
					changed.Do(func() { (<-changeKey)() })
					reply := httptest.NewRecorder()
					next.ServeHTTP(reply, r)
					select {
					case prepared <- authReply{Response: reply.Result(), body: reply.Body.Bytes()}:
					default:
					}
					writeMoveFixtureResponse(w, reply)
				})
			})
			var key *remoteproto.JWK
			if rotate {
				key = newMoveFixtureSigningKey(t)
			}
			changeKey <- func() { lab.directory.override(lab.sourceID, key) }
			id := lab.session(t, "Refuse a stale signing key")
			started := startFixtureMove(t, lab.source, lab.request(id, "invalid-key"))
			waitMoveFixture(
				t,
				prepared,
				"prepare with the invalid key",
			).expect(t, http.StatusConflict, "move_source_key_invalid")
			if stopped := lab.wait(
				t,
				started.MoveID,
				"aborted",
			); stopped.Error == nil ||
				stopped.Error.Code != "move_source_key_invalid" {
				t.Fatalf("move refusal = %+v", stopped.Error)
			}
			assertMoveSourceWritable(t, lab, id)
		})
	}
}

func newMoveFixtureSigningKey(t *testing.T) *remoteproto.JWK {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := remoteproto.NewPublicJWK(public)
	if err != nil {
		t.Fatal(err)
	}
	return &key
}

// IT-013. The independent source, target and controller own their respective deadlines.
func TestDaemonSessionMoveSourceDeadline(t *testing.T) {
	t.Parallel()
	t.Run("Should resume the source at its deadline after the controller dies before setup", func(t *testing.T) {
		root := t.TempDir()
		arrived := make(chan moveWirePayload, 1)
		lab, setup := newMoveDeadlineLab(t, root, holdMoveFixturePrepare(t, arrived))
		controller, _ := lab.controller(t, filepath.Join(root, "c1"), "1m")
		observer, _ := lab.controller(t, filepath.Join(root, "c2"), "1m")
		id, move := startRemoteFixtureMove(t, lab, controller, "Restore source before setup")
		waitMoveFixture(t, arrived, "transfer before setup")
		source := readMovePeer(t, observer, lab.sourceID, move.MoveID).Row
		if source.Phase != "exporting" || !source.SetupStartedAt.IsZero() ||
			!source.DeadlineAt.Equal(lab.clock.Now().Add(time.Minute)) {
			t.Fatalf("unextended source deadline = %+v", source)
		}
		controller.stop()
		lab.clock.Advance(source.DeadlineAt.Sub(lab.clock.Now()))
		stopped := waitMovePeerPhase(t, observer, lab.sourceID, move.MoveID, "aborted").Row
		if stopped.ErrorCode != "move_timeout" || stopped.DecisionToken == "" ||
			!stopped.PhaseEnteredAt.Equal(source.DeadlineAt) {
			t.Fatalf("source did not abort at its deadline: %+v", stopped)
		}
		if _, err := os.Stat(setup.started); !os.IsNotExist(err) {
			t.Fatalf("setup ran before target preparation: %v", err)
		}
		assertMoveSourceWritable(t, lab, id)
	})

	for _, killController := range []bool{false, true} {
		name := "Should complete a move with a three-minute setup and a live controller"
		if killController {
			name = "Should retain the prepared target after losing the controller during setup"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			lab, setup := newMoveDeadlineLab(t, root, nil)
			controller, _ := lab.controller(t, filepath.Join(root, "c1"), "1m")
			observer := controller
			if killController {
				observer, _ = lab.controller(t, filepath.Join(root, "c2"), "1m")
			}
			id, move := startRemoteFixtureMove(t, lab, controller, "Wait for long setup")
			var allowance time.Time
			testutil.Eventually(t, "controller relays setup_running to the source", 30*time.Second, func() bool {
				source := readMovePeer(t, observer, lab.sourceID, move.MoveID).Row
				if source.SetupStartedAt.IsZero() {
					return false
				}
				target := readMovePeer(t, observer, lab.targetID, move.MoveID).Row
				if target.Phase != "preparing" || target.PrepareStep != "setup_running" ||
					source.SetupAllowanceMS != (5*time.Minute).Milliseconds() ||
					!source.DeadlineAt.Equal(source.SetupStartedAt.Add(6*time.Minute)) {
					t.Fatalf("setup relay or deadline: source %+v, target %+v", source, target)
				}
				if _, err := os.Stat(setup.started); err != nil {
					return false
				}
				allowance = source.DeadlineAt
				return true
			})
			if killController {
				controller.stop()
			}
			// Stretch the protocol clock while the real setup process waits at its barrier.
			lab.clock.Advance(3 * time.Minute)
			if source := readMovePeer(t, observer, lab.sourceID, move.MoveID).Row; source.Phase != "exporting" {
				t.Fatalf("source stopped waiting during setup: %+v", source)
			}
			setup.finish(t)
			if !killController {
				status := waitMoveControllerPhase(t, controller, move.MoveID, "moved")
				if status.Setup == nil || status.Setup.State != "ok" {
					t.Fatalf("move completed without successful setup: %+v", status.Setup)
				}
				return
			}
			prepared := waitMovePeerPhase(t, observer, lab.targetID, move.MoveID, "prepared").Row
			if prepared.TargetSessionID == "" || prepared.PreparedReceiptJSON == "" {
				t.Fatalf("target did not finish preparation without the controller: %+v", prepared)
			}
			assertMoveTargetHidden(t, lab, prepared.TargetSessionID)
			lab.clock.Advance(allowance.Sub(lab.clock.Now()) - time.Second)
			if source := readMovePeer(t, observer, lab.sourceID, move.MoveID).Row; source.Phase != "exporting" {
				t.Fatalf("source aborted before the extended deadline: %+v", source)
			}
			lab.clock.Advance(time.Second)
			aborted := waitMovePeerPhase(t, observer, lab.sourceID, move.MoveID, "aborted").Row
			if aborted.ErrorCode != "move_timeout" || !aborted.PhaseEnteredAt.Equal(allowance) {
				t.Fatalf("source missed the extended deadline: %+v", aborted)
			}
			if target := readMovePeer(t, observer, lab.targetID, move.MoveID).Row; target.Phase != "prepared" {
				t.Fatalf("target changed phase without receiving the signed abort: %+v", target)
			}
			assertMoveTargetHidden(t, lab, prepared.TargetSessionID)
			assertMoveSourceWritable(t, lab, id)
			observer.uds(t, http.MethodPost, move.StatusURL+"/cancel", nil).
				expect(t, http.StatusOK, `"phase":"aborted"`)
			target := waitMovePeerPhase(t, observer, lab.targetID, move.MoveID, "aborted").Row
			if target.DecisionToken != aborted.DecisionToken {
				t.Fatal("replacement controller did not deliver the recorded abort")
			}
			assertMoveTargetHidden(t, lab, prepared.TargetSessionID)
		})
	}

	t.Run("Should list an orphaned commit without writes and adopt it on controller recovery", func(t *testing.T) {
		root := t.TempDir()
		var allow, activated atomic.Bool
		var deliveries atomic.Int64
		held := make(chan struct{}, 1)
		lab := newMoveDaemonLab(t, root, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/activate") {
					next.ServeHTTP(w, r)
					return
				}
				deliveries.Add(1)
				if !allow.Load() {
					select {
					case held <- struct{}{}:
					default:
					}
					http.Error(w, "hold fixture activation", http.StatusBadGateway)
					return
				}
				reply := httptest.NewRecorder()
				next.ServeHTTP(reply, r)
				if reply.Code == http.StatusOK && !activated.CompareAndSwap(false, true) {
					t.Error("target activation was delivered more than once during takeover")
				}
				writeMoveFixtureResponse(w, reply)
			})
		}, moveLabOptions{phaseTimeout: "1m", remoteController: true, independentClock: true})
		controller, _ := lab.controller(t, filepath.Join(root, "c1"), "1m")
		c2Home := filepath.Join(root, "c2")
		replacement, keys := lab.controller(t, c2Home, "1m")
		_, move := startRemoteFixtureMove(t, lab, controller, "Recover another controller's commit")
		waitMoveFixture(t, held, "first controller's activation delivery")
		controller.stop()
		source := readMovePeer(t, replacement, lab.sourceID, move.MoveID).Row
		target := readMovePeer(t, replacement, lab.targetID, move.MoveID).Row
		if source.Phase != "committed" || target.Phase != "prepared" {
			t.Fatalf("orphaned commit: source %+v, target %+v", source, target)
		}
		lab.clock.Advance(2*time.Minute + time.Second)
		before := deliveries.Load()
		var result contract.ComputerMoveListResponse
		readMoveCLI(t, replacement.home, &result, "list", "--open")
		if len(result.Moves) != 1 || result.Moves[0].MoveID != move.MoveID || result.Moves[0].Controller != "none" ||
			result.Moves[0].Phase != "committed" {
			t.Fatalf("replacement's read-only list = %+v", result.Moves)
		}
		replacement.uds(t, http.MethodGet, move.StatusURL, nil).expect(t, http.StatusOK, `"controller":"none"`)
		afterSource := readMovePeer(t, replacement, lab.sourceID, move.MoveID).Row
		afterTarget := readMovePeer(t, replacement, lab.targetID, move.MoveID).Row
		if source != afterSource || target != afterTarget || deliveries.Load() != before {
			t.Fatal("list --open mutated a peer journal or delivered the recorded commit")
		}
		replacement.stop()
		allow.Store(true)
		replacement, _ = bootMoveComputer(t, lab.cloud, c2Home, daemonAccountBoot{
			keyring: keys,
			direct:  true,
			edit:    movePhaseEdit("1m"),
			options: []daemon.Option{daemon.WithMoveFixtureClocks(lab.clock.Now, lab.cloud.clock.Now)},
		})
		for _, peer := range []remoteproto.ComputerID{lab.sourceID, lab.targetID} {
			waitComputerRoute(t, replacement, peer, remoteproto.RouteDirect)
		}
		moved := waitMoveControllerPhase(t, replacement, move.MoveID, "moved")
		if moved.Controller != "this" || moved.Target.SessionID != target.TargetSessionID || !activated.Load() ||
			deliveries.Load() != before+1 {
			t.Fatalf("takeover result = %+v; delivery count = %d", moved, deliveries.Load()-before)
		}
		assertMoveContinuationOnce(t, lab, moved.Target.SessionID)
	})
}

type moveFixtureSetup struct{ started, release string }

func newMoveDeadlineLab(
	t *testing.T,
	root string,
	wrap func(http.Handler) http.Handler,
) (moveDaemonLab, moveFixtureSetup) {
	t.Helper()
	dir := t.TempDir()
	setup := moveFixtureSetup{started: filepath.Join(dir, "started"), release: filepath.Join(dir, "release")}
	lab := newMoveDaemonLab(
		t,
		root,
		wrap,
		moveLabOptions{phaseTimeout: "1m", remoteController: true, independentClock: true,
			targetEdit: func(editor *config.OverlayEditor) error {
				if err := editor.SetValue([]string{"worktrees", "setup_timeout"}, "5m"); err != nil {
					return err
				}
				command := fmt.Sprintf("touch %q; while [ ! -f %q ]; do sleep 0.05; done", setup.started, setup.release)
				return editor.SetValue([]string{"worktrees", "setup_command"}, command)
			},
		},
	)
	t.Cleanup(func() { _ = os.WriteFile(setup.release, nil, 0o600) })
	return lab, setup
}

func (s moveFixtureSetup) finish(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(s.release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func startRemoteFixtureMove(
	t *testing.T,
	lab moveDaemonLab,
	controller daemonAccountFixture,
	name string,
) (string, contract.StartComputerMoveResponse) {
	t.Helper()
	id := lab.session(t, name)
	input := lab.request(id, "remote-controller")
	input.Source.Computer = string(lab.sourceID)
	return id, startFixtureMove(t, controller, input)
}

func waitMovePeerPhase(
	t *testing.T,
	host daemonAccountFixture,
	computer remoteproto.ComputerID,
	id, phase string,
) sessionmove.Journal {
	t.Helper()
	var result sessionmove.Journal
	testutil.Eventually(t, "peer move phase "+phase, 30*time.Second, func() bool {
		response := host.uds(t, http.MethodGet, bridgeAPI(computer, fixtureMovePath+"/peer/"+id), nil)
		if response.StatusCode != http.StatusOK {
			return false
		}
		result = authJSON[sessionmove.Journal](t, response)
		return result.Row.Phase == phase
	})
	return result
}

func waitMoveControllerPhase(
	t *testing.T,
	host daemonAccountFixture,
	id, phase string,
) contract.ComputerMoveStatusResponse {
	t.Helper()
	return (moveDaemonLab{source: host}).wait(t, id, phase)
}

func assertMoveTargetHidden(t *testing.T, lab moveDaemonLab, id string) {
	t.Helper()
	reply := lab.target.uds(t, http.MethodGet, controllerSessions+"?all_workspaces=true", nil)
	reply.expect(t, http.StatusOK, "")
	if bytes.Contains(reply.body, []byte(id)) {
		t.Fatalf("prepared target %s is visible in the session catalog", id)
	}
}

func moveFixtureTranscriptPath(workspaceID, sessionID string) string {
	return "/api/workspaces/" + workspaceID + "/sessions/" + sessionID + "/transcript"
}

func assertMoveContinuationOnce(t *testing.T, lab moveDaemonLab, id string) {
	t.Helper()
	testutil.Eventually(t, "the target receives one continuation prompt", 15*time.Second, func() bool {
		reply := lab.target.uds(t, http.MethodGet, moveFixtureTranscriptPath(lab.targetWorkspace, id), nil)
		reply.expect(t, http.StatusOK, "")
		count := 0
		for _, entry := range authJSON[contract.SessionTranscriptResponse](t, reply).Entries {
			if entry.Message.Role == "user" &&
				slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
					return part.Type == "text" && strings.Contains(part.Text, "Check the moved changes first.")
				}) {
				count++
			}
		}
		if count > 1 {
			t.Fatalf("target %s received %d continuation prompts", id, count)
		}
		return count == 1
	})
}

// IT-007. A committed receipt remains replayable even if the operator removes the archived copy.
func assertCommittedMoveReplay(t *testing.T, lab moveDaemonLab, moveID, sessionID string) {
	t.Helper()
	addAccountComputer(t, lab.target, lab.sourceID)
	waitComputerRoute(t, lab.target, lab.sourceID, remoteproto.RouteDirect)
	fromTarget := bridgeAPI(lab.sourceID, fixtureMovePath+"/peer/"+moveID)
	journalReply := lab.target.uds(t, http.MethodGet, fromTarget, nil)
	journalReply.expect(t, http.StatusOK, moveID)
	source := authJSON[sessionmove.Journal](t, journalReply).Row
	var receipt session.MovePreparedReceipt
	if err := json.Unmarshal([]byte(source.PreparedReceiptJSON), &receipt); err != nil {
		t.Fatal(err)
	}

	sessionPath := "/api/workspaces/" + lab.sourceWorkspace + "/sessions/" + sessionID
	lab.source.uds(t, http.MethodDelete, sessionPath, nil).expect(t, http.StatusNoContent, "")
	replayed := lab.target.uds(t, http.MethodPost, fromTarget+"/decide", sessionmove.DecideRequest{
		PeerRequest:     moveFixturePeerRequest(lab.targetID),
		Decision:        "commit",
		PreparedReceipt: receipt,
	})
	replayed.expect(t, http.StatusOK, "commit")
	if result := authJSON[sessionmove.DecisionResponse](t, replayed); result.Token != source.DecisionToken {
		t.Fatal("replaying a committed move returned a different decision")
	}
	lab.source.uds(t, http.MethodGet, sessionPath, nil).expect(t, http.StatusNotFound, "")

	fromSource := bridgeAPI(lab.targetID, fixtureMovePath+"/peer/"+moveID+"/activate")
	delivery := sessionmove.DecisionDelivery{
		PeerRequest: moveFixturePeerRequest(lab.sourceID),
		Token:       source.DecisionToken,
	}
	first := lab.source.uds(t, http.MethodPost, fromSource, delivery)
	first.expect(t, http.StatusOK, receipt.SessionID)
	claims, err := remoteproto.ReadMoveDecisionHint(source.DecisionToken)
	if err != nil {
		t.Fatal(err)
	}
	_, otherKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	claims.Kid = ""
	wrong, err := remoteproto.SignMoveDecision(otherKey, claims)
	if err != nil {
		t.Fatal(err)
	}
	untrusted := delivery
	untrusted.Token = wrong
	lab.source.uds(t, http.MethodPost, fromSource, untrusted).
		expect(t, http.StatusConflict, "move_decision_invalid")
	second := lab.source.uds(t, http.MethodPost, fromSource, delivery)
	second.expect(t, http.StatusOK, receipt.SessionID)
	if authJSON[session.MoveActivationReceipt](t, first) != authJSON[session.MoveActivationReceipt](t, second) {
		t.Fatal("the target did not reuse its activation receipt")
	}
}

func moveFixturePeerRequest(controller remoteproto.ComputerID) sessionmove.PeerRequest {
	return sessionmove.PeerRequest{Protocol: remoteproto.SessionMoveProtocol, ControllerID: string(controller)}
}
