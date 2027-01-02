// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/worktree"
)

// IT-010: clone and register through the target peer before admitting the source move.
func TestDaemonSessionMoveAddProject(t *testing.T) {
	t.Parallel()
	t.Run("Should require consent and move main into a newly cloned project", func(t *testing.T) {
		cloneRoot := filepath.Join(t.TempDir(), "Code")
		lab := newMoveDaemonLab(t, t.TempDir(), nil, moveLabOptions{
			targetUnregistered: true,
			targetEdit: func(editor *config.OverlayEditor) error {
				return editor.SetValue([]string{"session", "move", "clone_root"}, cloneRoot)
			},
		})
		id := lab.session(t, "Move from the default branch")
		request := lab.request(id, "missing-project")
		preflight := lab.source.uds(t, http.MethodPost, fixtureMovePath+"/preflight", request)
		preflight.expect(t, http.StatusOK, `"code":"move_project_not_found"`)
		preview := authJSON[contract.ComputerMovePreflightResponse](t, preflight)
		if preview.Eligible || len(preview.Targets) != 1 || preview.Capture == nil || preview.Capture.Branch != "main" {
			t.Fatalf("expected an absent target project and source branch main: %+v", preview)
		}
		target := preview.Targets[0]
		origin := strings.TrimSpace(runMoveGit(t, lab.sourceProject, "remote", "get-url", "origin"))
		if target.Refusal == nil || !target.Refusal.CanAddProject || target.Refusal.OriginURL != origin ||
			target.Profile == nil {
			t.Fatalf("expected clone offer for %s and a target profile: %+v", origin, target)
		}
		lab.source.uds(t, http.MethodPost, fixtureMovePath, request).
			expect(t, http.StatusConflict, "move_project_not_found")
		if _, err := os.Stat(cloneRoot); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("clone root exists before consent: %v", err)
		}

		var move contract.ComputerMoveStatusResponse
		readMoveCLI(t, lab.source.home, &move, id, "--to", string(lab.targetID), "--add-project", "--yes")
		if move.Phase != "moved" || move.TargetBranch != "main" {
			t.Fatalf("expected a completed move on main: %+v", move)
		}
		clone := filepath.Join(cloneRoot, "origin")
		if got := runMoveGit(t, clone, "branch", "--show-current"); got != "" {
			t.Fatalf("clone root still holds a branch: %q", got)
		}
		arrival := lab.target.uds(t, http.MethodGet, controllerSessions+"/"+move.Target.SessionID, nil)
		arrival.expect(t, http.StatusOK, `"phase":"active"`)
		targetSession := authJSON[contract.SessionResponse](t, arrival).Session
		workspace := lab.target.uds(t, http.MethodGet, "/api/workspaces/"+targetSession.WorkspaceID, nil)
		workspace.expect(t, http.StatusOK, "origin")
		if targetSession.ProfileID != target.Profile.ID || targetSession.WorktreeID == "" {
			t.Fatalf("arrival did not use the offered profile and a managed worktree: %+v", targetSession)
		}
		canonical, err := filepath.EvalSymlinks(clone)
		if err != nil {
			t.Fatal(err)
		}
		if got := authJSON[contract.WorkspaceResponse](t, workspace).Workspace.RootDir; got != canonical {
			t.Fatalf("registered workspace root = %q, want %q", got, canonical)
		}
	})

	t.Run("Should use a derived branch when an existing project root holds main", func(t *testing.T) {
		lab := newMoveDaemonLab(t, t.TempDir(), nil)
		id := lab.session(t, "Move into an existing project")
		request := lab.request(id, "existing-project")
		request.AddProject = true
		preflight := lab.source.uds(t, http.MethodPost, fixtureMovePath+"/preflight", request)
		preflight.expect(t, http.StatusOK, `"eligible":true`)
		target := authJSON[contract.ComputerMovePreflightResponse](t, preflight).Targets[0]
		if target.Branch == nil || target.Profile == nil {
			t.Fatalf("preflight did not bind the branch and profile: %+v", target)
		}
		request.Target.Profile = target.Profile.ID
		raw := invokeMoveTool(t, lab.source, "session_computer_move_start", "", "", request)
		var start contract.StartComputerMoveResponse
		if err := json.Unmarshal(raw, &start); err != nil || start.MoveID == "" {
			t.Fatalf("start via native tool = %s, %v", raw, err)
		}
		move := lab.wait(t, start.MoveID, "moved")
		if !regexp.MustCompile(`^main-moved-[0-9a-f]{4}$`).MatchString(target.Branch.TargetName) ||
			move.TargetBranch != target.Branch.TargetName {
			t.Fatalf("preflight branch = %q, imported branch = %q", target.Branch.TargetName, move.TargetBranch)
		}
		if branch := strings.TrimSpace(runMoveGit(t, lab.targetProject, "branch", "--show-current")); branch != "main" {
			t.Fatalf("existing root branch = %q, want main", branch)
		}
	})
}

