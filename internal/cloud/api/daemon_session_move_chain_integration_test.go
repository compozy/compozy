// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/testutil"
)

type returnMoveHook struct {
	checkout string
	action   string
}

func observeReturnDecision(
	hook *atomic.Pointer[returnMoveHook],
	requests *atomic.Int64,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, sessionmove.PeerPath+"/") {
				next.ServeHTTP(w, r)
				return
			}
			requests.Add(1)
			if !strings.HasSuffix(r.URL.Path, "/decide") || hook.Load() == nil {
				next.ServeHTTP(w, r)
				return
			}
			data, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
			var decision sessionmove.DecideRequest
			if err := json.Unmarshal(data, &decision); err != nil || decision.Decision != "commit" {
				next.ServeHTTP(w, r)
				return
			}
			pending := hook.Swap(nil)
			if pending == nil {
				next.ServeHTTP(w, r)
				return
			}
			cmd := exec.CommandContext(r.Context(), "git", "branch", "--show-current")
			cmd.Dir = pending.checkout
			if output, err := cmd.Output(); err != nil || len(bytes.TrimSpace(output)) != 0 {
				http.Error(w, "retained checkout was not detached at prepare", http.StatusInternalServerError)
				return
			}
			switch pending.action {
			case "abort":
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"code":"move_conflict","error":"fixture refused the commit"}`))
				return
			case "edit":
				if err := os.WriteFile(
					filepath.Join(pending.checkout, "notes.txt"),
					[]byte("changed after detach\n"),
					0o600,
				); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// IT-008. A single controller follows and drives the chain using each host's own bridge route.
func TestDaemonSessionMoveReturnChain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, action, phase, disposition, reason string
	}{
		{"Should delete the released checkout after the return activates", "", "moved", "removed", ""},
		{"Should keep changes made after detaching", "edit", "moved", "retained", "changed_after_release_preview"},
		{"Should reattach the original branch when a prepared return aborts", "abort", "aborted", "retained", "changed_after_move"},
		{"Should refuse divergent branches without detaching", "diverge", "aborted", "retained", "changed_after_move"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var edit atomic.Pointer[moveCheckoutEdit]
			var targetRequests, thirdRequests atomic.Int64
			trackTarget := func(next http.Handler) http.Handler {
				editSource := editSourceAtPrepare(&edit)(next)
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasPrefix(r.URL.Path, sessionmove.PeerPath+"/") {
						targetRequests.Add(1)
					}
					editSource.ServeHTTP(w, r)
				})
			}
			lab := newMoveDaemonLab(t, t.TempDir(), trackTarget)
			var hook atomic.Pointer[returnMoveHook]
			third, _ := startMoveComputer(t, lab.cloud, filepath.Join(t.TempDir(), "third"), true, daemonAccountBoot{
				options: []daemon.Option{
					daemon.WithMoveLoopbackHTTP(),
					daemon.WithRemoteTunnelMiddleware(observeReturnDecision(&hook, &thirdRequests)),
				},
			})
			thirdID := linkSessionComputer(t, third)
			addAccountComputer(t, lab.source, thirdID)
			waitComputerRoute(t, lab.source, thirdID, remoteproto.RouteDirect)
			thirdProject := filepath.Join(t.TempDir(), "third-project")
			runMoveGit(t, filepath.Dir(thirdProject), "clone", lab.origin.URL+fixtureMoveOriginPath, thirdProject)
			thirdWorkspace := registerOperatorWorkspace(t, third, thirdProject)

			item := lab.createSession(t, "Return chain", &contract.NewSessionWorktreeRequest{Name: "return-topic"})
			retained := fixtureMoveCheckoutPath(t, lab, item)
			branch := strings.TrimSpace(runMoveGit(t, retained, "branch", "--show-current"))
			edit.Store(&moveCheckoutEdit{path: filepath.Join(retained, "notes.txt")})
			firstRequest := lab.request(item.ID, "chain-first")
			firstRequest.Message = "Continue the first hop."
			first := startFixtureMove(t, lab.source, firstRequest)
			waitMoveCleanup(t, lab.source, first.MoveID, "retained", "changed_after_move")
			hopB := waitMoveControllerPhase(t, lab.source, first.MoveID, "moved").Target.SessionID
			waitMoveIdle(t, lab.target, lab.targetWorkspace, hopB, firstRequest.Message)

			bRequests := targetRequests.Load()
			secondRequest := chainMoveRequest(string(lab.targetID), hopB, string(thirdID))
			secondRequest.Message = "Continue the second hop."
			second := startFixtureMove(t, lab.source, secondRequest)
			hopC := waitMoveControllerPhase(t, lab.source, second.MoveID, "moved").Target.SessionID
			waitMoveIdle(t, third, thirdWorkspace, hopC, secondRequest.Message)
			if targetRequests.Load() <= bRequests || thirdRequests.Load() == 0 {
				t.Fatal("controller did not use the direct bridge to both peers for B to C")
			}
			resolve := lab.source.uds(
				t,
				http.MethodGet,
				fixtureMovePath+"/resolve?session_id="+url.QueryEscape(item.ID),
				nil,
			)
			resolve.expect(t, http.StatusOK, hopC)
			location := authJSON[contract.ComputerMoveLocation](t, resolve)
			if location.Hops != 2 || location.LastSeen || location.Location.ComputerID != string(thirdID) {
				t.Fatalf("resolved chain = %+v", location)
			}

			back := chainMoveRequest(string(thirdID), hopC, "local")
			if tc.action == "diverge" {
				addMoveFixtureCommit(t, retained, "source diverged")
				thirdItem := authJSON[contract.SessionResponse](
					t,
					third.uds(t, http.MethodGet, controllerSessions+"/"+hopC, nil),
				).Session
				thirdCheckout := fixtureMoveCheckoutPath(
					t,
					moveDaemonLab{source: third, sourceWorkspace: thirdWorkspace},
					thirdItem,
				)
				addMoveFixtureCommit(t, thirdCheckout, "incoming diverged")
			}
			reply := lab.source.uds(t, http.MethodPost, fixtureMovePath+"/preflight", back)
			reply.expect(t, http.StatusOK, "move_branch_held_by_retained_worktree")
			checked := authJSON[contract.ComputerMovePreflightResponse](t, reply).Targets[0]
			if checked.ReleasePreview == nil || checked.ReleasePreview.WorktreeID != item.WorktreeID {
				t.Fatalf("return preflight omitted retained checkout: %+v", checked)
			}
			back.ReleaseRetained = &contract.ComputerMoveReleaseInput{
				WorktreeID: checked.ReleasePreview.WorktreeID, PreviewDigest: checked.ReleasePreview.PreviewDigest,
			}
			if tc.action != "diverge" {
				hook.Store(&returnMoveHook{checkout: retained, action: tc.action})
			}
			last := startFixtureMove(t, lab.source, back)
			result := waitMoveControllerPhase(t, lab.source, last.MoveID, tc.phase)
			if tc.action == "diverge" && (result.Error == nil || result.Error.Code != "move_branch_diverged") {
				t.Fatalf("diverged return = %+v", result)
			}
			if tc.action != "diverge" && hook.Load() != nil {
				t.Fatal("return never reached the prepared decision boundary")
			}
			waitMoveCleanup(t, lab.source, first.MoveID, tc.disposition, tc.reason)
			assertRetainedCheckoutAfterReturn(t, retained, branch, tc.action)
		})
	}
}

func chainMoveRequest(source, id, target string) contract.StartComputerMoveRequest {
	return contract.StartComputerMoveRequest{
		Source: contract.ComputerMoveSourceInput{Computer: source, SessionID: id},
		Target: contract.ComputerMoveTargetInput{Computer: target},
	}
}

func waitMoveIdle(t *testing.T, host daemonAccountFixture, workspaceID, id, continuation string) {
	t.Helper()
	testutil.Eventually(t, "session settles idle after the given turn", 15*time.Second, func() bool {
		transcript := host.uds(t, http.MethodGet, moveFixtureTranscriptPath(workspaceID, id), nil)
		if transcript.StatusCode != http.StatusOK || !bytes.Contains(transcript.body, []byte(continuation)) {
			return false
		}
		reply := host.uds(t, http.MethodGet, controllerSessions+"/"+id, nil)
		return reply.StatusCode == http.StatusOK && bytes.Contains(reply.body, []byte(`"state":"active"`)) &&
			!bytes.Contains(reply.body, []byte(`"badge":"running"`))
	})
}

func assertRetainedCheckoutAfterReturn(t *testing.T, checkout, branch, action string) {
	t.Helper()
	if action == "" {
		if _, err := os.Stat(checkout); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("released worktree remains: %v", err)
		}
		return
	}
	wantBranch, wantContents := branch, "edited after capture\n"
	if action == "edit" {
		wantBranch, wantContents = "", "changed after detach\n"
	}
	testutil.Eventually(t, "checkout has the expected branch and preserved bytes", 15*time.Second, func() bool {
		cmd := exec.CommandContext(t.Context(), "git", "branch", "--show-current")
		cmd.Dir = checkout
		current, err := cmd.Output()
		raw, readErr := os.ReadFile(filepath.Join(checkout, "notes.txt"))
		return err == nil && readErr == nil && strings.TrimSpace(string(current)) == wantBranch &&
			string(raw) == wantContents
	})
}
