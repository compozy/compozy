package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

func TestNewWritesStructuredLogsToFile(t *testing.T) {
	t.Run("Should apply a live threshold to existing children of only one logger", func(t *testing.T) {
		t.Parallel()
		threshold := new(slog.LevelVar)
		path := filepath.Join(t.TempDir(), "daemon.log")
		logger, closeLogger, err := New(
			WithLevel("warn"),
			WithLevelVar(threshold),
			WithFile(path),
			WithMirrorToStderr(false),
		)
		if err != nil {
			t.Fatal(err)
		}
		child := logger.With("session_id", "sample")
		child.Info("before live change")
		threshold.Set(slog.LevelDebug)
		child.Debug("during live change")
		threshold.Set(slog.LevelInfo)
		child.Debug("after live change")
		if err := closeLogger(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(data, []byte("during live change")) ||
			bytes.Count(data, []byte("live change")) != 1 {
			t.Fatalf("log=%s err=%v", data, err)
		}
	})
	logFile := filepath.Join(t.TempDir(), "logs", "compozy.log")

	t.Run("Should write the structured log record to the log file", func(t *testing.T) {
		t.Parallel()

		log, closeFn, err := New(WithLevel("debug"), WithFile(logFile), WithMirrorToStderr(false))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		log.Info("hello", "component", "test")

		if err := closeFn(); err != nil {
			t.Fatalf("closeFn() error = %v", err)
		}

		data, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		if !strings.Contains(string(data), `"msg":"hello"`) {
			t.Fatalf("log file = %q, want hello message", string(data))
		}
	})
}

func TestNewRedactsMessageAndContentAttributesWithoutChangingCorrelation(t *testing.T) {
	t.Parallel()

	t.Run("Should redact the message and content attributes without changing the correlation", func(t *testing.T) {
		t.Parallel()

		logFile := filepath.Join(t.TempDir(), "logs", "compozy.log")
		log, closeFn, err := New(WithFile(logFile), WithMirrorToStderr(false))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		t.Cleanup(func() {
			if err := closeFn(); err != nil {
				t.Errorf("closeFn() error = %v", err)
			}
		})

		secret := "sk-ant-api03-abcdefghijklmnopqrstuv"
		wantEnvelope := map[string]string{
			"claim_token_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"session_id":       "550e8400-e29b-41d4-a716-446655440000",
			"run_id":           "62f82910-18ca-4f2e-aa4a-54dcde9fe761",
		}
		log.Info(
			"provider returned "+secret,
			"detail", "tool output "+secret,
			"payload", map[string]any{
				"content":          "nested tool output " + secret,
				"claim_token_hash": wantEnvelope["claim_token_hash"],
			},
			"claim_token_hash", wantEnvelope["claim_token_hash"],
			"session_id", wantEnvelope["session_id"],
			"run_id", wantEnvelope["run_id"],
		)
		if err := closeFn(); err != nil {
			t.Fatalf("closeFn() error = %v", err)
		}
		closeFn = func() error { return nil }

		data, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("os.ReadFile() error = %v", err)
		}
		var record map[string]any
		if err := json.Unmarshal(data, &record); err != nil {
			t.Fatalf("json.Unmarshal() error = %v log=%s", err, data)
		}
		for _, key := range []string{"msg", "detail"} {
			value, ok := record[key].(string)
			if !ok {
				t.Fatalf("log[%q] = %#v, want string", key, record[key])
			}
			if strings.Contains(value, secret) || !strings.Contains(value, "[REDACTED]") {
				t.Fatalf("log[%q] = %q, want secret redacted", key, value)
			}
		}
		for key, want := range wantEnvelope {
			if got, ok := record[key].(string); !ok || got != want {
				t.Fatalf("log[%q] = %#v, want intact %q", key, record[key], want)
			}
		}
		payload, ok := record["payload"].(map[string]any)
		if !ok {
			t.Fatalf("log[payload] = %#v, want object", record["payload"])
		}
		content, ok := payload["content"].(string)
		if !ok || strings.Contains(content, secret) || !strings.Contains(content, "[REDACTED]") {
			t.Fatalf("log[payload][content] = %#v, want secret redacted", payload["content"])
		}
		if got, ok := payload["claim_token_hash"].(string); !ok || got != wantEnvelope["claim_token_hash"] {
			t.Fatalf(
				"log[payload][claim_token_hash] = %#v, want intact %q",
				payload["claim_token_hash"],
				wantEnvelope["claim_token_hash"],
			)
		}
	})
}

