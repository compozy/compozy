// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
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
