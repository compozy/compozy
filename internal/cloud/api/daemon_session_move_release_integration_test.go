// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
)

type moveCheckoutEdit struct{ path string }

func editSourceAtPrepare(edit *atomic.Pointer[moveCheckoutEdit]) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/prepare") {
				if pending := edit.Swap(nil); pending != nil {
					if err := os.WriteFile(pending.path, []byte("edited after capture\n"), 0o600); err != nil {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func fixtureMoveCheckoutPath(t *testing.T, lab moveDaemonLab, item contract.SessionPayload) string {
	t.Helper()
	reply := lab.source.uds(t, http.MethodGet,
		"/api/workspaces/"+lab.sourceWorkspace+"/worktrees/"+item.WorktreeID, nil)
	reply.expect(t, http.StatusOK, item.WorktreeID)
	return authJSON[contract.WorktreeResponse](t, reply).Worktree.Path
}

func fixtureReleasePreview(t *testing.T, host daemonAccountFixture, path string) contract.ReleaseCheckoutPreview {
	t.Helper()
	reply := host.uds(t, http.MethodGet, path+"/preview", nil)
	reply.expect(t, http.StatusOK, "preview_digest")
	return authJSON[contract.ReleaseCheckoutPreview](t, reply)
}

func writeMoveFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setMoveReleaseScopes(
	t *testing.T, lab moveDaemonLab, controller daemonAccountFixture, deviceID string, scopes ...remoteproto.Scope,
) {
	t.Helper()
	lab.target.uds(t, http.MethodPatch, contract.AccountDevicesPath+"/"+deviceID, remoteproto.AccountDevicePatch{
		Scopes: map[remoteproto.ComputerID][]remoteproto.Scope{lab.sourceID: scopes},
	}).expect(t, http.StatusOK, deviceID)
	want := slices.Sorted(slices.Values(scopes))
	testutil.Eventually(t, "source observes the new checkout release scopes", 10*time.Second, func() bool {
		return slices.ContainsFunc(remoteDaemonDevices(t, lab.source), func(device contract.RemoteDeviceResponse) bool {
			return string(device.ID) == deviceID && slices.Equal(device.Scopes, want)
		})
	})
	// Reconnect after the host applies the grant so the controller mints a credential for that grant.
	for _, enabled := range []bool{false, true} {
		controller.uds(t, http.MethodPatch, computerAPI(lab.sourceID), contract.PatchComputerRequest{
			Enabled: new(enabled),
		}).expect(t, http.StatusOK, string(lab.sourceID))
	}
	testutil.Eventually(t, "controller reconnects with the new checkout release scopes", 10*time.Second, func() bool {
		view := readControllerComputer(t, controller, lab.sourceID)
		return view.RouteInUse != nil && view.RouteInUse.Kind == remoteproto.RouteDirect &&
			slices.Equal(view.Scopes, want)
	})
}

// IT-006. Real capture and release across the local API, CLI, native tools and a scoped device.
func TestDaemonSessionMoveReleaseCheckout(t *testing.T) {
	t.Parallel()
	t.Run("Should recheck reviewed files and honor the remote device scopes", func(t *testing.T) {
		var edit atomic.Pointer[moveCheckoutEdit]
		lab := newMoveDaemonLab(t, t.TempDir(), editSourceAtPrepare(&edit))
		item := lab.createSession(
			t,
			"Retain checkout after capture",
			&contract.NewSessionWorktreeRequest{Name: "retained-release"},
		)
		checkout := fixtureMoveCheckoutPath(t, lab, item)
		writeMoveFixtureFile(t, filepath.Join(checkout, ".gitignore"), ".env.local\n")
		branch := strings.TrimSpace(runMoveGit(t, checkout, "branch", "--show-current"))
		edit.Store(&moveCheckoutEdit{path: filepath.Join(checkout, "notes.txt")})
		start := startFixtureMove(t, lab.source, lab.request(item.ID, "release"))
		waitMoveCleanup(t, lab.source, start.MoveID, "retained", "changed_after_move")

		path := controllerSessions + "/" + item.ID + "/release-checkout"
		initial := fixtureReleasePreview(t, lab.source, path)
		if initial.DifferingCount != 1 || initial.DifferingFiles[0].Path != "notes.txt" {
			t.Fatalf("initial preview = %+v", initial)
		}
		raw := invokeMoveTool(
			t,
			lab.source,
			"session_computer_move_release_checkout",
			"",
			"",
			map[string]string{"session_id": item.ID},
		)
		var native contract.ReleaseCheckoutPreview
		if err := json.Unmarshal(raw, &native); err != nil || !reflect.DeepEqual(initial, native) {
			t.Fatalf("HTTP and native preview differ: %+v, %v", native, err)
		}
		writeMoveFixtureFile(t, filepath.Join(checkout, "notes.txt"), "edited after preview\n")
		lab.source.uds(t, http.MethodPost, path, contract.ReleaseCheckoutRequest{PreviewDigest: initial.PreviewDigest}).
			expect(t, http.StatusConflict, "release_preview_stale")
		latest := fixtureReleasePreview(t, lab.source, path)
		writeMoveFixtureFile(t, filepath.Join(checkout, ".env.local"), "ignored after preview\n")
		lab.source.uds(t, http.MethodPost, path, contract.ReleaseCheckoutRequest{PreviewDigest: latest.PreviewDigest}).
			expect(t, http.StatusConflict, "release_preview_stale")

		controller, _ := lab.controller(t, filepath.Join(t.TempDir(), "controller"), "")
		remote := bridgeAPI(lab.sourceID, path)
		remotePreview := fixtureReleasePreview(t, controller, remote)
		var stdout, stderr bytes.Buffer
		args := []string{
			"session",
			"release-checkout",
			item.ID,
			"--computer",
			string(lab.sourceID),
			"--preview",
			"--json",
		}
		if code := cli.ExecuteContextInHome(t.Context(), controller.home, args, &stdout, &stderr); code != 0 {
			t.Fatalf("release preview exit %d: %s", code, &stderr)
		}
		var fromCLI contract.ReleaseCheckoutPreview
		if err := json.Unmarshal(stdout.Bytes(), &fromCLI); err != nil || !reflect.DeepEqual(remotePreview, fromCLI) {
			t.Fatalf("CLI and HTTP preview differ: %+v, %v", fromCLI, err)
		}
		status := authJSON[contract.AccountStatusResponse](
			t,
			controller.uds(t, http.MethodGet, contract.AccountPath, nil),
		)
		setMoveReleaseScopes(t, lab, controller, status.Device.ID, remoteproto.ScopeFilesR, remoteproto.ScopeSessions)
		controller.uds(t, http.MethodPost, remote, contract.ReleaseCheckoutRequest{PreviewDigest: "different"}).
			expect(t, http.StatusForbidden, "remote_scope_denied")
		remotePreview = fixtureReleasePreview(t, controller, remote)
		toolInput, err := json.Marshal(map[string]string{"session_id": item.ID})
		if err != nil {
			t.Fatal(err)
		}
		remoteTool := "/api/tools/compozy__session_computer_move_release_checkout/invoke"
		controller.uds(t, http.MethodPost, bridgeAPI(lab.sourceID, remoteTool), contract.ToolInvokeRequest{Input: toolInput}).
			expect(t, http.StatusForbidden, "remote_scope_denied")

		setMoveReleaseScopes(
			t,
			lab,
			controller,
			status.Device.ID,
			remoteproto.ScopeFilesR,
			remoteproto.ScopeFilesW,
			remoteproto.ScopeSessions,
		)
		controller.uds(t, http.MethodPost, remote, contract.ReleaseCheckoutRequest{PreviewDigest: "different"}).
			expect(t, http.StatusConflict, "release_preview_stale")
		reply := controller.uds(
			t,
			http.MethodPost,
			remote,
			contract.ReleaseCheckoutRequest{PreviewDigest: remotePreview.PreviewDigest},
		)
		reply.expect(t, http.StatusOK, "notes.txt")
		result := authJSON[contract.ReleaseCheckoutResponse](t, reply)
		if !result.Removed || result.Path != checkout ||
			!reflect.DeepEqual(result.DifferingFiles, []string{"notes.txt"}) {
			t.Fatalf("release result = %+v", result)
		}
		if _, err := os.Stat(checkout); !os.IsNotExist(err) {
			t.Fatalf("released worktree still exists: %v", err)
		}
		runMoveGit(t, lab.sourceProject, "show-ref", "--verify", "refs/heads/"+branch)

		for _, surface := range []string{"CLI", "native"} {
			item := lab.createSession(
				t,
				"Release through "+surface,
				&contract.NewSessionWorktreeRequest{Name: "release-" + strings.ToLower(surface)},
			)
			kept := fixtureMoveCheckoutPath(t, lab, item)
			edit.Store(&moveCheckoutEdit{path: filepath.Join(kept, "notes.txt")})
			start := startFixtureMove(t, lab.source, lab.request(item.ID, "release-parity-"+surface))
			waitMoveCleanup(t, lab.source, start.MoveID, "retained", "changed_after_move")
			path := bridgeAPI(lab.sourceID, controllerSessions+"/"+item.ID+"/release-checkout")
			preview := fixtureReleasePreview(t, controller, path)
			var raw []byte
			switch surface {
			case "CLI":
				stdout.Reset()
				stderr.Reset()
				args := []string{
					"session",
					"release-checkout",
					item.ID,
					"--computer",
					string(lab.sourceID),
					"--yes",
					"--json",
				}
				if code := cli.ExecuteContextInHome(t.Context(), controller.home, args, &stdout, &stderr); code != 0 {
					t.Fatalf("release exit %d: %s", code, &stderr)
				}
				raw = stdout.Bytes()
			case "native":
				raw = invokeMoveTool(t, controller, "session_computer_move_release_checkout", "", "", map[string]string{
					"session_id": item.ID, "computer": string(lab.sourceID), "preview_digest": preview.PreviewDigest,
				})
			}
			want := contract.ReleaseCheckoutResponse{
				Removed:        result.Removed,
				Path:           kept,
				DifferingFiles: result.DifferingFiles,
			}
			var got contract.ReleaseCheckoutResponse
			if err := json.Unmarshal(raw, &got); err != nil || !reflect.DeepEqual(want, got) {
				t.Fatalf("%s result = %+v, want %+v: %v", surface, got, want, err)
			}
		}
	})

	t.Run("Should preserve a workspace-root checkout", func(t *testing.T) {
		lab := newMoveDaemonLab(t, t.TempDir(), nil)
		id := lab.session(t, "Move from the project root")
		path := filepath.Join(lab.sourceProject, "notes.txt")
		writeMoveFixtureFile(t, path, "workspace root edit\n")
		started := startFixtureMove(t, lab.source, lab.request(id, "workspace-root"))
		waitMoveCleanup(t, lab.source, started.MoveID, "none", "")
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != "workspace root edit\n" {
			t.Fatalf("workspace root changed: %q, %v", raw, err)
		}
	})
}

func waitMoveCleanup(t *testing.T, host daemonAccountFixture, id, disposition, reason string) {
	t.Helper()
	testutil.Eventually(t, "source worktree "+disposition+" "+reason, 30*time.Second, func() bool {
		reply := host.uds(t, http.MethodGet, fixtureMovePath+"/"+id, nil)
		reply.expect(t, http.StatusOK, id)
		got := authJSON[contract.ComputerMoveStatusResponse](t, reply)
		if got.Phase == "aborted" {
			t.Fatalf("move aborted: %s", reply.body)
		}
		return got.Phase == "moved" && got.SourceWorktree != nil &&
			got.SourceWorktree.Disposition == disposition && got.SourceWorktree.Reason == reason
	})
}