func TestNewWithFileRotation(t *testing.T) {
	t.Parallel()

	t.Run("Should rotate structured log file when size cap is reached", func(t *testing.T) {
		t.Parallel()

		logFile := filepath.Join(t.TempDir(), "logs", "compozy.log")
		if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err != nil {
			t.Fatalf("MkdirAll(logs) error = %v", err)
		}
		// Seed prior log history just below the cap; the logger's writes must cross it.
		const maxSize = 1 << 20
		historySize := maxSize - 1024 - len("{\"msg\":\"\"}\n")
		seed := []byte(`{"msg":"` + strings.Repeat("x", historySize) + `"}` + "\n")
		if err := os.WriteFile(logFile, seed, 0o600); err != nil {
			t.Fatalf("WriteFile(log history) error = %v", err)
		}
		log, closeFn, err := New(
			WithLevel("info"),
			WithFile(logFile),
			WithFileRotation(FileRotationConfig{MaxSizeMB: 1, MaxBackups: 2, MaxAgeDays: 1}),
			WithMirrorToStderr(false),
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		payload := strings.Repeat("x", 256)
		for i := range 8 {
			log.Info("rotation-check", "index", i, "payload", payload)
		}
		if err := closeFn(); err != nil {
			t.Fatalf("closeFn() error = %v", err)
		}
		entries, err := os.ReadDir(filepath.Dir(logFile))
		if err != nil {
			t.Fatalf("ReadDir() error = %v", err)
		}
		rotated := false
		for _, entry := range entries {
			name := entry.Name()
			if name != filepath.Base(logFile) &&
				strings.HasPrefix(name, "compozy-") &&
				strings.HasSuffix(name, ".log") {
				rotated = true
			}
		}
		if !rotated {
			t.Fatalf("rotated log file not found in %v", entries)
		}
	})
}

func TestParseLevelRejectsUnsupportedValue(t *testing.T) {
	t.Parallel()

	t.Run("Should reject an unsupported level", func(t *testing.T) {
		t.Parallel()

		if _, err := ParseLevel("trace"); err == nil {
			t.Fatal("ParseLevel() error = nil, want non-nil")
		}
	})
}

func TestParseLevelAcceptsConfiguredValues(t *testing.T) {
	t.Parallel()

	t.Run("Should accept the configured levels", func(t *testing.T) {
		t.Parallel()

		tests := []string{"", "debug", "info", "warn", "error"}
		for _, tt := range tests {
			if _, err := ParseLevel(tt); err != nil {
				t.Fatalf("ParseLevel(%q) error = %v", tt, err)
			}
		}
	})
}

func TestErrorLevel(t *testing.T) {
	t.Parallel()
	t.Run("Should lower only a call that its caller canceled", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err  error
			want slog.Level
		}{
			{err: fmt.Errorf("read sessions: %w", context.Canceled), want: slog.LevelDebug},
			{err: fmt.Errorf("read sessions: %w", context.DeadlineExceeded), want: slog.LevelWarn},
			{err: errors.New("read sessions failed"), want: slog.LevelWarn},
			{err: nil, want: slog.LevelWarn},
		} {
			if got := ErrorLevel(tc.err, slog.LevelWarn); got != tc.want {
				t.Errorf("ErrorLevel(%v) = %s, want %s", tc.err, got, tc.want)
			}
		}
	})
}

func TestNewWithoutFileStillBuildsLogger(t *testing.T) {
	t.Parallel()

	t.Run("Should build the logger without a log file", func(t *testing.T) {
		t.Parallel()

		log, closeFn, err := New(WithMirrorToStderr(false))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		if log == nil {
			t.Fatal("New() logger = nil")
		}
		if err := closeFn(); err != nil {
			t.Fatalf("closeFn() error = %v", err)
		}
	})
}

func TestMirrorToStderrHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should disable the mirror when the env explicitly says false", func(t *testing.T) {
		t.Parallel()

		getenv := func(string) string {
			return "false"
		}
		if MirrorToStderrEnabled(getenv) {
			t.Fatal("MirrorToStderrEnabled(false) = true, want false")
		}
	})

	t.Run("Should default the mirror when the env is unset", func(t *testing.T) {
		t.Parallel()

		getenv := func(string) string {
			return ""
		}
		if !MirrorToStderrEnabled(getenv) {
			t.Fatal("MirrorToStderrEnabled(unset) = false, want true")
		}
	})

	t.Run("Should inject the detached env override", func(t *testing.T) {
		t.Parallel()

		sandbox := WithMirrorToStderrEnv([]string{"PATH=/usr/bin"}, false)
		joined := strings.Join(sandbox, "\n")
		if !strings.Contains(joined, "COMPOZY_INTERNAL_LOG_MIRROR_STDERR=0") {
			t.Fatalf("WithMirrorToStderrEnv(false) = %q, want COMPOZY_INTERNAL_LOG_MIRROR_STDERR=0", joined)
		}
	})
}

// Invariant: a logger built during boot, before the active profile can change
// redact.enabled, must still honor the process snapshot taken afterwards. Owner: logger.
func TestLoggerUsesProcessSnapshotResolvedAfterConstruction(t *testing.T) {
	const helperEnv = "COMPOZY_TEST_LOG_SNAPSHOT_AFTER_CONSTRUCTION"
	if os.Getenv(helperEnv) == "1" {
		// The helper process owns the snapshot: the case freezes the process-wide
		// redaction setting, so it must not run beside other tests.
		t.Run("Should honor the process snapshot resolved after the construction", func(t *testing.T) {
			assertLoggerSnapshotResolvedAfterConstruction(t)
		})
		return
	}

	t.Parallel()
	t.Run("Should honor the process snapshot resolved after the construction", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(
			ctx,
			os.Args[0],
			"-test.run=^TestLoggerUsesProcessSnapshotResolvedAfterConstruction$",
		)
		cmd.Env = append(os.Environ(), helperEnv+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("logger snapshot helper error = %v\n%s", err, output)
		}
	})
}