func TestDaemonAddComputerProject(t *testing.T) {
	t.Parallel()
	t.Run("Should clone once across a slow CLI request, concurrent HTTP and UDS replay [IT-014]", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "Code")
		lab := newMoveDaemonLab(t, t.TempDir(), nil, projectLabOptions(root))
		preferPlacementTarget(t, &lab)
		lab.source.uds(t, http.MethodPatch, computerAPI(lab.targetID), contract.PatchComputerRequest{Weight: new(50)}).
			expect(t, 200, `"load_balancing_weight":50`)
		done := startSlowProjectClone(t, &lab)
		path := computerAPI(lab.targetID) + "/projects"
		req := contract.AddComputerProjectRequest{WorkspaceID: lab.sourceWorkspace}
		lab.source.uds(t, http.MethodPost, path, map[string]string{
			"workspace_id": lab.sourceWorkspace, "origin_url": "https://example.test/org/repo.git",
		}).expect(t, http.StatusBadRequest, "invalid_computer_request")
		client := *lab.source.httpClient
		client.Timeout = 90 * time.Second
		concurrent := accountDaemonRequest(t, &client, http.MethodPost, lab.source.httpBase+path, req)
		concurrent.expect(t, http.StatusOK, `"created":false`)
		cli := testutil.Receive(t, "the CLI kept its connection", 30*time.Second, done)
		var added contract.AddComputerProjectResponse
		if err := json.Unmarshal(
			[]byte(cli.out),
			&added,
		); err != nil || cli.code != 0 || added.Created == nil || !*added.Created ||
			added.Missing == nil || added.Preference != 50 ||
			added.WorkspaceID == "" {
			t.Fatalf("CLI exit %d, response %s, stderr %s, error %v", cli.code, cli.out, cli.stderr, err)
		}
		replay := lab.source.uds(t, http.MethodPost, path, req)
		replay.expect(t, http.StatusOK, `"created":false`)
		for _, reply := range []authReply{concurrent, replay} {
			existing := authJSON[contract.AddComputerProjectResponse](t, reply)
			if existing.WorkspaceID != added.WorkspaceID || existing.Path != added.Path || existing.Preference != 50 {
				t.Fatalf("repeated project = %+v, first = %+v", existing, added)
			}
		}
		assertAddedProject(t, &lab, root, added.WorkspaceID)
	})
	t.Run("Should publish a proved checkout beside an empty move transaction [IT-014]", interruptedProjectMove)
	t.Run("Should reuse the registered checkout after a lost response [IT-014]", lostProjectResponse)
	t.Run("Should name each missing device permission [IT-014]", func(t *testing.T) {
		t.Parallel()
		lab := newMoveDaemonLab(t, t.TempDir(), nil)
		for _, tc := range []struct {
			scopes  []remoteproto.Scope
			missing remoteproto.Scope
		}{
			{[]remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeSettings}, remoteproto.ScopeFilesW},
			{[]remoteproto.Scope{remoteproto.ScopeSessions}, remoteproto.ScopeSettings},
			{[]remoteproto.Scope{remoteproto.ScopeFilesR}, remoteproto.ScopeSessions},
		} {
			lab.target.uds(t, http.MethodPatch, contract.RemotePath+"/devices/"+string(lab.sourceDevice),
				map[string]any{"scopes": tc.scopes}).expect(t, http.StatusOK, string(tc.scopes[0]))
			waitMoveFixtureScopes(t, lab, tc.scopes...)
			reply := lab.source.uds(
				t,
				http.MethodPost,
				computerAPI(lab.targetID)+"/projects",
				contract.AddComputerProjectRequest{WorkspaceID: lab.sourceWorkspace},
			)
			reply.expect(t, http.StatusForbidden, "remote_scope_denied")
			if !strings.Contains(authJSON[contract.ErrorPayload](t, reply).Error, string(tc.missing)) {
				t.Fatalf("permission error = %s", reply.body)
			}
		}
	})
}

type addProjectCLIReply struct {
	code        int
	out, stderr string
}

func startSlowProjectClone(t *testing.T, lab *moveDaemonLab) <-chan addProjectCLIReply {
	t.Helper()
	started := make(chan struct{})
	var delayed atomic.Bool
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !delayed.Swap(true) {
			close(started)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(40 * time.Second):
			}
		}
		lab.origin.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(slow.Close)
	runMoveGit(t, lab.sourceProject, "remote", "set-url", "origin", slow.URL+fixtureMoveOriginPath)
	done := make(chan addProjectCLIReply, 1)
	go func() {
		code, out, stderr := runAccountFixtureCLI(
			t,
			lab.source.home,
			"computer",
			"add-project",
			string(lab.targetID),
			"--workspace",
			lab.sourceWorkspace,
			"-o",
			"json",
		)
		done <- addProjectCLIReply{code, out, stderr}
	}()
	testutil.Receive(t, "the target started the clone", 30*time.Second, started)
	return done
}

