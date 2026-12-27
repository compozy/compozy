package terminal

// Suite: terminal wait engine.
// Invariant: waits wake from output/exit revisions and report observed state without inventing success or failure.
// Boundary IN: process/output state changes. Boundary OUT: WaitResult reasons.

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
)

func TestWaitEngineContract(t *testing.T) {
	t.Parallel()

	t.Run("Should return the process exit code after durable finalization [UT-050]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		code := 7
		starter.latest().complete(terminalExit("exited", &code, nil))
		result, err := handle.Wait(t.Context(), WaitCondition{Until: "exit"})
		if err != nil {
			t.Fatalf("Wait(exit) error = %v", err)
		}
		if result.Reason != "exit" || result.ExitCode == nil || *result.ExitCode != 7 {
			t.Fatalf("Wait(exit) = %#v", result)
		}
	})

	t.Run("Should wake on a matching output revision without timer polling [UT-051]", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			manager, starter, _ := newTestManager(t, DefaultSettings())
			handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
			viewer, err := handle.Attach(t.Context(), AttachOptions{
				Mode: "read", Flow: "ack",
				Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			})
			if err != nil {
				t.Fatalf("Attach() error = %v", err)
			}
			t.Cleanup(func() {
				if err := viewer.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			})
			assertAttachedFrame(t, receiveSubscriptionFrame(t, viewer), 0, false)
			// Fill the ACK window before timing Wait; leave every output frame unacknowledged.
			if err := starter.latest().emit(bytes.Repeat([]byte("x"), terminalwire.AckHighWatermark)); err != nil {
				t.Fatalf("emit(stalled viewer setup) error = %v", err)
			}
			waitForTerminalTail(t, handle, "setup output did not fill the ACK window", func(tail *ReadResult) bool {
				return tail.Seq == terminalwire.AckHighWatermark &&
					viewer.(*subscription).queue.PendingBytes() >= terminalwire.AckHighWatermark
			})
			// Settle the emulator before measuring the revision wake under a stalled viewer.
			probe := []byte("settled\r\n")
			probeDone := make(chan error, 1)
			go func() { probeDone <- starter.latest().emit(probe) }()
			setupCtx, cancelSetup := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancelSetup()
			waitForTerminalTail(t, handle, "setup probe or screen did not settle", func(tail *ReadResult) bool {
				wantSeq := uint64(terminalwire.AckHighWatermark + len(probe))
				if tail.Seq != wantSeq {
					return false
				}
				screen, err := handle.Screen(setupCtx, ReadOptions{View: terminalViewScreen})
				if err != nil {
					t.Fatalf("Screen(stalled viewer setup) error = %v", err)
				}
				return !screen.Busy && screen.Seq == wantSeq
			})
			if err := <-probeDone; err != nil {
				t.Fatalf("emit(setup probe) error = %v", err)
			}
			type waitOutcome struct {
				result *WaitResult
				err    error
			}
			waitCtx, cancelWait := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancelWait()
			resultDone := make(chan waitOutcome, 1)
			waitStarted := make(chan struct{})
			go func() {
				close(waitStarted)
				result, err := handle.Wait(waitCtx, WaitCondition{Until: "match", Pattern: "ready-[0-9]+"})
				resultDone <- waitOutcome{result: result, err: err}
			}()
			<-waitStarted
			emitDone := make(chan error, 1)
			go func() { emitDone <- starter.latest().emit([]byte("ready-42\r\n")) }()
			select {
			case outcome := <-resultDone:
				if outcome.err != nil || outcome.result.Reason != "match" {
					t.Fatalf("Wait(match) = %#v error=%v", outcome.result, outcome.err)
				}
				if err := <-emitDone; err != nil {
					t.Fatalf("emit() error = %v", err)
				}
			case <-time.After(200 * time.Millisecond):
				t.Fatal("matching output did not wake wait")
			}
		})
	})

	t.Run("Should match exactly like a full scan while rescanning only new output", func(t *testing.T) {
		t.Parallel()
		filler := bytes.Repeat([]byte("log line\n"), (80<<10)/9)
		cases := []struct {
			name    string
			pattern string
			chunks  []string
			want    []bool
		}{
			{
				name: "line-local pattern split across chunks", pattern: `ready-[0-9]+`,
				chunks: []string{"noise rea", "dy-42\r\n"}, want: []bool{false, true},
			},
			{
				name: "multiline pattern spanning more than the old overlap", pattern: `(?s)BEGIN.*READY`,
				chunks: []string{"BEGIN\n" + string(filler), "READY\n"}, want: []bool{false, true},
			},
			{
				name: "begin-of-text anchor never matches at a rescan boundary", pattern: `^ready`,
				chunks: []string{string(filler), "ready\n"}, want: []bool{false, false},
			},
			{
				name: "output retained before the wait", pattern: `ready-1`,
				chunks: []string{"ready-1 before the wait\n"}, want: []bool{true},
			},
		}
		for _, tc := range cases {
			matcher := regexp.MustCompile(tc.pattern)
			ring := NewRing(1 << 20)
			scan := newMatchScanner(matcher)
			for index, chunk := range tc.chunks {
				ring.Append([]byte(chunk))
				full, _ := ring.Snapshot()
				got := scan.matches(ring)
				if got != tc.want[index] || got != matcher.Match(full) {
					t.Fatalf("%s: chunk %d matches = %v, want %v (full scan %v)",
						tc.name, index, got, tc.want[index], matcher.Match(full))
				}
				if got {
					break // a wait returns on its first match
				}
			}
		}
	})

	t.Run("Should match across hidden input markers and retained output lines", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(512)
		ring.Append([]byte("next\nresult: "))
		scanner := newMatchScanner(regexp.MustCompile("result: hidden input · 4 characters ready"))
		if scanner.matches(ring) {
			t.Fatal("matched before the marker was written")
		}
		ring.AppendRedactedInput(4)
		ring.Append([]byte(" ready\n"))
		if !scanner.matches(ring) {
			t.Fatal("match spanning three output segments was missed")
		}
	})

	for _, tc := range []struct {
		name    string
		pattern string
		chunks  []string
		window  matchWindow
	}{
		{
			name:    "Should match the final prompt after trimming a colored line and splitting UTF-8",
			pattern: `pronto-€[0-9]+$`, window: matchFinalLine,
			chunks: []string{"\x1b[32mold output that exceeds the ring capacity\x1b[0m\npronto-\xe2", "\x82\xac42"},
		},
		{
			name:    "Should recognize an empty final line after a newline",
			pattern: `(?m)^\z`, window: matchFinalLine,
			chunks: []string{"old\npartial", "\n"},
		},
		{
			name:    "Should retain earlier matches with a multiline dollar anchor",
			pattern: `(?m)ready$`, window: matchEachLine,
			chunks: []string{"ready\nmore"},
		},
		{
			name:    "Should retain earlier matches when only one alternative has an end anchor",
			pattern: `ready|done\z`, window: matchEachLine,
			chunks: []string{"ready\nmore"},
		},
		{
			name:    "Should preserve a required newline before the end anchor",
			pattern: `ready\nmore\z`, window: matchFullOutput,
			chunks: []string{"ready\n", "more"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ring := NewRing(32)
			matcher := regexp.MustCompile(tc.pattern)
			scan := newMatchScanner(matcher)
			if scan.window != tc.window {
				t.Fatalf("match window = %d, want %d", scan.window, tc.window)
			}
			for i, chunk := range tc.chunks {
				ring.Append([]byte(chunk))
				full, _ := ring.Snapshot()
				want := i == len(tc.chunks)-1
				if got := scan.matches(ring); got != want || got != matcher.Match(full) {
					t.Fatalf("chunk %d matches = %v, want %v (full scan %v)", i, got, want, matcher.Match(full))
				}
			}
		})
	}

	t.Run("Should match the final line across a new hidden input marker", func(t *testing.T) {
		t.Parallel()
		ring := NewRing(256)
		ring.Append([]byte("earlier\nresult: "))
		matcher := regexp.MustCompile(`result: hidden input · 4 characters ready\z`)
		scan := newMatchScanner(matcher)
		if scan.matches(ring) {
			t.Fatal("matched before the hidden input")
		}
		ring.AppendRedactedInput(4)
		ring.Append([]byte(" ready"))
		full, _ := ring.Snapshot()
		if got := scan.matches(ring); !got || got != matcher.Match(full) {
			t.Fatalf("marker match = %v, full scan = %v", got, matcher.Match(full))
		}
	})

	t.Run("Should rescan only from the last line start for line-local patterns", func(t *testing.T) {
		t.Parallel()
		if patternWindow(`ready-[0-9]+$`) != matchFinalLine || patternWindow(`(?s)a.*b`) != matchFullOutput ||
			patternWindow(`a\sb`) != matchFullOutput || patternWindow(`\Astart`) != matchFullOutput ||
			patternWindow(`[^x]+`) != matchFullOutput {
			t.Fatal("patternWindow misclassified a pattern")
		}
		ring := NewRing(1 << 20)
		scan := newMatchScanner(regexp.MustCompile(`ready`))
		ring.Append([]byte("first line\nsecond partial"))
		if scan.matches(ring) {
			t.Fatal("matched before the pattern arrived")
		}
		if want := uint64(len("first line\n")); scan.lineStart != want {
			t.Fatalf("lineStart = %d, want %d", scan.lineStart, want)
		}
	})

	t.Run("Should distinguish timeout idle and still-running states [UT-052]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		if err := starter.latest().emit([]byte("alpha\rZ")); err != nil {
			t.Fatalf("emit(before timeout) error = %v", err)
		}
		tail := waitForTerminalTail(
			t,
			handle,
			"timeout fixture output did not reach terminal tail",
			func(tail *ReadResult) bool {
				return tail.Content == "alpha\rZ"
			},
		)
		expectedScreen, err := handle.Screen(t.Context(), ReadOptions{View: terminalViewScreen})
		if err != nil {
			t.Fatalf("Screen(timeout fixture) error = %v", err)
		}
		if expectedScreen.Content == tail.Content {
			t.Fatalf(
				"timeout fixture screen/tail = %q/%q, want distinct VT rendering",
				expectedScreen.Content,
				tail.Content,
			)
		}
		timedOut, err := handle.Wait(t.Context(), WaitCondition{Until: "exit", TimeoutMs: 25})
		if err != nil || timedOut == nil || timedOut.Reason != "timeout" ||
			!timedOut.Untrusted || timedOut.Screen != expectedScreen.Content {
			t.Fatalf("Wait(timeout) = %#v error=%v", timedOut, err)
		}
		idle, err := handle.Wait(t.Context(), WaitCondition{Until: "idle", TimeoutMs: 600})
		if err != nil || idle.Reason != "idle" {
			t.Fatalf("Wait(idle) = %#v error=%v", idle, err)
		}

		stop := make(chan struct{})
		tickerDone := make(chan struct{})
		go func() {
			defer close(tickerDone)
			ticker := time.NewTicker(50 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					if emitErr := starter.latest().emit([]byte(".")); emitErr != nil {
						return
					}
				}
			}
		}()
		holding, err := handle.Wait(t.Context(), WaitCondition{Until: "idle"})
		close(stop)
		<-tickerDone
		if err != nil || holding.Reason != "still_running" {
			t.Fatalf("Wait(holding) = %#v error=%v", holding, err)
		}
	})

	t.Run("Should return once when the terminal starts to wait for the operator", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithClock(clock.Now))
		target, proc := openAgentShell(t, manager, starter)
		type waitOutcome struct {
			result *WaitResult
			err    error
		}
		waited := make(chan waitOutcome, 1)
		go func() {
			result, err := target.Wait(t.Context(), WaitCondition{Until: "exit", ReturnOnInput: true})
			waited <- waitOutcome{result: result, err: err}
		}()
		proc.setForeground(42)
		proc.hideInputEcho()
		emitPrompt(t, target, proc, "Password: ", "Password:")
		for range hiddenPromptSamples {
			clock.advance(hiddenPromptQuiet)
			manager.watchTerminals(t.Context(), nil)
		}
		select {
		case early := <-waited:
			if early.err != nil || early.result.Reason != terminalWaitStillRunning || !early.result.InputPending ||
				early.result.ExitCode != nil {
				t.Fatalf("Wait() = %#v error=%v, want an early return with pending input", early.result, early.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Wait() did not return for the detected request")
		}
		read, err := target.Screen(t.Context(), ReadOptions{View: terminalViewScreen})
		if err != nil || !read.InputPending {
			t.Fatalf("Screen() = %#v error=%v, want pending input", read, err)
		}
		// The agent already knows this request, so another wait must not spin.
		again, err := target.Wait(t.Context(), WaitCondition{Until: "exit", TimeoutMs: 25, ReturnOnInput: true})
		if err != nil || again.Reason != "timeout" || !again.InputPending {
			t.Fatalf("Wait(again) = %#v error=%v, want a timeout with pending input", again, err)
		}
		plain, err := target.Wait(t.Context(), WaitCondition{Until: "exit", TimeoutMs: 25})
		if err != nil || plain.Reason != "timeout" {
			t.Fatalf("Wait(without ReturnOnInput) = %#v error=%v, want a timeout", plain, err)
		}
	})

	t.Run("Should preserve the caller cancellation cause", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		cause := errors.New("turn canceled")
		waitCtx, cancel := context.WithCancelCause(t.Context())
		cancel(cause)
		result, err := handle.Wait(waitCtx, WaitCondition{Until: "exit"})
		if result != nil || !errors.Is(err, cause) {
			t.Fatalf("Wait(canceled) = %#v error=%v, want caller cause", result, err)
		}
	})

	t.Run("Should report a dead output stream as stalled and enforce idle debounce [UT-054]", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		item := handle.(*session)
		item.markReaderEnded()
		result, err := handle.Wait(t.Context(), WaitCondition{Until: "match", Pattern: "never"})
		if err != nil || result.Reason != "stalled" {
			t.Fatalf("Wait(stalled) = %#v error=%v", result, err)
		}

		managerTwo, _, _ := newTestManager(t, DefaultSettings())
		handleTwo := openTestTerminal(t, managerTwo, "workspace-a", "profile-a")
		started := time.Now()
		result, err = handleTwo.Wait(t.Context(), WaitCondition{Until: "idle"})
		elapsed := time.Since(started)
		const expectedIdleDebounce = 300 * time.Millisecond
		const expectedIdleMaximum = 700 * time.Millisecond
		const schedulerTolerance = 75 * time.Millisecond
		if err != nil || result.Reason != "idle" || elapsed < expectedIdleDebounce-schedulerTolerance ||
			elapsed > expectedIdleMaximum+schedulerTolerance {
			t.Fatalf("Wait(idle) = %#v error=%v elapsed=%s", result, err, elapsed)
		}
	})
}