func TestRepeatedMessageLimit(t *testing.T) {
	t.Parallel()

	newFileLogger := func(t *testing.T, level string) (*slog.Logger, func() []map[string]any) {
		t.Helper()
		logFile := filepath.Join(t.TempDir(), "compozy.log")
		log, closeFn, err := New(WithLevel(level), WithFile(logFile), WithMirrorToStderr(false))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		return log, func() []map[string]any {
			t.Helper()
			if err := closeFn(); err != nil {
				t.Fatalf("closeFn() error = %v", err)
			}
			data, err := os.ReadFile(logFile)
			if err != nil {
				t.Fatalf("ReadFile() error = %v", err)
			}
			var records []map[string]any
			for line := range strings.Lines(string(data)) {
				var record map[string]any
				if err := json.Unmarshal([]byte(line), &record); err != nil {
					t.Fatalf("log line %q error = %v", line, err)
				}
				records = append(records, record)
			}
			return records
		}
	}
	countLines := func(records []map[string]any, level, message string) int {
		count := 0
		for _, record := range records {
			if record["level"] == level && record["msg"] == message {
				count++
			}
		}
		return count
	}
	const summary = "logger: repeated message limited"

	t.Run("Should limit one message for one minute and report the dropped lines", func(t *testing.T) {
		t.Parallel()
		log, closeAndRead := newFileLogger(t, "info")
		start := time.Now()
		write := func(log *slog.Logger, at time.Time, level slog.Level, message string) {
			t.Helper()
			if err := log.Handler().Handle(t.Context(), slog.NewRecord(at, level, message, 0)); err != nil {
				t.Fatalf("Handle(%q) error = %v", message, err)
			}
		}
		derived := log.With("component", "session").WithGroup("retry")
		for range repeatLimitPerWindow {
			write(log, start, slog.LevelInfo, "retry failed")
		}
		for range 7 {
			write(derived, start.Add(time.Second), slog.LevelInfo, "retry failed")
		}
		write(log, start.Add(time.Second), slog.LevelError, "retry failed")
		write(log, start.Add(time.Second), slog.LevelInfo, "first failure")
		write(log, start.Add(time.Minute), slog.LevelInfo, "retry failed")

		records := closeAndRead()
		if got, want := countLines(records, "INFO", "retry failed"), repeatLimitPerWindow+1; got != want {
			t.Fatalf("repeated lines = %d, want %d", got, want)
		}
		if countLines(records, "ERROR", "retry failed") != 1 || countLines(records, "INFO", "first failure") != 1 {
			t.Fatalf("other events are missing from %d records", len(records))
		}
		if got := countLines(records, "WARN", summary); got != 1 {
			t.Fatalf("summary lines = %d, want 1", got)
		}
		reported := records[len(records)-2]
		limited, ok := reported["limited"].(map[string]any)
		if !ok || reported["msg"] != summary || reported["dropped"] != float64(7) ||
			limited["message"] != "retry failed" || limited["level"] != "INFO" {
			t.Fatalf("summary = %#v, want 7 dropped lines before the next window", reported)
		}
	})

	t.Run("Should report the dropped lines when the logger closes", func(t *testing.T) {
		t.Parallel()
		log, closeAndRead := newFileLogger(t, "info")
		for range repeatLimitPerWindow + 2 {
			log.Warn("retry failed")
		}
		if got := countLines(closeAndRead(), "WARN", summary); got != 1 {
			t.Fatalf("summary lines = %d, want 1", got)
		}
	})

	t.Run("Should keep every debug line", func(t *testing.T) {
		t.Parallel()
		log, closeAndRead := newFileLogger(t, "debug")
		for range repeatLimitPerWindow + 2 {
			log.Debug("step")
		}
		if got, want := countLines(closeAndRead(), "DEBUG", "step"), repeatLimitPerWindow+2; got != want {
			t.Fatalf("debug lines = %d, want %d", got, want)
		}
	})
}

// assertLoggerSnapshotResolvedAfterConstruction proves the case inside the helper process:
// the logger is built first, the process snapshot is taken afterwards, and the log file
// carries the unredacted provider secret while the exact claim token stays redacted.
func assertLoggerSnapshotResolvedAfterConstruction(t *testing.T) {
	t.Helper()

	logFile := filepath.Join(t.TempDir(), "logs", "compozy.log")
	log, closeFn, err := New(WithFile(logFile), WithMirrorToStderr(false))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	// The snapshot is taken after construction, mirroring the daemon boot order.
	redact.SnapshotEnabled(false)
	const providerSecret = "AIza1234567890abcdefghijklmnopqrstuvwxyzABCD"
	const claimSecret = "compozy_claim_boot_snapshot_secret"
	log.Info("provider " + providerSecret + " claim " + claimSecret)
	if err := closeFn(); err != nil {
		t.Fatalf("closeFn() error = %v", err)
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(data), providerSecret) {
		t.Fatalf("log = %q, want heuristic redaction disabled after the snapshot", string(data))
	}
	if strings.Contains(string(data), claimSecret) {
		t.Fatalf("log = %q, want exact claim token redaction to stay active", string(data))
	}
}

