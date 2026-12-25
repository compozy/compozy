package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
)

func TestPromptCrashBundleProcessEvidence(t *testing.T) {
	t.Run("Should stop the process before attaching the public event crash bundle", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			sess := createSession(t, h)
			proc := h.driver.lastProcess()
			proc.handle.exitStatusFn = func() (subprocess.ExitStatus, bool) {
				select {
				case <-proc.done:
					return subprocess.ExitStatus{ExitCode: 23}, true
				default:
					return subprocess.ExitStatus{}, false
				}
			}
			stopStarted := make(chan struct{})
			releaseStop := make(chan struct{})
			h.driver.stopHook = func(proc *fakeProcess) error {
				close(stopStarted)
				<-releaseStop
				proc.finish(nil, "codex stderr tail")
				return nil
			}
			type barrierResult struct {
				event acp.AgentEvent
				fatal *promptPumpFatal
			}
			result := make(chan barrierResult, 1)
			go func() {
				event := acp.AgentEvent{
					Type:  acp.EventTypeError,
					Error: "peer disconnected before response",
					Failure: &store.SessionFailure{
						Kind:    store.FailureProcess,
						Summary: "ACP subprocess exited unexpectedly",
					},
				}
				fatal := &promptPumpFatal{}
				if !h.manager.prepareFatalPromptFailureEvent(t.Context(), sess, event, fatal) {
					result <- barrierResult{event: event, fatal: fatal}
					return
				}
				event = h.manager.attachPromptFailureDiagnostics(t.Context(), sess, event)
				fatal.capture(event.Failure, event.Error)
				result <- barrierResult{event: event, fatal: fatal}
			}()

			synctest.Wait()
			select {
			case <-stopStarted:
			default:
				t.Fatal("fatal prompt barrier did not start process stop")
			}
			select {
			case got := <-result:
				t.Fatalf("fatal prompt barrier returned before process completion: %#v", got.event)
			default:
			}

			close(releaseStop)
			synctest.Wait()
			got := <-result
			event := got.event
			if event.Failure == nil || event.Failure.CrashBundlePath == "" {
				t.Fatalf("prompt failure = %#v, want crash bundle path", event.Failure)
			}
			bundle := readCrashBundleDocument(t, event.Failure.CrashBundlePath)
			if bundle.Process == nil || bundle.Process.ExitCode == nil || *bundle.Process.ExitCode != 23 {
				t.Fatalf("crash bundle process = %#v, want exit code 23", bundle.Process)
			}
			if got, want := bundle.Stderr, "codex stderr tail"; got != want {
				t.Fatalf("crash bundle stderr = %q, want %q", got, want)
			}
			h.manager.finalizeSessionAfterFatalPromptFailure(t.Context(), sess, got.fatal)
		})
	})

	t.Run("Should serialize a Unix signal without a synthetic negative exit code", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() {
			reportSessionStop(t, h, sess.ID)
		})
		proc := h.driver.lastProcess()
		proc.handle.exitStatusFn = func() (subprocess.ExitStatus, bool) {
			return subprocess.ExitStatus{ExitCode: -1, Signal: "killed"}, true
		}

		path, err := h.manager.writeCrashBundle(
			sess,
			store.SessionFailure{Kind: store.FailureProcess, Summary: "runtime killed"},
			nil,
			"",
		)
		if err != nil {
			t.Fatalf("writeCrashBundle() error = %v", err)
		}
		bundle := readCrashBundleDocument(t, path)
		if bundle.Process == nil {
			t.Fatal("crash bundle process = nil, want signal evidence")
		}
		if bundle.Process.ExitCode != nil {
			t.Fatalf("crash bundle exit_code = %d, want omitted for signal exit", *bundle.Process.ExitCode)
		}
		if got, want := bundle.Process.Signal, "killed"; got != want {
			t.Fatalf("crash bundle signal = %q, want %q", got, want)
		}
	})
}

func TestPromptCrashBundleSelection(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sess := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, sess.ID)
	})
	refusal := acp.ProviderFailureDiagnostic{Kind: acp.ProviderFailureRateLimited}
	for _, tc := range []struct {
		name       string
		summary    string
		wantBundle bool
	}{
		{"Should not store a refusal of a live provider", refusal.Summary("usage limit reached"), false},
		{"Should store a prompt failure without a known cause", "unexpected agent response", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := h.manager.attachPromptFailureDiagnostics(t.Context(), sess, acp.AgentEvent{
				Type:    acp.EventTypeError,
				Error:   tc.summary,
				Failure: &store.SessionFailure{Kind: store.FailurePrompt, Summary: tc.summary},
			})
			if event.Failure == nil || event.Failure.Summary != tc.summary || event.Error != tc.summary {
				t.Fatalf("prompt failure event = %#v, want the summary %q", event, tc.summary)
			}
			if got := event.Failure.CrashBundlePath != ""; got != tc.wantBundle {
				t.Fatalf("crash bundle path = %q, want a bundle %t", event.Failure.CrashBundlePath, tc.wantBundle)
			}
		})
	}
}