func assertAddedProject(t *testing.T, lab *moveDaemonLab, root, workspaceID string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "origin" {
		t.Fatalf("clone root = %v, %v", entries, err)
	}
	projects := lab.target.uds(t, http.MethodGet, "/api/workspaces", nil)
	projects.expect(t, 200, workspaceID)
	if rows := authJSON[contract.WorkspacesResponse](t, projects).Workspaces; len(rows) != 1 {
		t.Fatalf("registered projects = %v", rows)
	}
	preview := lab.source.uds(
		t,
		http.MethodPost,
		contract.ComputersPath+"/placement",
		contract.ComputerPlacementRequest{
			Workspace:        lab.sourceWorkspace,
			AgentName:        computerFixtureAgent,
			PlacementRuntime: &contract.PlacementRuntime{Provider: acpmock.ProviderName},
		},
	)
	preview.expect(t, 200, string(lab.targetID))
	candidates := authJSON[contract.ComputerPlacementResponse](t, preview).Candidates
	if !slices.ContainsFunc(candidates, func(item contract.ComputerPlacementCandidate) bool {
		return item.ComputerID == lab.targetID && (item.State == "available" || item.State == "selected")
	}) {
		t.Fatalf("placement after clone = %+v", candidates)
	}
}

func projectLabOptions(root string) moveLabOptions {
	options := placementLabOptions()
	options.targetUnregistered = true
	options.targetEdit = func(editor *config.OverlayEditor) error {
		return editor.SetValue([]string{"session", "move", "clone_root"}, root)
	}
	return options
}

func interruptedProjectMove(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lab := newMoveDaemonLab(t, t.TempDir(), nil, projectLabOptions(root))
	preferPlacementTarget(t, &lab)
	key, err := worktree.NormalizeRepoKey(lab.origin.URL + fixtureMoveOriginPath)
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(root, ".compozy-clone-interrupted")
	if err := os.MkdirAll(filepath.Join(stage, ".compozy-move-empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stage, "origin")
	runMoveGit(t, root, "clone", lab.origin.URL+fixtureMoveOriginPath, path)
	runMoveGit(t, path, "switch", "--detach")
	for _, dir := range []string{stage, filepath.Join(path, ".git")} {
		if err := os.WriteFile(filepath.Join(dir, "compozy-clone-id"), []byte("interrupted"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	db := openAccountFixtureDB(t, lab.target.home)
	defer func() {
		if err := db.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	row := store.ProjectClone{CloneID: "interrupted", RepositoryKey: key, StagingPath: stage}
	if err := db.StartProjectClone(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	row.FinalPath = filepath.Join(root, "origin")
	if err := db.CompleteProjectClone(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	lab.origin.Close()
	result := lab.source.uds(t, http.MethodPost, computerAPI(lab.targetID)+"/projects",
		contract.AddComputerProjectRequest{WorkspaceID: lab.sourceWorkspace})
	result.expect(t, http.StatusOK, `"created":false`)
	assertAddedProject(t, &lab, root, authJSON[contract.AddComputerProjectResponse](t, result).WorkspaceID)
}

func lostProjectResponse(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "Code")
	var lost atomic.Bool
	wrap := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != fixtureMovePath+"/peer/add-project" || lost.Swap(true) {
				next.ServeHTTP(w, r)
				return
			}
			res := httptest.NewRecorder()
			next.ServeHTTP(res, r)
			if res.Code != http.StatusOK {
				t.Errorf("target clone status = %d", res.Code)
			}
			w.WriteHeader(http.StatusBadGateway)
		})
	}
	lab := newMoveDaemonLab(t, t.TempDir(), wrap, projectLabOptions(root))
	preferPlacementTarget(t, &lab)
	path := computerAPI(lab.targetID) + "/projects"
	req := contract.AddComputerProjectRequest{WorkspaceID: lab.sourceWorkspace}
	first := lab.source.uds(t, http.MethodPost, path, req)
	if !lost.Load() || first.StatusCode != http.StatusBadGateway {
		t.Fatalf("lost response status = %d", first.StatusCode)
	}
	retry := lab.source.uds(t, http.MethodPost, path, req)
	retry.expect(t, http.StatusOK, `"created":false`)
	assertAddedProject(t, &lab, root, authJSON[contract.AddComputerProjectResponse](t, retry).WorkspaceID)
}