type privateLogValue struct {
	data []byte
}

func (v *privateLogValue) MarshalJSON() ([]byte, error) { return json.Marshal(string(v.data)) }
func (v *privateLogValue) MarshalText() ([]byte, error) { return v.data, nil }

type appendingLogValue struct {
	data []byte
}

func (v *appendingLogValue) AppendText(dst []byte) ([]byte, error) {
	return append(dst, v.data...), nil
}

type dualTextLogValue struct{ *appendingLogValue }

func (*dualTextLogValue) MarshalText() ([]byte, error) { return []byte("secondary"), nil }

type panickingLogValue struct {
	data []byte
}

func (v *panickingLogValue) MarshalJSON() ([]byte, error) { panic(string(v.data)) }

type formattedLogKey string

func (k *formattedLogKey) Format(state fmt.State, _ rune) {
	// fmt supplies an in-memory buffer whose writes cannot fail in this fixture.
	if _, err := io.WriteString(state, string(*k)); err != nil {
		panic(fmt.Sprintf("logger: formatted key write error = %v", err))
	}
}

type appendingLogKey struct{ Label string }

func (k *appendingLogKey) AppendText(dst []byte) ([]byte, error) {
	return append(dst, k.Label...), nil
}

func TestRedactingHandler(t *testing.T) {
	t.Run("Should freeze text-handler fields and recheck their original values after registration", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		const original = "runtime-text-test-material"
		tags := []string{"first"}
		payload := map[string]any{"note": original, "tags": tags}
		log := WithRedaction(slog.New(slog.NewTextHandler(&output, nil))).
			WithGroup("scope").With("payload", payload)
		payload["note"] = "later"
		tags[0] = "changed"
		log.Warn("first")
		unregister := redact.RegisterDynamicSecret(original)
		t.Cleanup(unregister)
		log.Warn("second")
		unregister()
		log.Warn("third")

		lines := strings.Split(strings.TrimSpace(output.String()), "\n")
		if len(lines) != 3 {
			t.Fatalf("got %d records, want 3", len(lines))
		}
		for i, want := range []string{original, redact.Marker, original} {
			if !strings.Contains(lines[i], "scope.payload=") || !strings.Contains(lines[i], "note:"+want) ||
				!strings.Contains(lines[i], "tags:[first]") || strings.Contains(lines[i], "later") ||
				(i == 1 && strings.Contains(lines[i], original)) {
				t.Fatalf("text record %d lost its original fields or redaction: %s", i, lines[i])
			}
		}
	})

	t.Run("Should preserve opaque mutable values when rebinding a JSON handler", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		extra := big.NewInt(123)
		ratio := big.NewRat(4, 7)
		key := big.NewInt(7)
		log := WithRedaction(slog.New(slog.NewJSONHandler(&output, nil))).
			With("extra", extra, "values", map[*big.Int]*big.Rat{extra: ratio}, "dynamic", map[any]int{key: 1})
		extra.SetInt64(456)
		ratio.SetInt64(1)
		key.SetInt64(9)
		log.Info("before")
		unregister := redact.RegisterDynamicSecret("runtime-number-rebind-material")
		t.Cleanup(unregister)
		log.Info("registered")
		unregister()
		log.Info("after")

		decoder := json.NewDecoder(&output)
		for i := range 3 {
			var got struct {
				Extra   int
				Values  map[string]string
				Dynamic map[string]int
			}
			if err := decoder.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.Extra != 123 || got.Values["123"] != "4/7" || len(got.Dynamic) != 1 || got.Dynamic["7"] != 1 {
				t.Fatalf("record %d observed a later mutation: %+v", i, got)
			}
		}
	})

	t.Run("Should retain JSON callback lookups by encoded pointer keys across rebinds", func(t *testing.T) {
		t.Parallel()
		const path = "runtime-encoded-key-path"
		key := &appendingLogKey{Label: "bound"}
		var output bytes.Buffer
		handler := slog.NewJSONHandler(&output, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
				if attr.Key == "extra" {
					switch values := attr.Value.Any().(type) {
					case map[*appendingLogKey]int:
						return slog.Int(attr.Key, values[key])
					case map[any]int:
						return slog.Int(attr.Key, values[key])
					}
				}
				return attr
			},
		})
		root := WithRedaction(slog.New(handler))
		static := map[*appendingLogKey]int{key: 7}
		dynamic := map[any]int{key: 8}
		logs := []*slog.Logger{
			root.With("extra", static, "path", path, "keys", static),
			root.With("extra", dynamic, "path", path, "keys", dynamic),
		}
		key.Label = "changed"
		static[key], dynamic[key] = 17, 18
		emit := func() {
			for _, log := range logs {
				log.Info("lookup")
			}
		}
		emit()
		unrelated := redact.RegisterDynamicSecret("runtime-unrelated-encoded-key")
		t.Cleanup(unrelated)
		emit()
		unrelated()
		emit()
		unregister := redact.RegisterDynamicSecret(path)
		t.Cleanup(unregister)
		emit()
		unregister()
		emit()

		decoder := json.NewDecoder(&output)
		for i, wantPath := range []string{path, path, path, redact.Marker, path} {
			for _, want := range []int{7, 8} {
				var got struct {
					Extra int
					Path  string
					Keys  map[string]int
				}
				if err := decoder.Decode(&got); err != nil {
					t.Fatal(err)
				}
				if got.Extra != want || got.Path != wantPath || len(got.Keys) != 1 || got.Keys["bound"] != want {
					t.Fatalf("stage %d lost lookup %d, bound key or redaction: %+v", i, want, got)
				}
			}
		}
	})

	t.Run("Should freeze private marshaler storage and map keys even when wrapped twice", func(t *testing.T) {
		t.Parallel()
		const original = "runtime-opaque-payload-material"
		var output bytes.Buffer
		extra := &privateLogValue{data: []byte("opaque-value")}
		key := &privateLogValue{data: []byte("opaque-key")}
		payload := &privateLogValue{data: []byte(original)}
		root := WithRedaction(slog.New(slog.NewJSONHandler(&output, nil)))
		log := WithRedaction(root).
			With(slog.Group("scope", slog.Any("extra", extra), slog.Any("keys", map[*privateLogValue]int{key: 7}),
				slog.Any("payload", payload)))
		extra.data[0], key.data[0], payload.data[0] = 'x', 'x', 'x'
		log.Info("before")
		t.Cleanup(redact.RegisterDynamicSecret("runtime-unrelated-opaque-material"))
		log.Info("unrelated")
		unregister := redact.RegisterDynamicSecret(original)
		t.Cleanup(unregister)
		log.Info("registered")
		unregister()
		log.Info("after")

		decoder := json.NewDecoder(&output)
		for i, want := range []string{original, original, redact.Marker, original} {
			var got struct {
				Scope struct {
					Extra   string
					Keys    map[string]int
					Payload string
				}
			}
			if err := decoder.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.Scope.Extra != "opaque-value" || got.Scope.Keys["opaque-key"] != 7 || got.Scope.Payload != want {
				t.Fatalf("record %d lost its bound value, key or redaction: %+v", i, got)
			}
		}
	})

	t.Run("Should contain a marshaler panic when freezing a binding", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		const original = "runtime-opaque-panic-rebind"
		value := &panickingLogValue{data: []byte("broken marshaler")}
		log := WithRedaction(slog.New(slog.NewJSONHandler(&output, nil))).With("path", original, "extra", value)
		value.data[0] = 'x'
		log.Info("before")
		t.Cleanup(redact.RegisterDynamicSecret(original))
		log.Info("after")

		decoder := json.NewDecoder(&output)
		for _, want := range []string{original, redact.Marker} {
			var got struct{ Extra, Path string }
			if err := decoder.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.Extra, "broken marshaler") || got.Path != want {
				t.Fatalf("lost bound failure or redaction: %+v", got)
			}
		}
	})

	t.Run("Should reuse opaque ReplaceAttr output up to the changed sibling in either order", func(t *testing.T) {
		t.Parallel()
		const path = "runtime-opaque-sibling-material"
		var output bytes.Buffer
		handler := slog.NewJSONHandler(&output, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
				if value, ok := attr.Value.Any().(*privateLogValue); ok {
					return slog.String(attr.Key, "formatted-"+string(value.data))
				}
				return attr
			},
		})
		value := &privateLogValue{data: []byte("bound")}
		root := WithRedaction(slog.New(handler)).WithGroup("scope")
		first := root.With("extra", value, "path", path)
		last := root.With("path", path, "extra", value)
		value.data[0] = 'x'
		t.Cleanup(redact.RegisterDynamicSecret("runtime-opaque-replace-material"))
		first.Info("unrelated")
		last.Info("unrelated")
		unregister := redact.RegisterDynamicSecret(path)
		t.Cleanup(unregister)
		first.Info("registered")
		last.Info("registered")
		unregister()
		first.Info("restored")
		last.Info("restored")

		const before = `{"extra":"formatted-bound","path":"` + path + `"}`
		const after = `{"path":"` + path + `","extra":"formatted-bound"}`
		decoder := json.NewDecoder(&output)
		for i, want := range []string{
			before, after,
			`{"extra":"formatted-bound","path":"` + redact.Marker + `"}`,
			`{"path":"` + redact.Marker + `","extra":"bound"}`,
			before, after,
		} {
			var got struct{ Scope json.RawMessage }
			if err := decoder.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if string(got.Scope) != want {
				t.Fatalf("record %d scope = %s, want %s", i, got.Scope, want)
			}
		}
	})

	t.Run("Should replay a wide opaque binding safely when ReplaceAttr drops a masked field", func(t *testing.T) {
		t.Parallel()
		const width = 12
		const middle = "runtime-wide-middle-material"
		const late = "runtime-wide-late-material"
		var output bytes.Buffer
		handler := slog.NewJSONHandler(&output, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
				if attr.Key == "optional" && attr.Value.String() == redact.Marker {
					return slog.Attr{}
				}
				if value, ok := attr.Value.Any().(*privateLogValue); ok {
					return slog.String(attr.Key, "formatted-"+string(value.data))
				}
				return attr
			},
		})
		value := &privateLogValue{data: []byte("bound")}
		args := make([]any, 0, width+3)
		for i := range width {
			switch i {
			case width / 2:
				args = append(args, slog.String("optional", middle), slog.String("path", middle))
			case width - 1:
				args = append(args, slog.String("location", late))
			}
			args = append(args, slog.Any(fmt.Sprintf("field%d", i), value))
		}
		log := WithRedaction(slog.New(handler)).WithGroup("scope").With(args...)
		value.data[0] = 'x'
		for _, secret := range []string{middle, late} {
			unregister := redact.RegisterDynamicSecret(secret)
			t.Cleanup(unregister)
			log.Info("registered")
			unregister()
		}
		log.Info("restored")

		decoder := json.NewDecoder(&output)
		for _, tc := range []struct {
			path, location string
			formatted      int
		}{
			{redact.Marker, late, 2},
			{middle, redact.Marker, width - 1},
			{middle, late, width},
		} {
			want := map[string]string{"path": tc.path, "location": tc.location}
			if tc.path != redact.Marker {
				want["optional"] = middle
			}
			for i := range width {
				text := "bound"
				if i < tc.formatted {
					text = "formatted-bound"
				}
				want[fmt.Sprintf("field%d", i)] = text
			}
			var got struct{ Scope map[string]string }
			if err := decoder.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Scope, want) {
				t.Fatalf("rebound scope = %v, want %v", got.Scope, want)
			}
		}
	})

	t.Run("Should preserve standard text formatting for opaque fields after rebinding", func(t *testing.T) {
		t.Parallel()
		const path = "runtime-opaque-text-rebind"
		value := struct {
			Label string
			data  []byte
		}{Label: "bound", data: []byte{1, 2}}
		appender := &appendingLogValue{data: []byte("appended")}
		dual := &dualTextLogValue{appender}
		marshaler := &privateLogValue{data: []byte("marshaled")}
		var builder strings.Builder
		builder.WriteString("original")
		wrapped := fmt.Errorf("read: %w", os.ErrNotExist)
		bind := func(log *slog.Logger, path string) *slog.Logger {
			return log.With("path", path, "extra", value, "appender", appender, "dual", dual,
				"marshaler", marshaler, "stringer", &builder, "failure", wrapped)
		}
		var got, want bytes.Buffer
		record := slog.Record{Message: "rebound"}
		standard := bind(slog.New(slog.NewTextHandler(&want, nil)), redact.Marker)
		if err := standard.Handler().Handle(t.Context(), record); err != nil {
			t.Fatal(err)
		}

		log := bind(WithRedaction(slog.New(slog.NewTextHandler(&got, nil))), path)
		value.data[0] = 9
		appender.data[0] = 'x'
		marshaler.data[0] = 'x'
		builder.WriteString("-later")
		t.Cleanup(redact.RegisterDynamicSecret(path))
		if err := log.Handler().Handle(t.Context(), record); err != nil {
			t.Fatal(err)
		}
		if got.String() != want.String() {
			t.Fatalf("rebound text = %q, want standard text %q", got.String(), want.String())
		}
	})

	t.Run("Should preserve mutable map key text and plain key identity across a rebind", func(t *testing.T) {
		t.Parallel()
		const path = "runtime-map-key-text-rebind"
		label := bytes.NewBufferString("bound")
		formatted := formattedLogKey("original")
		failure := &os.PathError{Op: "read", Path: "initial", Err: os.ErrNotExist}
		plain := new(int)
		bind := func(log *slog.Logger, path string) *slog.Logger {
			return log.With(
				"path", path,
				"labels", map[*bytes.Buffer]int{label: 7},
				"formatted", map[any]int{nil: 0, &formatted: 8},
				"failures", map[struct{ Errors [1]error }]int{{Errors: [1]error{failure}}: 9},
				"plain", map[any]int{plain: 10, (*bytes.Buffer)(nil): 11},
			)
		}
		var got, want bytes.Buffer
		standard := bind(slog.New(slog.NewTextHandler(&want, nil)), redact.Marker)
		handler := slog.NewTextHandler(&got, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
				if attr.Key == "plain" {
					if values, ok := attr.Value.Any().(map[any]int); !ok || values[plain] != 10 {
						t.Errorf("lost the original pointer key in %v", attr.Value)
					}
				}
				return attr
			},
		})
		log := bind(WithRedaction(slog.New(handler)), path)
		label.Reset()
		formatted = "later"
		failure.Path = "changed"
		t.Cleanup(redact.RegisterDynamicSecret(path))
		record := slog.Record{Message: "rebound"}
		if err := standard.Handler().Handle(t.Context(), record); err != nil {
			t.Fatal(err)
		}
		if err := log.Handler().Handle(t.Context(), record); err != nil {
			t.Fatal(err)
		}
		if got.String() != want.String() {
			t.Fatalf("rebound map keys = %q, want standard text %q", got.String(), want.String())
		}
	})

	t.Run("Should refresh a masked parent without reading a later mutation from a text child", func(t *testing.T) {
		t.Parallel()
		const original = "runtime-opaque-parent-material"
		var output bytes.Buffer
		parent := WithRedaction(slog.New(slog.NewTextHandler(&output, nil))).With("path", original)
		unregister := redact.RegisterDynamicSecret(original)
		t.Cleanup(unregister)
		value := &privateLogValue{data: []byte("original")}
		child := parent.WithGroup("scope").With("extra", value)
		value.data[0] = 'x'
		child.Info("registered")
		unregister()
		child.Info("after")

		lines := strings.Split(strings.TrimSpace(output.String()), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], "path="+redact.Marker) ||
			!strings.Contains(lines[1], "path="+original) {
			t.Fatalf("parent did not track registration changes: %s", output.String())
		}
		for _, line := range lines {
			if !strings.Contains(line, "scope.extra=original") {
				t.Fatalf("lost the bound text representation: %s", line)
			}
		}
	})

	t.Run("Should expose identical concrete values to ReplaceAttr before and after a rebind", func(t *testing.T) {
		t.Parallel()
		type detail struct{ Values []int }
		var output bytes.Buffer
		plain := new(int)
		handler := slog.NewJSONHandler(&output, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
				switch value := attr.Value.Any().(type) {
				case json.Number:
					return slog.String(attr.Key, "number="+value.String())
				case *bytes.Buffer:
					return slog.String(attr.Key, "buffer="+value.String())
				case *big.Float:
					return slog.String(attr.Key, "float="+value.Text('f', 2))
				case map[any]int:
					return slog.Int(attr.Key, value[plain])
				case *detail:
					if value != nil && len(value.Values) == 1 && value.Values[0] == 7 {
						return slog.String(attr.Key, "bound detail")
					}
				}
				return attr
			},
		})
		data := &detail{Values: []int{7}}
		buffer := bytes.NewBufferString("original")
		number := big.NewFloat(3.25)
		log := WithRedaction(slog.New(handler)).With("bound", json.Number("42"), "extra", data,
			"buffer", buffer, "floating", number, "identity", map[any]int{plain: 7})
		data.Values[0] = 9
		buffer.Bytes()[0] = 'x'
		number.SetFloat64(7.5)
		log.Info("first", "record", json.Number("42"))
		t.Cleanup(redact.RegisterDynamicSecret("runtime-number-test-material"))
		log.Info("second", "record", json.Number("42"))

		decoder := json.NewDecoder(&output)
		for i := range 2 {
			var got struct {
				Bound, Record, Extra, Buffer, Floating string
				Identity                               int
			}
			if err := decoder.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.Bound != "number=42" || got.Record != got.Bound || got.Extra != "bound detail" ||
				got.Buffer != "buffer=original" || got.Floating != "float=3.25" || got.Identity != 7 {
				t.Fatalf("record %d changed ReplaceAttr values: %+v", i, got)
			}
		}
	})

	t.Run(
		"Should capture nested mutable attributes at binding and recheck that snapshot on registration",
		func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			const original = "runtime-object-test-material"
			payload := map[string]any{"note": original, "attempt": 1}
			log := WithRedaction(slog.New(slog.NewJSONHandler(&output, nil))).
				With(slog.Group("context", slog.Any("payload", payload)))
			payload["note"] = "later"
			log.Warn("first")
			unregister := redact.RegisterDynamicSecret(original)
			t.Cleanup(unregister)
			log.Warn("second")
			unregister()
			log.Warn("third")

			decoder := json.NewDecoder(&output)
			for i, want := range []string{original, redact.Marker, original} {
				var got struct {
					Context struct {
						Payload struct {
							Note    string
							Attempt int
						}
					}
				}
				if err := decoder.Decode(&got); err != nil {
					t.Fatal(err)
				}
				if got.Context.Payload.Note != want || got.Context.Payload.Attempt != 1 {
					t.Fatalf("warning %d lost the bound payload: %+v", i, got)
				}
			}
		},
	)

	t.Run(
		"Should replay protected ID callbacks and refresh dynamic fields in either binding order",
		func(t *testing.T) {
			t.Parallel()
			const value = "runtime-protected-scope-value"
			var output bytes.Buffer
			phase := "before"
			handler := slog.NewJSONHandler(&output, &slog.HandlerOptions{
				ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
					if attr.Key == "session_id" {
						return slog.String(attr.Key, phase+"-"+attr.Value.String())
					}
					return attr
				},
			})
			root := WithRedaction(slog.New(handler))
			scopes := []*slog.Logger{
				root.With("session_id", value, "run_id", value).With("path", value),
				root.With("path", value).With("session_id", value, "run_id", value),
				root.With("session_id", value, "run_id", value, "path", value),
			}
			emit := func() {
				for _, log := range scopes {
					log.Info(value, "detail", value)
				}
			}
			emit()
			unregister := redact.RegisterDynamicSecret(value)
			t.Cleanup(unregister)
			phase = "registered"
			emit()
			unregister()
			phase = "after"
			emit()

			decoder := json.NewDecoder(&output)
			for _, stage := range []string{"before", "registered", "after"} {
				want := value
				if stage == "registered" {
					want = redact.Marker
				}
				for i := range scopes {
					var got map[string]string
					if err := decoder.Decode(&got); err != nil {
						t.Fatal(err)
					}
					if got["session_id"] != stage+"-"+value || got["run_id"] != value ||
						got["path"] != want || got["msg"] != want || got["detail"] != want {
						t.Fatalf("%s scope %d lost callback output or redaction: %v", stage, i, got)
					}
				}
			}
		},
	)

	t.Run("Should preserve repeated scoped warnings across secret registration changes", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		const value = "runtime-log-test-material"
		log := WithRedaction(slog.New(slog.NewJSONHandler(&output, nil))).
			With("component", "session", "path", value).WithGroup("scope").With("location", value)
		warn := func() {
			log.Warn("missing root", "session_id", value, "path", value,
				slog.Group("details", "api_key", "hidden", "reason", value))
		}
		warn()
		unregister := redact.RegisterDynamicSecret(value)
		t.Cleanup(unregister)
		warn()
		warn()
		unregister()
		warn()

		decoder := json.NewDecoder(&output)
		for i, want := range []string{value, redact.Marker, redact.Marker, value} {
			var got map[string]any
			if err := decoder.Decode(&got); err != nil {
				t.Fatalf("decode warning %d: %v", i, err)
			}
			delete(got, "time")
			expected := map[string]any{
				"level": "WARN", "msg": "missing root", "component": "session", "path": want,
				"scope": map[string]any{
					"location": want, "session_id": value, "path": want,
					"details": map[string]any{"api_key": redact.Marker, "reason": want},
				},
			}
			if !reflect.DeepEqual(got, expected) {
				t.Fatalf("warning %d = %#v, want %#v", i, got, expected)
			}
		}
		if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
			t.Fatalf("expected end of warning stream, got %v", err)
		}
	})

	t.Run("Should preserve order and redact attributes beyond the inline buffer", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		log := WithRedaction(slog.New(slog.NewJSONHandler(&output, nil)))
		log.Info("wide", "a", 1, "b", true, "c", 3, "d", 4, "e", 5, "f", 6, "g", 7, "h", 8,
			"API-Key", "hidden", "detail", "password=hidden", "a", 2)
		const want = `"a":1,"b":true,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,` +
			`"API-Key":"[REDACTED]","detail":"password=[REDACTED]","a":2`
		if !strings.Contains(output.String(), want) {
			t.Fatalf("wide record = %s, want ordered attributes %s", output.String(), want)
		}
	})

	t.Run("Should check Enabled directly on child loggers without rebinding attributes", func(t *testing.T) {
		t.Parallel()

		var withAttrsCalls atomic.Int64
		var withGroupCalls atomic.Int64
		var output bytes.Buffer
		inner := &countingSlogHandler{
			Handler:        slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelInfo}),
			withAttrsCalls: &withAttrsCalls,
			withGroupCalls: &withGroupCalls,
		}
		const secretValue = "disabled-enabled-check-secret"
		child := WithRedaction(slog.New(inner)).
			With("component", "session", "path", secretValue).
			WithGroup("scope").
			With("detail", secretValue)

		attrsBefore := withAttrsCalls.Load()
		groupsBefore := withGroupCalls.Load()

		unregister := redact.RegisterDynamicSecret(secretValue)
		t.Cleanup(unregister)

		// Disabled Debug logs on child loggers must not rebind attributes or groups.
		for range 10 {
			child.Debug("ignored debug event", "k", "v")
		}
		if got := withAttrsCalls.Load(); got != attrsBefore {
			t.Fatalf("disabled Debug triggered %d WithAttrs rebinds, want 0", got-attrsBefore)
		}
		if got := withGroupCalls.Load(); got != groupsBefore {
			t.Fatalf("disabled Debug triggered %d WithGroup rebinds, want 0", got-groupsBefore)
		}

		// Enabled Warn log must still rebind and redact the newly registered secret.
		child.Warn("visible warning")
		if strings.Contains(output.String(), secretValue) {
			t.Fatalf("enabled Warn leaked registered secret: %s", output.String())
		}
		if !strings.Contains(output.String(), redact.Marker) {
			t.Fatalf("enabled Warn missing redaction marker: %s", output.String())
		}
	})
}

type countingSlogHandler struct {
	slog.Handler
	withAttrsCalls *atomic.Int64
	withGroupCalls *atomic.Int64
}

func (h *countingSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.withAttrsCalls.Add(1)
	return &countingSlogHandler{
		Handler:        h.Handler.WithAttrs(attrs),
		withAttrsCalls: h.withAttrsCalls,
		withGroupCalls: h.withGroupCalls,
	}
}

func (h *countingSlogHandler) WithGroup(name string) slog.Handler {
	h.withGroupCalls.Add(1)
	return &countingSlogHandler{
		Handler:        h.Handler.WithGroup(name),
		withAttrsCalls: h.withAttrsCalls,
		withGroupCalls: h.withGroupCalls,
	}
}