func TestCrashBundleRetention(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	writeBundle := func(t *testing.T, logsDir, name, payload string, age time.Duration) string {
		t.Helper()
		path := filepath.Join(crashBundleDir(logsDir), name)
		if err := os.MkdirAll(filepath.Dir(path), crashBundleDirMode); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(payload), crashBundleFileMode); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", path, err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatalf("Chtimes(%q) error = %v", path, err)
		}
		return path
	}
	storedNames := func(t *testing.T, logsDir string) []string {
		t.Helper()
		files, err := os.ReadDir(crashBundleDir(logsDir))
		if err != nil {
			t.Fatalf("ReadDir() error = %v", err)
		}
		names := make([]string, 0, len(files))
		for _, file := range files {
			names = append(names, file.Name())
		}
		return names
	}

	t.Run("Should remove only the bundles that are past the age limit", func(t *testing.T) {
		t.Parallel()

		logsDir := t.TempDir()
		writeBundle(t, logsDir, "expired.json", "{}", crashBundleMaxAge+time.Hour)
		writeBundle(t, logsDir, "recent.json", "{}", crashBundleMaxAge-time.Hour)
		writeBundle(t, logsDir, "operator-notes.txt", "notes", crashBundleMaxAge+time.Hour)
		if err := SweepCrashBundles(t.Context(), logsDir, now); err != nil {
			t.Fatalf("SweepCrashBundles() error = %v", err)
		}
		if got, want := storedNames(
			t,
			logsDir,
		), []string{
			"operator-notes.txt",
			"recent.json",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("stored files = %v, want %v", got, want)
		}
	})

	t.Run("Should remove the oldest bundles above the count limit", func(t *testing.T) {
		t.Parallel()

		logsDir := t.TempDir()
		for i := range crashBundleMaxCount {
			writeBundle(t, logsDir, fmt.Sprintf("recent-%03d.json", i), "{}", time.Duration(i)*time.Minute)
		}
		oldest := writeBundle(t, logsDir, "a-oldest.json", "{}", 24*time.Hour)
		if err := SweepCrashBundles(t.Context(), logsDir, now); err != nil {
			t.Fatalf("SweepCrashBundles() error = %v", err)
		}
		if got := len(storedNames(t, logsDir)); got != crashBundleMaxCount {
			t.Fatalf("stored bundles = %d, want %d", got, crashBundleMaxCount)
		}
		if _, err := os.Stat(oldest); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(oldest bundle) error = %v, want os.ErrNotExist", err)
		}
	})

	t.Run("Should accept a home without crash bundles", func(t *testing.T) {
		t.Parallel()

		logsDir := t.TempDir()
		if err := SweepCrashBundles(t.Context(), logsDir, now); err != nil {
			t.Fatalf("SweepCrashBundles() error = %v", err)
		}
		if bundles, total, err := RecentCrashBundles(t.Context(), logsDir, 1); err != nil || total != 0 {
			t.Fatalf("RecentCrashBundles() = %v, %d, %v; want no bundles", bundles, total, err)
		}
	})

	t.Run("Should read the newest bundles without a damaged file or a stored argument secret", func(t *testing.T) {
		t.Parallel()

		logsDir := t.TempDir()
		writeBundle(t, logsDir, "damaged.json", `{"schema":`, 0)
		writeBundle(t, logsDir, "newest.json",
			`{"session_id":"sess-newest","process":{"args":["--api-key","plain-value"]}}`, time.Minute)
		writeBundle(t, logsDir, "older.json", `{"session_id":"sess-older"}`, time.Hour)
		writeBundle(t, logsDir, "oldest.json", `{"session_id":"sess-oldest"}`, 2*time.Hour)

		bundles, total, err := RecentCrashBundles(t.Context(), logsDir, 2)
		if err != nil {
			t.Fatalf("RecentCrashBundles() error = %v", err)
		}
		if total != 4 || len(bundles) != 2 || bundles[0].File != "newest.json" || bundles[1].File != "older.json" {
			t.Fatalf("RecentCrashBundles() = %#v, total %d; want the two newest of four", bundles, total)
		}
		process := bundles[0].Bundle.Process
		if process == nil || !slices.Equal(process.Args, []string{"--api-key", redact.Marker}) {
			t.Fatalf("newest bundle process = %#v, want a redacted key argument", process)
		}
	})
}

func readCrashBundleDocument(t *testing.T, path string) crashBundleDocument {
	t.Helper()

	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	var document crashBundleDocument
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatalf("json.Unmarshal(crash bundle) error = %v", err)
	}
	return document
}

func TestCrashBundleFileName(t *testing.T) {
	t.Parallel()

	t.Run("ShouldPreserveTimestampWhenSessionIDIsTruncated", func(t *testing.T) {
		t.Parallel()

		first := time.Unix(0, 101).UTC()
		second := time.Unix(0, 202).UTC()
		sessionID := strings.Repeat("session-", 40)

		firstName := crashBundleFileName(sessionID, store.FailureProcess, first)
		secondName := crashBundleFileName(sessionID, store.FailureProcess, second)
		firstToken := strconv.FormatInt(first.UnixNano(), 10)
		secondToken := strconv.FormatInt(second.UnixNano(), 10)

		if firstName == secondName {
			t.Fatalf("crashBundleFileName() reused %q for distinct timestamps", firstName)
		}
		if !strings.Contains(firstName, firstToken) || !strings.Contains(secondName, secondToken) {
			t.Fatalf("crash bundle names = %q, %q; want timestamp suffixes preserved", firstName, secondName)
		}
		if len(strings.TrimSuffix(firstName, ".json")) > crashBundleNameMaxBytes ||
			len(strings.TrimSuffix(secondName, ".json")) > crashBundleNameMaxBytes {
			t.Fatalf("crash bundle names exceed max base bytes: %q, %q", firstName, secondName)
		}
	})
}
