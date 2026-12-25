//go:build integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

type checkpointCommandClient struct {
	DaemonClient
	sessionCheckpointClient
}

func rewindDaemonDeps(t *testing.T, handler http.HandlerFunc) commandDeps {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/sessions/sess-1" && r.Method == http.MethodGet {
			if _, err := io.WriteString(w, `{"session":{"id":"sess-1","workspace_id":"ws-1"}}`); err != nil {
				t.Error(err)
			}
			return
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			r.URL.Host, r.URL.Scheme = target.Host, target.Scheme
			return server.Client().Transport.RoundTrip(r)
		})},
	}
	return newTestDeps(t, checkpointCommandClient{c, c})
}

func TestCheckpointCommands(t *testing.T) {
	t.Parallel()
	const path = "/api/workspaces/ws-1/sessions/sess-1"
	const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, format := range []string{"json", "human", "toon"} {
		t.Run("Should distinguish acknowledged records and pending refs in "+format, func(t *testing.T) {
			t.Parallel()
			deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
				var req contract.CheckoutRewindRecoverRequest
				if r.Method != http.MethodPost || r.URL.Path != "/api/workspaces/ws-1/checkpoints/recover" ||
					json.NewDecoder(r.Body).Decode(&req) != nil || req.CheckoutRoot != "/workspace" ||
					!req.Acknowledge || req.RecoveryToken != token {
					t.Errorf("unexpected recovery request = %s %v %+v", r.Method, r.URL, req)
				}
				if err := json.NewEncoder(w).Encode(contract.CheckoutRewindRecoverResponse{
					Recovered:               true,
					CheckoutRoot:            "/workspace",
					AcknowledgedRecords:     3,
					AcknowledgedRecoveryIDs: []string{"rec-a", "rec-b", "rec-c"},
					UnpinnedRefs:            1,
					PendingCleanupRefs:      2,
				}); err != nil {
					t.Error(err)
				}
			})
			stdout, _, err := executeRootCommand(t, deps, "session", "checkpoints", "recover",
				"--workspace", "ws-1", "--checkout-root", "/workspace", "--recovery-token", token,
				"--acknowledge", "-o", format)
			if err != nil || !strings.Contains(stdout, "/workspace") {
				t.Fatalf("recovery = %q, %v", stdout, err)
			}
			labels := []string{"acknowledged_records", "unpinned_refs", "pending_cleanup_refs"}
			if format == "human" {
				labels = []string{"Acknowledged records", "Released refs", "Refs pending cleanup"}
			}
			for _, field := range append(labels, "1", "2", "3", "rec-a", "rec-b", "rec-c") {
				if !strings.Contains(stdout, field) {
					t.Fatalf("missing %q in %q", field, stdout)
				}
			}
		})
		t.Run("Should show the inspected recovery token in "+format, func(t *testing.T) {
			t.Parallel()
			deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case path + "/rewind/preview":
					if err := json.NewEncoder(w).Encode(contract.SessionRewindPreviewResponse{
						TargetMessageID: "msg-1", FileRestoreIneligibleReason: "recovery_incomplete",
						RecoveryCheckoutRoot: "/workspace", RecoveryToken: token,
					}); err != nil {
						t.Error(err)
					}
					return
				case path + "/rewind", "/api/workspaces/ws-1/checkpoints/recover":
					code := "rewind_recovery_incomplete"
					if r.URL.Path != path+"/rewind" {
						code = "rewind_plan_changed"
					}
					w.WriteHeader(http.StatusConflict)
					if err := json.NewEncoder(w).Encode(contract.ErrorPayload{
						Code: code, Error: "Inspect the checkout.",
						Details: map[string]string{"recovery_checkout_root": "/workspace", "recovery_token": token},
					}); err != nil {
						t.Error(err)
					}
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			})
			base := []string{"session", "rewind", "sess-1", "--message-id", "msg-1", "-o", format}
			stdout, _, err := executeRootCommand(t, deps, append(base, "--preview")...)
			if err != nil || !strings.Contains(stdout, token) || !strings.Contains(stdout, "/workspace") ||
				(format == "human" && !strings.Contains(stdout, "--recovery-token "+token)) {
				t.Fatalf("blocked preview = %s, %v", stdout, err)
			}
			for _, args := range [][]string{
				append(base, "--expected-epoch", "0", "--expected-generation", "1", "--expected-max-sequence", "1",
					"--restore-files", "--restore-plan-digest", "sha256:plan", "--idempotency-key", "retry"),
				{"session", "checkpoints", "recover", "--workspace", "ws-1", "--checkout-root", "/workspace",
					"--recovery-token", "old", "--acknowledge", "-o", format},
			} {
				code, _, stderr := executeRootCommandWithExit(t, deps, args...)
				if code == 0 || !strings.Contains(stderr, token) || !strings.Contains(stderr, "/workspace") ||
					(format == "human" && !strings.Contains(stderr, "--recovery-token "+token)) {
					t.Fatalf("recovery error = %d %q", code, stderr)
				}
			}
		})
		t.Run("Should search full prompts and print "+format, func(t *testing.T) {
			t.Parallel()
			deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.Method != http.MethodGet || r.URL.Path != path+"/checkpoints" || q.Get("q") != "needle & text" ||
					q.Get("limit") != "3" ||
					q.Get("cursor") != "page1" {
					t.Errorf("request = %v", r.URL)
				}
				if _, err := io.WriteString(
					w,
					`{"session_id":"sess-1","next_cursor":"page2","checkpoints":[{"message_id":"msg-1","checkpoint_index":1,"attachment_count":1,"file_state":"ready"}]}`,
				); err != nil {
					t.Error(err)
				}
			})
			stdout, _, err := executeRootCommand(
				t,
				deps,
				"session",
				"checkpoints",
				"sess-1",
				"--query",
				"needle & text",
				"--limit",
				"3",
				"--cursor",
				"page1",
				"-o",
				format,
			)
			if err != nil || !strings.Contains(stdout, "msg-1") || !strings.Contains(stdout, "page2") {
				t.Fatalf("output = %s, %v", stdout, err)
			}
			if format == "human" && !strings.Contains(stdout, "[1 attachment]") {
				t.Fatal(stdout)
			}
			if format == "json" && !json.Valid([]byte(stdout)) {
				t.Fatal(stdout)
			}
		})
	}
	t.Run("Should bind the preview to one retry key and preserve stale fence errors", func(t *testing.T) {
		t.Parallel()
		var commits atomic.Int32
		deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			switch r.URL.Path {
			case path + "/rewind/preview":
				var req contract.SessionRewindPreviewRequest
				if err := json.NewDecoder(r.Body).
					Decode(&req); err != nil || req.MessageID != "msg-1" ||
					req.FilesLimit != 200 {
					t.Errorf("preview = %+v, %v", req, err)
				}
				if _, err := io.WriteString(
					w,
					`{"target_message_id":"msg-1","transcript_epoch":0,"generation":8,"max_sequence":42,"active_turn_id":"turn-1","active_turn_running":true,"file_restore_eligible":true,"restore_plan_digest":"sha256:abc"}`,
				); err != nil {
					t.Error(err)
				}
			case path + "/rewind":
				var req SessionRewindRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if req.ExpectedMaxSequence != nil && *req.ExpectedMaxSequence == 41 {
					w.WriteHeader(http.StatusConflict)
					if _, err := io.WriteString(
						w,
						`{"code":"rewind_fence_conflict","error":"The transcript changed."}`,
					); err != nil {
						t.Error(err)
					}
					return
				}
				if !req.RestoreFiles || !req.StopIfRunning || req.ExpectedTurnID != "turn-1" ||
					req.ExpectedRestorePlanDigest != "sha256:abc" ||
					req.IdempotencyKey != "key-1" ||
					req.ExpectedEpoch == nil ||
					*req.ExpectedEpoch != 0 ||
					req.ExpectedGeneration == nil ||
					*req.ExpectedGeneration != 8 ||
					req.ExpectedMaxSequence == nil ||
					*req.ExpectedMaxSequence != 42 {
					t.Errorf("request = %+v", req)
				}
				if _, err := fmt.Fprintf(
					w,
					`{"session":{"id":"sess-1"},"rewind":{"replayed":%t,"files_restored":true}}`,
					commits.Add(1) > 1,
				); err != nil {
					t.Error(err)
				}
			default:
				t.Errorf("path = %s", r.URL.Path)
			}
		})
		base := []string{"session", "rewind", "sess-1", "--message-id", "msg-1", "-o", "json"}
		stdout, _, err := executeRootCommand(
			t,
			deps,
			append(base, "--preview", "--restore-files", "--stop-if-running")...)
		if err != nil || !strings.Contains(stdout, "sha256:abc") || commits.Load() != 0 {
			t.Fatalf("preview = %s, %v", stdout, err)
		}
		args := append(
			base,
			"--restore-files",
			"--stop-if-running",
			"--expected-turn-id",
			"turn-1",
			"--restore-plan-digest",
			"sha256:abc",
			"--idempotency-key",
			"key-1",
			"--expected-epoch",
			"0",
			"--expected-generation",
			"8",
			"--expected-max-sequence",
			"42",
		)
		for i := range 2 {
			stdout, _, err = executeRootCommand(t, deps, args...)
			var result SessionRewindRecord
			if err != nil || json.Unmarshal([]byte(stdout), &result) != nil || !result.Rewind.FilesRestored ||
				result.Rewind.Replayed != (i == 1) {
				t.Fatalf("commit = %s, %v", stdout, err)
			}
		}
		_, _, err = executeRootCommand(
			t,
			deps,
			append(base, "--expected-epoch", "0", "--expected-generation", "8", "--expected-max-sequence", "41")...)
		if err == nil || commits.Load() != 2 {
			t.Fatalf("stale fence = %v, commits = %d", err, commits.Load())
		}
	})
	t.Run("Should omit stop flags for an idle preview and preserve the exact retry", func(t *testing.T) {
		t.Parallel()
		requests := make(chan SessionRewindRequest, 2)
		deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case path + "/rewind/preview":
				if err := json.NewEncoder(w).Encode(contract.SessionRewindPreviewResponse{
					TargetMessageID: "msg-1", Generation: 8, MaxSequence: 42,
					FileRestoreEligible: true, RestorePlanDigest: "sha256:abc",
				}); err != nil {
					t.Error(err)
				}
			case path + "/rewind":
				var req SessionRewindRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				select {
				case requests <- req:
				default:
					t.Error("unexpected additional rewind")
				}
				if err := json.NewEncoder(w).Encode(SessionRewindRecord{
					Rewind: contract.SessionConversationRewindPayload{FilesRestored: true},
				}); err != nil {
					t.Error(err)
				}
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		})
		deps.inputIsTerminal = func(io.Reader) bool { return true }
		cmd := newRootCommand(deps)
		var prompt, receipt bytes.Buffer
		cmd.SetErr(&prompt)
		cmd.SetOut(&receipt)
		cmd.SetIn(strings.NewReader("y\n"))
		base := []string{"session", "rewind", "sess-1", "--message-id", "msg-1"}
		cmd.SetArgs(append(base, "--restore-files", "--stop-if-running"))
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(prompt.String(), "--stop-if-running") ||
			!strings.Contains(receipt.String(), "details unavailable") {
			t.Fatalf("confirmation = %q, receipt = %q", prompt.String(), receipt.String())
		}
		_, flags, found := strings.Cut(prompt.String(), "--expected-epoch")
		flags, _, _ = strings.Cut(flags, "Apply this rewind?")
		if !found || !strings.Contains(flags, "--idempotency-key") {
			t.Fatalf("missing retry flags in %q", prompt.String())
		}
		retry := append(base, strings.Fields("--expected-epoch"+flags)...)
		if _, _, err := executeRootCommand(t, deps, retry...); err != nil || len(requests) != 2 {
			t.Fatalf("retry = %v, commits = %d", err, len(requests))
		}
		first, second := <-requests, <-requests
		if first.StopIfRunning || first.ExpectedTurnID != "" || !reflect.DeepEqual(first, second) {
			t.Fatalf("requests differ from the confirmed plan: %+v and %+v", first, second)
		}
	})
	t.Run("Should show the complete interactive plan before accepting consent", func(t *testing.T) {
		t.Parallel()
		var pages atomic.Int32
		deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path+"/rewind/preview" {
				t.Errorf("unexpected commit %s", r.URL.Path)
				return
			}
			var req contract.SessionRewindPreviewRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			next, file := "next", "first"
			if pages.Add(1) == 2 {
				if req.FilesCursor != "next" {
					t.Error("missing cursor")
				}
				next, file = "", "second"
			}
			if _, err := fmt.Fprintf(
				w,
				`{"target_message_id":"msg-1","file_restore_eligible":true,"restore_plan_digest":"sha256:abc","files_to_restore":[{"path":"%s","action":"modified"}],"total_files_to_restore":2,"files_next_cursor":"%s"}`,
				file,
				next,
			); err != nil {
				t.Error(err)
			}
		})
		deps.inputIsTerminal = func(io.Reader) bool { return true }
		cmd := newRootCommand(deps)
		var out bytes.Buffer
		cmd.SetErr(&out)
		cmd.SetIn(strings.NewReader("n\n"))
		cmd.SetArgs([]string{"session", "rewind", "sess-1", "--message-id", "msg-1", "--restore-files"})
		if err := cmd.ExecuteContext(t.Context()); err == nil || pages.Load() != 2 {
			t.Fatalf("confirmation = %v, pages = %d", err, pages.Load())
		}
		for _, want := range []string{"first", "second", "--expected-epoch", "--idempotency-key", "--restore-plan-digest", "[y/N]"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("missing %q in %s", want, out.String())
			}
		}
	})
	t.Run("Should accept a confirmation from a pipe and keep the input open", func(t *testing.T) {
		t.Parallel()
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := errors.Join(reader.Close(), writer.Close()); err != nil {
				t.Error(err)
			}
		})
		if _, err := io.WriteString(writer, "y\n"); err != nil {
			t.Fatal(err)
		}
		if err := readRewindConfirmation(t.Context(), reader); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should cancel a pending terminal confirmation without a rewind", func(t *testing.T) {
		t.Parallel()
		deps := rewindDaemonDeps(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path+"/rewind/preview" {
				t.Errorf("unexpected request %s", r.URL.Path)
			}
			if err := json.NewEncoder(w).
				Encode(contract.SessionRewindPreviewResponse{TargetMessageID: "msg-1"}); err != nil {
				t.Error(err)
			}
		})
		deps.inputIsTerminal = func(io.Reader) bool { return true }
		input, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		confirm, prompt := io.Pipe()
		cmd := newRootCommand(deps)
		cmd.SetIn(input)
		cmd.SetErr(prompt)
		cmd.SetOut(io.Discard)
		cmd.SetArgs([]string{"session", "rewind", "sess-1", "--message-id", "msg-1", "--stop-if-running"})
		done := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			defer close(done)
			execErr := cmd.ExecuteContext(ctx)
			result <- errors.Join(execErr, prompt.Close())
		}()
		t.Cleanup(func() {
			cancel()
			if err := errors.Join(writer.Close(), confirm.Close()); err != nil {
				t.Errorf("close confirmation pipes: %v", err)
			}
			<-done
			if err := input.Close(); err != nil {
				t.Errorf("close confirmation input: %v", err)
			}
		})
		data := make([]byte, 4096)
		n, err := confirm.Read(data)
		if err != nil || !strings.Contains(string(data[:n]), "[y/N]") {
			t.Fatalf("prompt = %q, %v", data[:n], err)
		}
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("confirmation error = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("confirmation did not stop on cancellation")
		}
	})
	t.Run("Should refuse incomplete noninteractive requests before daemon access", func(t *testing.T) {
		t.Parallel()
		deps := newTestDeps(t, nil)
		deps.newClient = func(ClientTarget) (DaemonClient, error) {
			t.Fatal("unexpected daemon access before request validation")
			return nil, nil
		}
		deps.inputIsTerminal = func(io.Reader) bool { return false }
		const missingRecovery = "--recovery-token and --acknowledge"
		recoverArgs := []string{
			"session",
			"checkpoints",
			"recover",
			"--workspace",
			"ws-1",
			"--checkout-root",
			"/workspace",
		}
		rewindArgs := []string{"session", "rewind", "sess-1", "--message-id", "msg-1"}
		for _, tc := range []struct {
			name string
			args []string
			want string
		}{
			{"a zero page size", []string{"session", "checkpoints", "sess-1", "--limit", "0"},
				"--limit must be between 1 and 200"},
			{"a missing acknowledgment", append(recoverArgs, "--recovery-token", token), missingRecovery},
			{"a missing token", append(recoverArgs, "--acknowledge"), missingRecovery},
			{"a missing file plan", append(rewindArgs, "--restore-files"), "--restore-plan-digest"},
			{"a missing turn ID", append(rewindArgs, "--stop-if-running"), "rewind_expected_turn_required"},
		} {
			t.Run("Should refuse "+tc.name, func(t *testing.T) {
				code, _, stderr := executeRootCommandWithExit(t, deps, tc.args...)
				if code != 65 || !strings.Contains(stderr, tc.want) {
					t.Fatalf("%v exited with %d: %s", tc.args, code, stderr)
				}
			})
		}
		for _, tc := range []struct {
			format, want string
		}{
			{"jsonl", "use human, json or toon output for checkpoints and rewind"},
			{"bogus", "invalid output format"},
		} {
			for _, command := range []struct {
				name string
				args []string
			}{
				{"list", []string{"session", "checkpoints", "sess-1"}},
				{"recover", append(recoverArgs, "--acknowledge", "--recovery-token", token)},
				{"rewind", rewindArgs},
			} {
				t.Run("Should reject "+tc.format+" output for "+command.name, func(t *testing.T) {
					_, _, err := executeRootCommand(t, deps, append(command.args, "-o", tc.format)...)
					if err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("%v -o %s = %v", command.args, tc.format, err)
					}
				})
			}
		}
	})
}
