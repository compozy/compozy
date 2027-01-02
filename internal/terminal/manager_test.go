package terminal

// Suite: terminal registry and lifecycle.
// Invariant: terminal access is opaque across workspace/profile scopes, admission is atomic, and every removal drains the process.
// Boundary IN: domain manager operations. Boundary OUT: process substrate, toolruntime registration, and terminal events.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
	"github.com/compozy/compozy/internal/toolruntime"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// An authenticated prompt and a verified process snapshot are both required for admission.
func openIdlePrompt(t *testing.T, options ...Option) (*session, *fakeProc, Actor, string) {
	t.Helper()
	manager, starter, _ := newTestManager(t, DefaultSettings(), options...)
	target := openTestTerminal(t, manager, "workspace-a", "profile-a").(*session)
	proc := starter.latest()
	proc.mu.Lock()
	proc.processActivity = terminalpty.ProcessActivity{Verified: true}
	proc.mu.Unlock()
	target.consumeMarkerFacts([]MarkerFacts{{Kind: "P", Cwd: "/tmp"}})
	info := target.Info()
	actor := Actor{Kind: ActorKindHuman, ID: "closing-operator", ProfileID: info.ProfileID}
	idle, err := manager.Activity(t.Context(), info.WS, info.ProfileID, info.ID)
	if err != nil || idle.State != ActivityIdle {
		t.Fatalf("initial prompt = %+v, %v", idle, err)
	}
	return target, proc, actor, idle.Revision
}

// TestPromptReconciliation covers the input that one primary prompt acknowledges.
func TestPromptReconciliation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		command string
		input   []string
	}{
		{"interactive input", "cat\r", []string{"first\n", "second\n", "\x04"}},
		{"a compound command", "if true; then\n:\nfi\n", nil},
		{"a shell builtin", "read answer\r", []string{"yes\n"}},
		{"a bracketed paste", "\x1b[200~echo a\necho b\x1b[201~\r", nil},
	} {
		t.Run("Should return to idle after "+tc.name, func(t *testing.T) {
			t.Parallel()
			target, _, actor, _ := openIdlePrompt(t)
			if err := target.Write(t.Context(), actor, []byte(tc.command)); err != nil {
				t.Fatal(err)
			}
			target.consumeMarkerFacts([]MarkerFacts{{Kind: "S", Command: tc.command}})
			for _, line := range tc.input {
				if err := target.Write(t.Context(), actor, []byte(line)); err != nil {
					t.Fatal(err)
				}
			}
			if active, err := target.inspectActivity(t.Context(), ""); err != nil || active.State != ActivityBusy {
				t.Fatalf("running command = %+v, %v", active, err)
			}
			target.consumeMarkerFacts([]MarkerFacts{{Kind: "F", Exit: new(0)}, {Kind: "P", Cwd: "/tmp"}})
			if idle, err := target.inspectActivity(t.Context(), ""); err != nil || idle.State != ActivityIdle {
				t.Fatalf("completed command = %+v, %v", idle, err)
			}
		})
	}

	t.Run("Should account only for the delivered prefix of a partial write", func(t *testing.T) {
		t.Parallel()
		target, proc, actor, _ := openIdlePrompt(t)
		const prefix = "echo ready"
		proc.failNextWriteAfter(len(prefix), io.ErrUnexpectedEOF)
		err := target.Write(t.Context(), actor, []byte(prefix+"\nread answer\n"))
		if !errors.Is(err, io.ErrUnexpectedEOF) || proc.inputString() != prefix {
			t.Fatalf("partial write = %q, %v", proc.inputString(), err)
		}
		if idle, err := target.inspectActivity(t.Context(), ""); err != nil || idle.State != ActivityIdle {
			t.Fatalf("undelivered newlines changed activity = %+v, %v", idle, err)
		}
	})
}

// TestConditionalHangup covers provisional admission and attribution after signal delivery.
func TestConditionalHangup(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"write", "recording"} {
		t.Run("Should cancel a provisional close for a concurrent "+operation, func(t *testing.T) {
			t.Parallel()
			target, proc, actor, revision := openIdlePrompt(t)
			info := target.Info()
			entered, release := make(chan struct{}), make(chan struct{})
			proc.beforeHangup = func() { close(entered); <-release }
			done := make(chan error, 1)
			go func() {
				_, err := target.manager.CloseIfIdle(t.Context(), info.WS, info.ID, actor, SignalHUP, revision)
				done <- err
			}()
			select {
			case <-entered:
			case err := <-done:
				t.Fatalf("premature close = %v", err)
			case <-time.After(5 * time.Second):
				close(release)
				t.Fatal("close did not reach the final probe")
			}
			var err error
			if operation == "write" {
				err = target.Write(t.Context(), actor, []byte("read answer\r"))
			} else {
				_, err = target.StartRecording(t.Context(), actor)
			}
			close(release)
			if closeErr := <-done; err != nil || !errors.Is(closeErr, ErrActivityChanged) || target.Info().Exit != nil {
				t.Fatalf("activity = %v, close = %v, exit = %+v", err, closeErr, target.Info().Exit)
			}
			if operation == "write" && proc.inputString() != "read answer\r" {
				t.Fatalf("delivered input = %q", proc.inputString())
			}
			if operation == "recording" {
				if _, err := target.StopRecording(t.Context(), actor); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for _, outcome := range []string{"caller cancellation", "grace expiry", "failed signal"} {
		t.Run("Should report the actual close actor after "+outcome, func(t *testing.T) {
			t.Parallel()
			assertConditionalCloseActor(t, outcome)
		})
	}
}

func assertConditionalCloseActor(t *testing.T, outcome string) {
	t.Helper()
	bus := NewNotifier(nil)
	closed := make(chan Event, 1)
	bus.Observe(func(_ context.Context, event Event) {
		if event.Kind == EventKindClosed {
			closed <- event
		}
	})
	target, proc, actor, revision := openIdlePrompt(t, WithNotifier(bus), WithCloseProbeTimeout(time.Hour))
	info := target.Info()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	wantErr, wantActor, wantReason := ErrActivityChanged, actor, "operator_close"
	if outcome == "failed signal" {
		wantErr, wantActor, wantReason = io.ErrClosedPipe, target.origin, "exited"
		proc.failKill(wantErr)
	} else {
		if outcome == "caller cancellation" {
			wantErr = context.Canceled
		}
		proc.afterHangup = func(probe context.Context) {
			want, _ := ctx.Deadline()
			if got, ok := probe.Deadline(); !ok || !got.Equal(want) {
				t.Errorf("probe deadline = %v, want shorter caller deadline %v", got, want)
			}
			if outcome == "caller cancellation" {
				cancel()
			}
		}
	}
	_, err := target.manager.CloseIfIdle(ctx, info.WS, info.ID, actor, SignalHUP, revision)
	proc.failKill(nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("close = %v, want %v", err, wantErr)
	}
	proc.complete(terminalpty.Exit{Cause: "exited", Code: new(0)})
	event := receiveTerminalEvent(t, closed)
	if !sameActor(event.Actor, wantActor) || event.Reason != wantReason {
		t.Fatalf("close event = %+v, want actor %+v and reason %q", event, wantActor, wantReason)
	}
}

func testRemoteActor() Actor {
	return Actor{
		Kind:      ActorKindRemoteAgent,
		ID:        "agent",
		ProfileID: "profile-a",
		SenderKey: "cmp:studio/session-child",
		Remote: &RemoteOwner{
			ComputerID:   "studio",
			ComputerName: "Studio",
			SessionID:    "session-child",
			AgentName:    "agent",
			Title:        "Build",
		},
	}
}

// TestManagerAdmissionAndScope verifies terminal admission, actor identity, and workspace isolation across launch paths.
func TestManagerAdmissionAndScope(t *testing.T) {
	t.Parallel()
	t.Run("Should count only human input before the PTY write completes", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		item, proc, actor, _ := openIdlePrompt(t, WithClock(clock.Now))
		for _, other := range []Actor{testAgentActor(), {Kind: ActorKindSystem, ID: "system", ProfileID: actor.ProfileID}} {
			if err := item.Write(t.Context(), other, []byte("x")); err != nil {
				t.Fatal(err)
			}
		}
		if at := item.manager.LastOperatorInputAt(); !at.IsZero() {
			t.Fatalf("automated input changed the operator time to %v", at)
		}
		started, release := make(chan struct{}), make(chan struct{})
		proc.blockWrites(started, release, nil)
		done := make(chan error, 1)
		go func() { done <- item.Write(t.Context(), actor, []byte("x")) }()
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("write returned before the PTY received input: %v", err)
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("operator input did not reach the PTY")
		}
		at := item.manager.LastOperatorInputAt()
		close(release)
		if err := <-done; err != nil || !at.Equal(clock.Now()) {
			t.Fatalf("operator time during write = %v, want %v, write error = %v", at, clock.Now(), err)
		}
	})

	t.Run("Should expose only successful operator input in live snapshots", func(t *testing.T) {
		t.Parallel()
		item, _, actor, _ := openIdlePrompt(t)
		first := item.manager.LiveTerminals()
		if len(first) != 1 || !first[0].LastOperatorInputAt.IsZero() {
			t.Fatalf("before input = %+v", first)
		}
		if err := item.Write(t.Context(), actor, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if rows := item.manager.LiveTerminals(); len(rows) != 1 || rows[0].LastOperatorInputAt.IsZero() {
			t.Fatalf("after input = %+v", rows)
		}
		if _, err := item.manager.Close(t.Context(), first[0].WS, first[0].ID, actor, SignalHUP); err != nil {
			t.Fatal(err)
		}
		if rows := item.manager.LiveTerminals(); len(rows) != 0 {
			t.Fatalf("after close = %+v", rows)
		}
	})

	t.Run("Should pace only agent commands under pressure and preserve a canceled slot", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var pressured atomic.Bool
			pressured.Store(true)
			manager := &Service{}
			if err := WithAgentCommandPacing(2, time.Second, pressured.Load)(manager); err != nil {
				t.Fatal(err)
			}
			wait := manager.commandPace.wait
			start := time.Now()
			for _, kind := range []ActorKind{ActorKindAgent, ActorKindAgent, ActorKindHuman, ActorKindSystem} {
				if err := wait(t.Context(), Actor{Kind: kind}); err != nil {
					t.Fatal(err)
				}
			}
			if elapsed := time.Since(start); elapsed != 0 {
				t.Fatalf("initial burst waited %v", elapsed)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- wait(ctx, testAgentActor()) }()
			synctest.Wait()
			cancel()
			if err := <-result; !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled command returned %v", err)
			}
			for range 2 {
				if err := wait(t.Context(), testAgentActor()); err != nil {
					t.Fatal(err)
				}
			}
			pressured.Store(false)
			if err := wait(t.Context(), testAgentActor()); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed != minimumExecYield {
				t.Fatalf("next burst waited %v, want %v", elapsed, minimumExecYield)
			}
		})
	})

	t.Run("Should release a delayed start at its budget and cancel waiting commands before launch", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			const budget = minimumExecYield / 2
			manager, starter, _ := newTestManager(
				t,
				DefaultSettings(),
				WithAgentCommandPacing(1, budget, func() bool { return true }),
			)
			actor := testAgentActor()
			start := time.Now()
			for range 2 {
				if err := manager.commandPace.wait(t.Context(), actor); err != nil {
					t.Fatal(err)
				}
			}
			if elapsed := time.Since(start); elapsed != budget {
				t.Fatalf("waited %v, want %v", elapsed, budget)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			cause := fmt.Errorf("command owner stopped: %w", context.Canceled)
			result := make(chan error, 2)
			go func() {
				_, err := manager.Exec(ctx, ExecRequest{WS: "workspace-a", Actor: actor, Command: "printf"})
				result <- err
			}()
			go func() {
				_, err := manager.OpenPipe(ctx, PipeRequest{WS: "workspace-a", Actor: actor, Argv: []string{"printf"}})
				result <- err
			}()
			synctest.Wait()
			cancel(cause)
			for range 2 {
				if err := <-result; !errors.Is(err, cause) || !errors.Is(err, context.Canceled) {
					t.Fatalf("waiting command returned %v, want %v", err, cause)
				}
			}
			if len(starter.started) != 0 {
				t.Fatal("a canceled command reached the process launcher")
			}
		})
	})

	t.Run("Should close only the idle prompt observed by the operator", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		info := handle.Info()
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: info.ProfileID}
		proc := starter.latest()
		setProcesses := func(value terminalpty.ProcessActivity) {
			proc.mu.Lock()
			proc.processActivity = value
			proc.mu.Unlock()
		}
		read := func(state ActivityState, reasons ...ActivityReason) Activity {
			t.Helper()
			got, err := manager.Activity(t.Context(), info.WS, info.ProfileID, info.ID)
			if err != nil || got.State != state || !slices.Equal(got.Reasons, reasons) {
				t.Fatalf("Activity() = %+v, %v, want %s %v", got, err, state, reasons)
			}
			return got
		}
		refuse := func(revision string) {
			t.Helper()
			exit, err := manager.CloseIfIdle(t.Context(), info.WS, info.ID, actor, SignalHUP, revision)
			if exit != nil || !errors.Is(err, ErrActivityChanged) || handle.Info().State != terminalStateRunning {
				t.Fatalf("CloseIfIdle() = %+v, %v, want a conflict and a live session", exit, err)
			}
		}
		prompt := MarkerFacts{Kind: "P", Cwd: "/new/path"}
		target := handle.(*session)
		read(ActivityUnknown, ReasonUnverified)
		target.consumeMarkerFacts([]MarkerFacts{prompt})
		read(ActivityUnknown, ReasonUnverified)
		setProcesses(terminalpty.ProcessActivity{Verified: true})
		idle := read(ActivityIdle)
		if idle.Cwd != prompt.Cwd || handle.Info().Cwd != info.Cwd {
			t.Fatalf("live cwd = %q, launch cwd = %q", idle.Cwd, handle.Info().Cwd)
		}
		for _, input := range []string{"\x1b[I", "\x1b[O", "\x1b[?1;2c", "\x0c", "\x1b[A"} {
			if err := handle.Write(t.Context(), actor, []byte(input)); err != nil {
				t.Fatal(err)
			}
			read(ActivityIdle)
		}
		if err := handle.Write(t.Context(), actor, []byte("read answer\r")); err != nil {
			t.Fatal(err)
		}
		refuse(idle.Revision)
		target.consumeMarkerFacts([]MarkerFacts{{Kind: "S", Command: "read answer", Cwd: prompt.Cwd}})
		if command := read(ActivityBusy, ReasonCommand).Command; command != "read" {
			t.Fatalf("builtin label = %q, want read without arguments", command)
		}
		target.consumeMarkerFacts([]MarkerFacts{{Kind: "F", Exit: new(0)}, prompt})
		refuse(idle.Revision)
		idle = read(ActivityIdle)
		if idle.Command != "" {
			t.Fatalf("idle prompt retained command %q", idle.Command)
		}
		setProcesses(terminalpty.ProcessActivity{Verified: true, Foreground: true, ForegroundName: "vim"})
		if command := read(ActivityBusy, ReasonForeground).Command; command != "vim" {
			t.Fatalf("foreground label = %q, want vim", command)
		}
		refuse(idle.Revision)
		setProcesses(terminalpty.ProcessActivity{Verified: true, Subprocess: true})
		read(ActivityBusy, ReasonSubprocess)
		refuse(idle.Revision)
		setProcesses(terminalpty.ProcessActivity{})
		refuse(idle.Revision)
		setProcesses(terminalpty.ProcessActivity{Verified: true})
		if _, err := handle.StartRecording(t.Context(), actor); err != nil {
			t.Fatal(err)
		}
		read(ActivityBusy, ReasonRecording)
		refuse(idle.Revision)
		if _, err := handle.StopRecording(t.Context(), actor); err != nil {
			t.Fatal(err)
		}
		refuse(idle.Revision)
		idle = read(ActivityIdle)
		result := make(chan error, 1)
		go func() {
			_, err := handle.RequestInput(t.Context(), actor, InputRequest{Reason: "Continue?"})
			result <- err
		}()
		requests := waitForInputRequests(t, manager, info.WS, store.ReadScope{ProfileID: info.ProfileID}, 1)
		read(ActivityBusy, ReasonPendingInput)
		refuse(idle.Revision)
		if err := handle.RejectInput(t.Context(), actor, requests[0].ID, "cancel"); err != nil {
			t.Fatal(err)
		}
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		refuse(idle.Revision)
		idle = read(ActivityIdle)
		exit, err := manager.CloseIfIdle(t.Context(), info.WS, info.ID, actor, SignalHUP, idle.Revision)
		if err != nil || exit == nil {
			t.Fatalf("CloseIfIdle() = %+v, %v", exit, err)
		}
	})

	t.Run("Should keep typed ahead submissions unverified while the next command is queued", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		target := handle.(*session)
		info := handle.Info()
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: info.ProfileID}
		proc := starter.latest()
		proc.mu.Lock()
		proc.processActivity = terminalpty.ProcessActivity{Verified: true}
		proc.mu.Unlock()
		prompt := MarkerFacts{Kind: "P", Cwd: "/tmp"}
		if err := handle.Write(t.Context(), actor, []byte("echo ready\r\nread answer\n")); err != nil {
			t.Fatal(err)
		}
		proc.inputQueued.Store(true)
		target.consumeMarkerFacts(
			[]MarkerFacts{prompt, {Kind: "S", Command: "echo ready"}, {Kind: "F", Exit: new(0)}, prompt},
		)
		activity, err := manager.Activity(t.Context(), info.WS, info.ProfileID, info.ID)
		if err != nil || activity.State != ActivityUnknown || !slices.Contains(activity.Reasons, ReasonUnverified) {
			t.Fatalf("intermediate prompt = %+v, %v", activity, err)
		}
		_, err = manager.CloseIfIdle(t.Context(), info.WS, info.ID, actor, SignalHUP, activity.Revision)
		if !errors.Is(err, ErrActivityChanged) {
			t.Fatalf("close between submissions = %v", err)
		}
		target.consumeMarkerFacts([]MarkerFacts{{Kind: "S", Command: "read answer"}})
		proc.inputQueued.Store(false)
		if busy, err := target.inspectActivity(t.Context(), ""); err != nil || busy.State != ActivityBusy {
			t.Fatalf("second command = %+v, %v", busy, err)
		}
		target.consumeMarkerFacts([]MarkerFacts{{Kind: "F", Exit: new(0)}, prompt})
		activity, err = manager.Activity(t.Context(), info.WS, info.ProfileID, info.ID)
		if err != nil || activity.State != ActivityIdle {
			t.Fatalf("final prompt = %+v, %v", activity, err)
		}
	})

	t.Run("Should fence resize and preserve input when the final process check detects a child", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		info := handle.Info()
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: info.ProfileID}
		view, err := handle.Attach(t.Context(), AttachOptions{Mode: "write", Actor: actor, Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := view.Close(); err != nil {
				t.Errorf("close viewer: %v", err)
			}
		})
		proc := starter.latest()
		proc.mu.Lock()
		proc.processActivity = terminalpty.ProcessActivity{Verified: true}
		proc.mu.Unlock()
		handle.(*session).consumeMarkerFacts([]MarkerFacts{{Kind: "P", Cwd: "/tmp"}})
		current := func() string {
			t.Helper()
			got, err := manager.Activity(t.Context(), info.WS, info.ProfileID, info.ID)
			if err != nil || got.State != ActivityIdle {
				t.Fatalf("activity = %+v, %v", got, err)
			}
			return got.Revision
		}
		closeIdle := func(revision string) error {
			_, err := manager.CloseIfIdle(t.Context(), info.WS, info.ID, actor, SignalHUP, revision)
			return err
		}
		stale := current()
		if err := view.Resize(120, 32); err != nil {
			t.Fatal(err)
		}
		if err := closeIdle(stale); !errors.Is(err, ErrActivityChanged) {
			t.Fatalf("close after resize = %v", err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		proc.beforeHangup = func() { close(entered); <-release }
		done := make(chan error, 1)
		revision := current()
		go func() { done <- closeIdle(revision) }()
		select {
		case <-entered:
		case err := <-done:
			t.Fatalf("premature close = %v", err)
		case <-time.After(time.Second):
			close(release)
			t.Fatal("close never reached the final process check")
		}
		resizeErr := view.Resize(100, 30)
		writeErr := handle.Write(t.Context(), actor, []byte("read answer\r"))
		proc.mu.Lock()
		proc.processActivity.Subprocess = true
		proc.mu.Unlock()
		close(release)
		if closeErr := <-done; !errors.Is(closeErr, ErrActivityChanged) ||
			!errors.Is(resizeErr, ErrActivityChanged) || writeErr != nil || proc.inputString() != "read answer\r" {
			t.Fatalf("close = %v, resize = %v, input = %v", closeErr, resizeErr, writeErr)
		}
		if handle.Info().Exit != nil {
			t.Fatal("conditional close killed a shell with a new child")
		}
		if err := view.Resize(100, 30); err != nil {
			t.Fatalf("resize after rejected close: %v", err)
		}
	})

	t.Run("Should keep arguments and shell expressions out of the activity label", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ command, name string }{
			{"/usr/bin/git -c token=private", "git"},
			{"\t./bin/node-22.1\tconfig.json", "node-22.1"},
			{"TOKEN=/private/value script", ""},
			{"$(command) --verbose", ""},
			{"app\x1b[31m", ""},
			{"cmd\u202e", ""},
			{strings.Repeat("a", 49), ""},
		} {
			if got := activityCommandName(tc.command); got != tc.name {
				t.Errorf("activityCommandName(%q) = %q, want %q", tc.command, got, tc.name)
			}
		}
	})

	t.Run("Should reject an idle close during a concurrent PTY submission", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		info := handle.Info()
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: info.ProfileID}
		proc := starter.latest()
		proc.mu.Lock()
		proc.processActivity = terminalpty.ProcessActivity{Verified: true}
		proc.mu.Unlock()
		handle.(*session).consumeMarkerFacts([]MarkerFacts{{Kind: "P", Cwd: "/tmp"}})
		before, err := manager.Activity(t.Context(), info.WS, info.ProfileID, info.ID)
		if err != nil || before.State != ActivityIdle {
			t.Fatalf("Activity = %+v, %v", before, err)
		}
		started, release := make(chan struct{}), make(chan struct{})
		proc.blockWrites(started, release, nil)
		done := make(chan error, 1)
		go func() { done <- handle.Write(t.Context(), actor, []byte("sleep 10\r")) }()
		select {
		case <-started:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("submission did not start")
		}
		_, closeErr := manager.CloseIfIdle(t.Context(), info.WS, info.ID, actor, SignalHUP, before.Revision)
		close(release)
		if err := <-done; err != nil || !errors.Is(closeErr, ErrActivityChanged) {
			t.Fatalf("write = %v, conditional close = %v", err, closeErr)
		}
	})

	t.Run("Should open and reconnect User terminals within their profile", func(t *testing.T) {
		t.Parallel()
		manager, _, root := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, workspaceaccess.UserSelector, "profile-a")
		info := handle.Info()
		root, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatal(err)
		}
		if info.WS != "" || info.ProfileID != "profile-a" || info.Cwd != root {
			t.Fatalf("wrong User terminal: %+v", info)
		}
		if _, err := manager.Get(
			t.Context(),
			workspaceaccess.UserSelector,
			"profile-b",
			info.ID,
		); !errors.Is(
			err,
			ErrNotFound,
		) {
			t.Fatalf("foreign profile read: %v", err)
		}
		items, err := manager.List(t.Context(), workspaceaccess.UserSelector, store.ReadScope{ProfileID: "profile-a"})
		if err != nil || len(items) != 1 {
			t.Fatalf("User list = %+v, %v", items, err)
		}
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		ticket, err := manager.MintAttachTicket(
			t.Context(),
			AttachTicketBinding{
				WorkspaceID: workspaceaccess.UserSelector,
				ProfileID:   "profile-a",
				TerminalID:  info.ID,
				Mode:        terminalAccessRead,
			},
			actor,
		)
		if err != nil {
			t.Fatal(err)
		}
		_, sub, _, err := manager.AttachWithTicket(
			t.Context(),
			ticket.Token,
			workspaceaccess.UserSelector,
			info.ID,
			terminalAccessRead,
			AttachOptions{},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := sub.Close(); err != nil {
			t.Fatal(err)
		}
	})

	for _, shape := range []string{"open", "exec", "pipe"} {
		for _, name := range []string{"default", "absolute", "relative", "parent", "sibling", "parent-relative", "symlink"} {
			t.Run("Should confine "+shape+" cwd "+name+" to its bound worktree", func(t *testing.T) {
				t.Parallel()
				bound, sibling := t.TempDir(), t.TempDir()
				child := filepath.Join(bound, "child")
				if err := os.Mkdir(child, 0o700); err != nil {
					t.Fatal(err)
				}
				actor := Actor{
					Kind:       ActorKindAgent,
					ID:         "agent-a",
					ProfileID:  "profile-a",
					SessionID:  "session-a",
					RunID:      "run-a",
					Generation: 1,
				}
				manager, starter, parent := newTestManager(t, DefaultSettings(), WithExecutionRootResolver(
					func(_ context.Context, ws string, got Actor) (string, error) {
						if ws != "workspace-a" || got != actor {
							return "", ErrNotFound
						}
						return bound, nil
					},
				))
				cwd, want, rejected := "", bound, false
				switch name {
				case "absolute":
					cwd = bound
				case "relative":
					cwd, want = "child", child
				case "parent":
					cwd, rejected = parent, true
				case "sibling":
					cwd, rejected = sibling, true
				case "parent-relative":
					cwd, rejected = "..", true
				case "symlink":
					if runtime.GOOS == "windows" {
						t.Skip("symlink creation requires privileges")
					}
					cwd, rejected = filepath.Join(bound, "escape"), true
					if err := os.Symlink(sibling, cwd); err != nil {
						t.Fatal(err)
					}
				}
				launch := func() error {
					switch shape {
					case "open":
						_, err := manager.Open(
							t.Context(),
							OpenRequest{WS: "workspace-a", Cwd: cwd, Shell: "sh", Actor: actor},
						)
						return err
					case "pipe":
						_, err := manager.OpenPipe(
							t.Context(),
							PipeRequest{
								WS:           "workspace-a",
								Cwd:          cwd,
								Argv:         []string{"printf", "ok"},
								Actor:        actor,
								AllowedRoots: []string{parent, sibling},
							},
						)
						return err
					default:
						_, err := manager.Exec(
							t.Context(),
							ExecRequest{
								WS:       "workspace-a",
								Cwd:      cwd,
								Command:  "printf",
								Args:     []string{"ok"},
								Approval: "allowlisted",
								Actor:    actor,
							},
						)
						return err
					}
				}
				if rejected {
					err := launch()
					typed, ok := errors.AsType[*Error](err)
					if !errors.Is(err, ErrInvalidCwd) || !ok || typed.Code != ErrorCodeInvalidCwd {
						t.Fatalf("cwd %q error = %v, want invalid_cwd", cwd, err)
					}
					select {
					case <-starter.started:
						t.Fatal("rejected cwd started a process")
					default:
					}
					return
				}
				completed := make(chan error, 1)
				go func() { completed <- launch() }()
				proc := receiveStartedProc(t, starter)
				want, err := filepath.EvalSymlinks(want)
				if err != nil {
					t.Fatal(err)
				}
				if proc.spec.Cwd != want {
					t.Errorf("cwd = %q, want %q", proc.spec.Cwd, want)
				}
				code := 0
				proc.complete(terminalExit("exited", &code, nil))
				if err := <-completed; err != nil {
					t.Fatal(err)
				}
			})
		}
	}

	t.Run("Should carry the originating agent identity into every process shape", func(t *testing.T) {
		t.Parallel()
		for _, shape := range []string{"exec", "open", "pipe"} {
			t.Run("Should bind identity for "+shape, func(t *testing.T) {
				t.Parallel()
				var detached atomic.Bool
				manager, starter, _ := newTestManager(t, DefaultSettings(), withProcessRegister(
					func(_ context.Context, config toolruntime.RegisterConfig) (processCheckpoint, error) {
						detached.Store(config.Detached)
						return &fakeCheckpoint{}, nil
					},
				))
				actor := Actor{
					Kind: ActorKindAgent, ID: "field-writer", ProfileID: "profile-a",
					SessionID: "session-a", RunID: "run-a", Generation: 1,
				}
				env := map[string]string{
					"COMPOZY_SESSION_ID": "wrong-session", "compozy_agent": "wrong-agent",
					"COMPOZY_AGENT_NAME": "wrong-name", "KEEP": "value",
				}
				completed := make(chan error, 1)
				go func() {
					var err error
					switch shape {
					case "exec":
						_, err = manager.Exec(t.Context(), ExecRequest{
							WS: "workspace-a", Command: "printf", Args: []string{"ok"},
							Env: env, Approval: "allowlisted", Actor: actor,
						})
					case "open":
						_, err = manager.Open(t.Context(), OpenRequest{
							WS: "workspace-a", Shell: "sh", Actor: actor,
						})
					case "pipe":
						_, err = manager.OpenPipe(t.Context(), PipeRequest{
							WS: "workspace-a", Argv: []string{"printf", "ok"}, Env: env, Actor: actor,
						})
					}
					completed <- err
				}()
				proc := receiveStartedProc(t, starter)
				code := 0
				proc.complete(terminalExit("exited", &code, nil))
				if err := <-completed; err != nil {
					t.Fatal(err)
				}
				for key, want := range map[string]string{
					"COMPOZY_SESSION_ID": actor.SessionID, "COMPOZY_AGENT": actor.ID, "COMPOZY_AGENT_NAME": actor.ID,
				} {
					if got := proc.spec.Env[key]; got != want {
						t.Errorf("process %s = %q, want %q", key, got, want)
					}
				}
				if _, present := proc.spec.Env["compozy_agent"]; present {
					t.Error("case-insensitive identity override reached the process")
				}
				// The opener of a pipe releases it on exit, so the pipe must not count as detached.
				if got, want := detached.Load(), shape != "pipe"; got != want {
					t.Errorf("registered detached = %t, want %t", got, want)
				}
				if shape != "open" && proc.spec.Env["KEEP"] != "value" {
					t.Error("caller environment was not preserved")
				}
				if env["COMPOZY_SESSION_ID"] != "wrong-session" {
					t.Error("caller environment was mutated")
				}
			})
		}
	})

	t.Run("Should admit an exec producer only under its resolved workspace", func(t *testing.T) {
		t.Parallel()

		const canonicalWorkspaceID = "workspace-canonical"
		settingsEntered := make(chan struct{})
		releaseSettings := make(chan struct{})
		var settingsOnce sync.Once
		resolver := &fixedWorkspaceResolver{workspace: workspacepkg.ResolvedWorkspace{
			ID: canonicalWorkspaceID, RootDir: t.TempDir(),
			WorkspaceID: canonicalWorkspaceID,
		}}
		manager, err := NewManager(
			WithPTY(&fakePTY{}),
			WithJournal(journalContractOnly{journal: &fakeRecordingJournal{}}),
			WithWorkspaceResolver(resolver),
			WithSettingsProvider(func(context.Context, string, string) (Settings, error) {
				settingsOnce.Do(func() { close(settingsEntered) })
				<-releaseSettings
				return DefaultSettings(), nil
			}),
		)
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		release := sync.OnceFunc(func() { close(releaseSettings) })
		t.Cleanup(func() {
			release()
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
			defer cancel()
			if shutdownErr := manager.Shutdown(shutdownCtx); shutdownErr != nil {
				t.Errorf("Shutdown() error = %v", shutdownErr)
			}
		})

		execDone := make(chan error, 1)
		go func() {
			_, execErr := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-alias", Command: "printf", Args: []string{"ok"}, Visible: true,
				Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			})
			execDone <- execErr
		}()
		select {
		case <-settingsEntered:
		case <-time.After(time.Second):
			t.Fatal("Exec() did not reach settings after workspace resolution")
		}
		manager.mu.RLock()
		canonicalProducers := manager.workspaceProducers[canonicalWorkspaceID]
		aliasProducers := manager.workspaceProducers["workspace-alias"]
		manager.mu.RUnlock()
		if canonicalProducers != 1 || aliasProducers != 0 {
			t.Fatalf("workspace producers = canonical %d alias %d, want 1/0", canonicalProducers, aliasProducers)
		}

		archiveDone := make(chan error, 1)
		go func() { archiveDone <- manager.ArchiveWorkspace(t.Context(), canonicalWorkspaceID) }()
		deadline := time.NewTimer(time.Second)
		defer deadline.Stop()
		for {
			manager.mu.RLock()
			_, sealed := manager.sealedWorkspaces[canonicalWorkspaceID]
			manager.mu.RUnlock()
			if sealed {
				break
			}
			select {
			case err := <-archiveDone:
				t.Fatalf("ArchiveWorkspace() returned before producer quiescence: %v", err)
			case <-deadline.C:
				t.Fatal("ArchiveWorkspace() did not seal the canonical workspace")
			default:
				runtime.Gosched()
			}
		}
		select {
		case err := <-archiveDone:
			t.Fatalf("ArchiveWorkspace() returned with an admitted producer: %v", err)
		default:
		}

		release()
		if execErr := <-execDone; !errors.Is(execErr, ErrServiceUnavailable) {
			t.Fatalf("Exec() error = %v, want sealed workspace refusal", execErr)
		}
		if archiveErr := <-archiveDone; archiveErr != nil {
			t.Fatalf("ArchiveWorkspace() error = %v", archiveErr)
		}
	})

	t.Run("Should restore terminal admission after workspace removal rollback", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings())
		preparation, err := manager.PrepareWorkspaceRemoval(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("PrepareWorkspaceRemoval() error = %v", err)
		}
		if err := preparation.BeforeDelete(t.Context()); err != nil {
			t.Fatalf("BeforeDelete() error = %v", err)
		}
		if producer, err := manager.beginWorkspaceProducer("workspace-a"); err == nil {
			producer.Release()
			t.Fatal("beginWorkspaceProducer() succeeded while workspace removal was staged")
		} else if !errors.Is(err, ErrServiceUnavailable) {
			t.Fatalf("beginWorkspaceProducer(staged) error = %v, want ErrServiceUnavailable", err)
		}
		if err := preparation.Rollback(t.Context()); err != nil {
			t.Fatalf("Rollback() error = %v", err)
		}
		producer, err := manager.beginWorkspaceProducer("workspace-a")
		if err != nil {
			t.Fatalf("beginWorkspaceProducer(after rollback) error = %v", err)
		}
		producer.Release()
	})

	t.Run("Should archive a running visible exec without waiting on its own finalizer", func(t *testing.T) {
		t.Parallel()
		journal := &fakeRecordingJournal{}
		manager, _, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		result, err := manager.Exec(t.Context(), ExecRequest{
			WS: "workspace-a", Command: "long-running", Visible: true, YieldMs: 250,
			Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
		})
		if err != nil || result == nil || !result.StillRunning || result.TerminalID == nil {
			t.Fatalf("Exec() = %#v error = %v, want running visible terminal", result, err)
		}
		removeCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := manager.ArchiveWorkspace(removeCtx, "workspace-a"); err != nil {
			t.Fatalf("ArchiveWorkspace() error = %v", err)
		}
		if _, err := manager.Get(
			t.Context(),
			"workspace-a",
			"profile-a",
			*result.TerminalID,
		); !errors.Is(err, ErrExpired) {
			t.Fatalf("Get(archived visible exec) error = %v, want ErrExpired", err)
		}
		journal.mu.Lock()
		defer journal.mu.Unlock()
		if len(journal.rows) != 1 || journal.rows[0].TerminalID == nil ||
			*journal.rows[0].TerminalID != *result.TerminalID {
			t.Fatalf("journal rows = %#v, want the archived visible exec", journal.rows)
		}
	})

	t.Run("Should archive a running unpublished exec before its yield deadline", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		execDone := make(chan error, 1)
		go func() {
			_, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "long-running", YieldMs: 30000,
				Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			})
			execDone <- err
		}()
		proc := receiveStartedProc(t, starter)
		removeCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := manager.ArchiveWorkspace(removeCtx, "workspace-a"); err != nil {
			t.Fatalf("ArchiveWorkspace() error = %v", err)
		}
		select {
		case err := <-execDone:
			if err != nil {
				t.Fatalf("Exec() error after workspace archive = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("unpublished exec did not finish after workspace archive")
		}
		select {
		case <-proc.done:
		default:
			t.Fatal("workspace archive left the unpublished process running")
		}
	})

	t.Run("Should reject an incomplete actor without inventing a terminal-not-found outcome", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		_, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: Actor{Kind: ActorKindHuman, ID: "operator"},
		})
		if _, ok := errors.AsType[*Error](err); err == nil || ok {
			t.Fatalf("Open(without profile) error = %v, want untyped actor invariant failure", err)
		}
		if proc := starter.latest(); proc != nil {
			t.Fatalf("Open(without profile) started process %#v", proc)
		}
		_, err = manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh",
			Actor: Actor{Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a"},
		})
		if _, ok := errors.AsType[*Error](err); err == nil || !errors.Is(err, ErrRunIdentityIncomplete) || ok {
			t.Fatalf("Open(agent without run identity) error = %v, want untyped identity failure", err)
		}
		if proc := starter.latest(); proc != nil {
			t.Fatalf("Open(agent without run identity) started process %#v", proc)
		}
	})

	t.Run("Should own attach tickets without burning them on scope mismatch", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: OperatorActorID, ProfileID: "profile-a"}
		binding := AttachTicketBinding{
			WorkspaceID: "workspace-a", ProfileID: "profile-a", TerminalID: handle.Info().ID, Mode: "read",
		}
		ticket, err := manager.MintAttachTicket(t.Context(), binding, actor)
		if err != nil {
			t.Fatalf("MintAttachTicket() error = %v", err)
		}
		if ticket.Token == "" || ticket.Binding != binding || ticket.Actor != actor {
			t.Fatalf("MintAttachTicket() = %#v", ticket)
		}
		if _, _, _, err := manager.AttachWithTicket(
			t.Context(), ticket.Token, "workspace-b", binding.TerminalID, binding.Mode, AttachOptions{},
		); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("AttachWithTicket(scope mismatch) error = %v, want ErrTicketInvalid", err)
		}
		_, subscription, consumed, err := manager.AttachWithTicket(
			t.Context(), ticket.Token, binding.WorkspaceID, binding.TerminalID, binding.Mode, AttachOptions{},
		)
		if err != nil {
			t.Fatalf("AttachWithTicket() error = %v", err)
		}
		if consumed.Token != ticket.Token || subscription == nil {
			t.Fatalf("AttachWithTicket() ticket/subscription = %#v/%#v", consumed, subscription)
		}
		if err := subscription.Close(); err != nil {
			t.Fatalf("subscription.Close() error = %v", err)
		}
		if _, _, _, err := manager.AttachWithTicket(
			t.Context(), ticket.Token, binding.WorkspaceID, binding.TerminalID, binding.Mode, AttachOptions{},
		); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("AttachWithTicket(reuse) error = %v, want ErrTicketInvalid", err)
		}

		failedTicket, err := manager.MintAttachTicket(t.Context(), binding, actor)
		if err != nil {
			t.Fatalf("MintAttachTicket(before failed attach) error = %v", err)
		}
		item := handle.(*session)
		cause := errors.New("ticket attach canceled after insertion")
		attachCtx := &cancelWhenSubscriberInsertedContext{
			Context: t.Context(), session: item, cause: cause, done: make(chan struct{}),
		}
		if _, attached, _, err := manager.AttachWithTicket(
			attachCtx,
			failedTicket.Token,
			binding.WorkspaceID,
			binding.TerminalID,
			binding.Mode,
			AttachOptions{},
		); attached != nil || !errors.Is(err, cause) {
			t.Fatalf("AttachWithTicket(failed after claim) = %#v error=%v", attached, err)
		}
		if _, _, _, err := manager.AttachWithTicket(
			t.Context(),
			failedTicket.Token,
			binding.WorkspaceID,
			binding.TerminalID,
			binding.Mode,
			AttachOptions{},
		); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("AttachWithTicket(reuse after failed attach) error = %v, want ErrTicketInvalid", err)
		}
		freshTicket, err := manager.MintAttachTicket(t.Context(), binding, actor)
		if err != nil {
			t.Fatalf("MintAttachTicket(remint) error = %v", err)
		}
		_, freshSubscription, _, err := manager.AttachWithTicket(
			t.Context(),
			freshTicket.Token,
			binding.WorkspaceID,
			binding.TerminalID,
			binding.Mode,
			AttachOptions{},
		)
		if err != nil {
			t.Fatalf("AttachWithTicket(remint) error = %v", err)
		}
		if err := freshSubscription.Close(); err != nil {
			t.Fatalf("reminted subscription.Close() error = %v", err)
		}

		closingTicket, err := manager.MintAttachTicket(t.Context(), binding, actor)
		if err != nil {
			t.Fatalf("MintAttachTicket(before close) error = %v", err)
		}
		if _, err := manager.Close(t.Context(), binding.WorkspaceID, binding.TerminalID, actor, SignalHUP); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if _, _, _, err := manager.AttachWithTicket(
			t.Context(), closingTicket.Token, binding.WorkspaceID, binding.TerminalID, binding.Mode, AttachOptions{},
		); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("AttachWithTicket(after close) error = %v, want ErrTicketInvalid", err)
		}

		agent := Actor{
			Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a",
			SessionID: "session-a", RunID: "run-a", Generation: 3,
		}
		agentHandle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent terminal) error = %v", err)
		}
		agentBinding := AttachTicketBinding{
			WorkspaceID: "workspace-a", ProfileID: "profile-a", TerminalID: agentHandle.Info().ID, Mode: "read",
		}
		peer := agent
		peer.ID = "agent-peer"
		peer.SessionID = "session-b"
		peer.RunID = "run-b"
		peer.Generation = 1
		peerTicket, err := manager.MintAttachTicket(t.Context(), agentBinding, peer)
		if err != nil || peerTicket.Token == "" {
			t.Fatalf("MintAttachTicket(peer agent) = %#v error=%v", peerTicket, err)
		}
		_, peerSubscription, _, err := manager.AttachWithTicket(
			t.Context(), peerTicket.Token, "workspace-a", agentHandle.Info().ID, "read", AttachOptions{},
		)
		if err != nil {
			t.Fatalf("AttachWithTicket(peer agent) error = %v", err)
		}
		if err := peerSubscription.Close(); err != nil {
			t.Fatalf("peer subscription Close() error = %v", err)
		}
	})

	t.Run("Should reject canceled request-bound operations before mutation", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(&fakeRecordingJournal{}))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		proc := starter.latest()
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		cause := errors.New("request canceled")
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(cause)
		if got, err := manager.Handle(ctx, "workspace-a", "profile-a", handle.Info().ID); got != nil ||
			!errors.Is(err, cause) {
			t.Fatalf("Handle(canceled) = %#v error=%v", got, err)
		}
		if got, err := manager.List(ctx, "workspace-a", store.ReadScope{ProfileID: "profile-a"}); got != nil ||
			!errors.Is(err, cause) {
			t.Fatalf("List(canceled) = %#v error=%v", got, err)
		}
		if sub, err := handle.Attach(ctx, AttachOptions{Mode: "read", Actor: actor}); sub != nil ||
			!errors.Is(err, cause) {
			t.Fatalf("Attach(canceled) = %#v error=%v", sub, err)
		}
		for _, view := range []string{"tail", "lines"} {
			if got, err := handle.Screen(ctx, ReadOptions{View: view}); got != nil || !errors.Is(err, cause) {
				t.Fatalf("Screen(%s, canceled) = %#v error=%v", view, got, err)
			}
		}
		if got, err := handle.StartRecording(ctx, actor); got.ID != "" || !errors.Is(err, cause) {
			t.Fatalf("StartRecording(canceled) = %#v error=%v", got, err)
		}
		if started, err := handle.StartRecording(t.Context(), actor); err != nil || started.ID == "" {
			t.Fatalf("StartRecording(after canceled request) = %#v error=%v", started, err)
		}
		for name, err := range map[string]error{
			"signal":  handle.Signal(ctx, actor, SignalTERM),
			"release": manager.Release(ctx, "workspace-a", "profile-a", handle.Info().ID, actor),
		} {
			if !errors.Is(err, cause) {
				t.Fatalf("%s(canceled) error = %v, want caller cause", name, err)
			}
		}
		if info := handle.Info(); info.Viewers != 0 {
			t.Fatalf("state after canceled operations = %#v", info)
		}
		item := handle.(*session)
		item.mu.RLock()
		closeReason := item.closeReason
		item.mu.RUnlock()
		if closeReason != "" {
			t.Fatalf("close reason after canceled release = %q, want empty", closeReason)
		}
		select {
		case <-proc.done:
			t.Fatal("canceled signal terminated the process")
		default:
		}
	})

	t.Run("Should roll back a subscriber when cancellation arrives after insertion", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		cause := errors.New("attach canceled after insertion")
		item := handle.(*session)
		ctx := &cancelWhenSubscriberInsertedContext{
			Context: t.Context(), session: item, cause: cause, done: make(chan struct{}),
		}
		subscription, err := handle.Attach(ctx, AttachOptions{
			Mode: "write", Actor: actor, Cols: 120, Rows: 40,
		})
		if subscription != nil || !errors.Is(err, cause) {
			t.Fatalf("Attach(canceled after insertion) = %#v error=%v", subscription, err)
		}
		info := handle.Info()
		if info.Viewers != 0 {
			t.Fatalf("terminal viewers after attach rollback = %d, want 0", info.Viewers)
		}
		item.mu.RLock()
		subscriberCount := len(item.subscribers)
		item.mu.RUnlock()
		if subscriberCount != 0 {
			t.Fatalf("subscriber count after canceled attach = %d, want 0", subscriberCount)
		}
		proc := starter.latest()
		proc.mu.Lock()
		resizeCount := len(proc.resizes)
		proc.mu.Unlock()
		if resizeCount != 0 {
			t.Fatalf("process resize count after canceled attach = %d, want 0", resizeCount)
		}
	})

	t.Run("Should reject canceled admission before reservation or limit events", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxPerWorkspace = 1
		settings.MaxPerDaemon = 1
		bus := NewNotifier(nil)
		limitEvents := make(chan Event, 1)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindLimitRejected {
				limitEvents <- event
			}
		})
		manager, _, _ := newTestManager(t, settings, WithNotifier(bus))
		request := OpenRequest{
			WS: "workspace-a", Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
		}
		release, err := manager.reserveAdmission(t.Context(), request, settings)
		if err != nil {
			t.Fatalf("reserveAdmission(first) error = %v", err)
		}
		defer release()
		cause := errors.New("admission canceled")
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(cause)
		canceledRelease, err := manager.reserveAdmission(ctx, request, settings)
		if canceledRelease != nil {
			canceledRelease()
		}
		if !errors.Is(err, cause) {
			t.Fatalf("reserveAdmission(canceled) error = %v, want caller cause", err)
		}
		select {
		case event := <-limitEvents:
			t.Fatalf("canceled admission emitted limit event: %#v", event)
		default:
		}
		manager.mu.Lock()
		pendingDaemon := manager.pendingDaemon
		pendingScope := manager.pendingByScope[terminalScope{workspaceID: "workspace-a", profileID: "profile-a"}]
		manager.mu.Unlock()
		if pendingDaemon != 1 || pendingScope != 1 {
			t.Fatalf("pending admission after cancellation = daemon %d scope %d, want 1/1", pendingDaemon, pendingScope)
		}
	})

	t.Run("Should enforce per-profile workspace and daemon caps atomically [UT-055][UT-104]", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxPerWorkspace = 2
		settings.MaxPerDaemon = 3
		manager, starter, _ := newTestManager(t, settings)
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		_, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			Capabilities: Capabilities{Interactive: true},
		})
		if limitErr, ok := errors.AsType[*Error](
			err,
		); !ok || limitErr.Code != "terminal_limit_reached" ||
			limitErr.Current != 2 ||
			limitErr.Max != 2 {
			t.Fatalf("third profile-a Open() error = %#v", err)
		}
		openTestTerminal(t, manager, "workspace-a", "profile-b")
		_, err = manager.Open(t.Context(), OpenRequest{
			WS: "workspace-b", Shell: "sh", Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-b"},
			Capabilities: Capabilities{Interactive: true},
		})
		if limitErr, ok := errors.AsType[*Error](err); !ok || limitErr.Current != 3 || limitErr.Max != 3 {
			t.Fatalf("daemon-cap Open() error = %#v", err)
		}
		if got := starter.starts.Load(); got != 3 {
			t.Fatalf("process starts = %d, want exactly three admitted starts", got)
		}
	})

	t.Run("Should reserve a concurrent admission slot before spawning", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxPerWorkspace = 1
		settings.MaxPerDaemon = 1
		manager, starter, _ := newTestManager(t, settings)
		start := make(chan struct{})
		results := make(chan error, 12)
		for index := range 12 {
			go func(index int) {
				<-start
				_, err := manager.Open(t.Context(), OpenRequest{
					WS:    "workspace-a",
					Shell: "sh",
					Actor: Actor{
						Kind:      ActorKindHuman,
						ID:        fmt.Sprintf("operator-%d", index),
						ProfileID: "profile-a",
					},
					Capabilities: Capabilities{Interactive: true},
				})
				results <- err
			}(index)
		}
		close(start)
		successes := 0
		for range 12 {
			if err := <-results; err == nil {
				successes++
			} else if !errors.Is(err, ErrLimitReached) {
				t.Fatalf("concurrent Open() error = %v", err)
			}
		}
		if successes != 1 || starter.starts.Load() != 1 {
			t.Fatalf("concurrent admissions successes=%d starts=%d, want 1/1", successes, starter.starts.Load())
		}
	})

	t.Run("Should refuse global-session callers before creating a process [UT-105]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		_, err := manager.Open(t.Context(), OpenRequest{
			Shell: "sh", Actor: Actor{Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a"},
			Capabilities: Capabilities{Interactive: true},
		})
		if terminalErr, ok := errors.AsType[*Error](err); !ok || terminalErr.Code != "terminal_requires_workspace" ||
			!errors.Is(err, ErrRequiresWorkspace) {
			t.Fatalf("Open(global) error = %#v", err)
		}
		if starter.starts.Load() != 0 {
			t.Fatal("global-session rejection started a process")
		}
	})

	t.Run("Should keep the public workspace registration separate from its durable identity", func(t *testing.T) {
		t.Parallel()
		const (
			registrationID = "ws_0123456789abcdef"
			identityID     = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		)
		resolver := &staticWorkspaceResolver{workspace: workspacepkg.ResolvedWorkspace{
			ID: registrationID, RootDir: t.TempDir(),
			WorkspaceID: identityID,
		}}
		manager, err := NewManager(
			WithPTY(&fakePTY{}),
			WithJournal(journalContractOnly{journal: &fakeRecordingJournal{}}),
			WithWorkspaceResolver(resolver),
			WithSettingsProvider(func(context.Context, string, string) (Settings, error) {
				return DefaultSettings(), nil
			}),
		)
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})

		handle := openTestTerminal(t, manager, registrationID, "profile-a")
		if got := handle.Info().WS; got != registrationID {
			t.Fatalf("Info().WS = %q, want public registration %q", got, registrationID)
		}
		items, err := manager.List(t.Context(), registrationID, store.ReadScope{ProfileID: "profile-a"})
		if err != nil || len(items) != 1 {
			t.Fatalf("List(public registration) = %#v error=%v, want one terminal", items, err)
		}
		items, err = manager.List(t.Context(), identityID, store.ReadScope{ProfileID: "profile-a"})
		if err != nil || len(items) != 0 {
			t.Fatalf("List(durable identity) = %#v error=%v, want no public match", items, err)
		}
	})

	t.Run(
		"Should make cross-workspace and cross-profile lookups indistinguishable from absence [UT-057][UT-089][UT-103][IT-036]",
		func(t *testing.T) {
			t.Parallel()
			manager, _, _ := newTestManager(t, DefaultSettings())
			handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
			id := handle.Info().ID
			unknown := ID("term_unknown")
			_, crossWorkspaceErr := manager.Handle(t.Context(), "workspace-b", "profile-a", id)
			_, crossProfileErr := manager.Handle(t.Context(), "workspace-a", "profile-b", id)
			_, unknownErr := manager.Handle(t.Context(), "workspace-a", "profile-b", unknown)
			for name, err := range map[string]error{"workspace": crossWorkspaceErr, "profile": crossProfileErr, "unknown": unknownErr} {
				if terminalErr, ok := errors.AsType[*Error](err); !ok || terminalErr.Code != "terminal_not_found" ||
					err.Error() != unknownErr.Error() {
					t.Fatalf("%s lookup error = %#v, want opaque not-found", name, err)
				}
			}
			items, err := manager.List(t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-b"})
			if err != nil || len(items) != 0 {
				t.Fatalf("List(profile-b) = %#v error=%v", items, err)
			}
			items, err = manager.List(t.Context(), "workspace-a", store.ReadScope{})
			if err == nil || items != nil {
				t.Fatalf("List(invalid scope) = %#v error=%v, want validation error", items, err)
			}
			if got := handle.Info().ProfileID; got != "profile-a" {
				t.Fatalf("Info.ProfileID = %q, want immutable profile-a", got)
			}
		},
	)

	t.Run("Should fence stale agent attachments and signals without side effects [UT-109]", func(t *testing.T) {
		t.Parallel()
		var registeredOwner toolruntime.ProcessOwner
		manager, starter, _ := newTestManager(t, DefaultSettings(), withProcessRegister(
			func(_ context.Context, config toolruntime.RegisterConfig) (processCheckpoint, error) {
				registeredOwner = config.Owner
				return &fakeCheckpoint{}, nil
			},
		))
		owner := Actor{
			Kind:       ActorKindAgent,
			ID:         "agent",
			ProfileID:  "profile-a",
			SessionID:  "session",
			RunID:      "run",
			Generation: 3,
		}
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: owner, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if registeredOwner.SessionID != owner.SessionID || registeredOwner.RunID != owner.RunID ||
			registeredOwner.Generation != owner.Generation || registeredOwner.TurnID != "" {
			t.Fatalf("registered process owner = %#v, want distinct run identity without a turn alias", registeredOwner)
		}
		stale := owner
		stale.Generation = 2
		if _, err := handle.Attach(
			t.Context(),
			AttachOptions{Mode: "write", Actor: stale},
		); !errors.Is(
			err,
			ErrGenerationFenced,
		) {
			t.Fatalf("Attach(stale) error = %v, want generation fence", err)
		}
		if err := handle.Signal(t.Context(), stale, SignalTERM); !errors.Is(err, ErrGenerationFenced) {
			t.Fatalf("Signal(stale) error = %v, want generation fence", err)
		}
		if info := handle.Info(); info.Viewers != 0 || info.Exit != nil || starter.latest().inputString() != "" {
			t.Fatalf("stale actions mutated terminal: %#v input=%q", info, starter.latest().inputString())
		}
	})

	// Invariant: stale process identities cannot close a replacement terminal.
	// Owner/canonical suite: terminal registry admission and scope.
	t.Run("Should close only the captured terminal process identity", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		actor := Actor{Kind: ActorKindSystem, ID: "session-processes", ProfileID: "profile-a"}
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: actor, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		proc := receiveStartedProc(t, starter)
		for _, identity := range []struct {
			pid     int
			started time.Time
		}{
			{proc.PID() + 1, proc.StartedAt()}, {proc.PID(), proc.StartedAt().Add(time.Second)},
		} {
			if _, err := manager.CloseProcess(
				t.Context(),
				"workspace-a",
				handle.Info().ID,
				actor,
				SignalTERM,
				identity.pid,
				identity.started, "",
			); err == nil {
				t.Fatal("stale identity accepted")
			}
			select {
			case <-proc.done:
				t.Fatal("mismatched identity signaled the terminal")
			default:
			}
		}
		if _, err := manager.CloseProcess(
			t.Context(),
			"workspace-a",
			handle.Info().ID,
			actor,
			SignalTERM,
			proc.PID(),
			proc.StartedAt(), "",
		); err != nil {
			t.Fatal(err)
		}
		select {
		case <-proc.done:
		default:
			t.Fatal("matching identity did not signal the terminal")
		}
	})

	t.Run("Should let a different authorized agent signal and close a terminal [IT-028][IT-034]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		opener := Actor{
			Kind: ActorKindAgent, ID: "opener", ProfileID: "profile-a",
			SessionID: "session-a", RunID: "run-a", Generation: 3,
		}
		peer := Actor{
			Kind: ActorKindAgent, ID: "peer", ProfileID: "profile-a",
			SessionID: "session-b", RunID: "run-b", Generation: 1,
		}
		signalHandle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: opener, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(signal terminal) error = %v", err)
		}
		receiveStartedProc(t, starter)
		if err := signalHandle.Signal(t.Context(), peer, SignalTERM); err != nil {
			t.Fatalf("Signal(peer) error = %v", err)
		}

		closeHandle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: opener, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(close terminal) error = %v", err)
		}
		receiveStartedProc(t, starter)
		if _, err := manager.Close(t.Context(), "workspace-a", closeHandle.Info().ID, peer, SignalHUP); err != nil {
			t.Fatalf("Close(peer) error = %v", err)
		}
	})

	t.Run(
		"Should reject cross-profile actors without exposing or mutating the terminal [UT-103][UT-109]",
		func(t *testing.T) {
			t.Parallel()
			manager, starter, _ := newTestManager(t, DefaultSettings())
			owner := Actor{
				Kind:       ActorKindAgent,
				ID:         "agent",
				ProfileID:  "profile-a",
				SessionID:  "session",
				RunID:      "run",
				Generation: 3,
			}
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: owner, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			foreign := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-b"}
			for name, action := range map[string]func() error{
				"attach": func() error {
					_, attachErr := handle.Attach(t.Context(), AttachOptions{Mode: "write", Actor: foreign})
					return attachErr
				},
				"write":  func() error { return handle.Write(t.Context(), foreign, []byte("secret")) },
				"signal": func() error { return handle.Signal(t.Context(), foreign, SignalKILL) },
			} {
				if actionErr := action(); !errors.Is(actionErr, ErrNotFound) {
					t.Fatalf("%s(cross-profile) error = %v, want ErrNotFound", name, actionErr)
				}
			}
			if info := handle.Info(); info.Exit != nil || starter.latest().inputString() != "" {
				t.Fatalf("cross-profile actions mutated terminal: %#v input=%q", info, starter.latest().inputString())
			}
		},
	)

	t.Run("Should use the profile-aware workspace resolver for a non-default owner", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		resolver := &staticWorkspaceResolver{workspace: resolvedTestWorkspace(root)}
		starter := &fakePTY{}
		manager, err := NewManager(
			WithPTY(starter),
			WithJournal(journalContractOnly{journal: &fakeRecordingJournal{}}),
			WithWorkspaceResolver(resolver),
			WithProfileNameResolver(profileNameMap{"profile-a": "marketing"}),
			WithSettingsProvider(
				func(context.Context, string, string) (Settings, error) { return DefaultSettings(), nil },
			),
		)
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		if resolver.profileCalls.Load() != 1 {
			t.Fatalf("ResolveForProfile() calls = %d, want 1", resolver.profileCalls.Load())
		}
		resolver.lastProfileMux.Lock()
		got := resolver.lastProfile
		resolver.lastProfileMux.Unlock()
		if got != "marketing" {
			t.Fatalf("profile name = %q, want marketing", got)
		}
	})

	t.Run("Should create and inject one opaque marker nonce per terminal", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		first := openTestTerminal(t, manager, "workspace-a", "profile-a")
		firstNonce := first.MarkerNonce()
		if firstNonce == "" || starter.latest().spec.MarkerNonce != firstNonce {
			t.Fatalf("first marker nonce handle=%q spec=%q", firstNonce, starter.latest().spec.MarkerNonce)
		}
		second := openTestTerminal(t, manager, "workspace-a", "profile-a")
		if second.MarkerNonce() == "" || second.MarkerNonce() == firstNonce {
			t.Fatalf("second marker nonce = %q, want unique non-empty value", second.MarkerNonce())
		}
	})

	t.Run("Should reject a terminal ID shared by two profiles", func(t *testing.T) {
		t.Parallel()
		const id ID = "term-aaaaaaaaaaaa"
		m := &Service{terminals: map[terminalKey]*session{
			{workspaceID: "workspace-a", profileID: "a", id: id}: {},
			{workspaceID: "workspace-a", profileID: "b", id: id}: {},
		}}
		if _, ok := m.TerminalDestination(id); ok {
			t.Fatal("ambiguous owner")
		}
	})
	t.Run("Should isolate the remote sender and let a local person close the terminal", func(t *testing.T) {
		t.Parallel()
		m, _, _ := newTestManager(t, DefaultSettings())
		actor := testRemoteActor()
		h, err := m.Open(t.Context(), OpenRequest{WS: "workspace-a", Shell: "sh", Actor: actor})
		if err != nil {
			t.Fatal(err)
		}
		info := h.Info()
		if info.BoundRun != nil || !info.Owner.BelongsTo(actor) || info.Owner.Remote == nil ||
			*info.Owner.Remote != *actor.Remote ||
			info.Owner.SessionID != "" {
			t.Fatalf("unexpected remote owner: %+v", info.Owner)
		}
		info.Owner.Remote.Title = "changed"
		if h.Info().Owner.Remote.Title != actor.Remote.Title {
			t.Fatal("reader changed the terminal owner")
		}
		owner, ok := m.TerminalDestination(info.ID)
		if !ok || owner.WorkspaceID != info.WS || owner.ProfileID != actor.ProfileID {
			t.Fatalf("destination = %+v, %v", owner, ok)
		}
		if _, err := m.Handle(t.Context(), info.WS, "profile-b", info.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("foreign handle = %v", err)
		}
		if state, err := m.PollMonitor(
			t.Context(),
			owner,
			info.ID, info.Run,
			"",
		); err != nil ||
			state.Reason != terminalWaitStillRunning {
			t.Fatalf("monitor = %+v, %v", state, err)
		}
		other := actor
		other.SenderKey = "cmp:other/session-child"
		for _, foreign := range []Actor{other, testAgentActor()} {
			if info.Owner.BelongsTo(foreign) ||
				!errors.Is(h.Write(t.Context(), foreign, []byte("wrong")), ErrNotFound) {
				t.Fatal("another sender controlled the terminal")
			}
		}
		if err := h.Write(t.Context(), actor, []byte("pwd\n")); err != nil {
			t.Fatal(err)
		}
		if closed, err := m.CloseIdleSessionTerminals(t.Context(), actor.Remote.SessionID); err != nil || closed != 0 {
			t.Fatalf("local session stop = %d, %v", closed, err)
		}
		person := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: info.ProfileID}
		if _, err := m.Close(t.Context(), info.WS, info.ID, person, SignalHUP); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should release a terminal in another workspace when the source run ends", func(t *testing.T) {
		t.Parallel()
		m, _, _ := newTestManager(t, DefaultSettings())
		actor := testAgentActor()
		actor.Source = &ActorSource{WorkspaceID: "workspace-b", ProfileID: actor.ProfileID}
		h, err := m.Open(t.Context(), OpenRequest{WS: "workspace-a", Shell: "sh", Actor: actor})
		if err != nil {
			t.Fatal(err)
		}
		if m.RunEnded(t.Context(), "workspace-a", actor) != 0 || h.Info().BoundRun == nil {
			t.Fatal("destination released the source run")
		}
		if m.RunEnded(t.Context(), "workspace-b", actor) != 1 || h.Info().BoundRun != nil {
			t.Fatal("source run stayed bound")
		}
	})
	t.Run("Should keep the owner session of a subagent after its run ends", func(t *testing.T) {
		t.Parallel()
		type call struct{ workspaceID, profileID, sessionID string }
		calls := make(chan call, 1)
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithSessionHomeResolver(
			func(_ context.Context, workspaceID, profileID, sessionID string) (string, error) {
				calls <- call{workspaceID, profileID, sessionID}
				return "session-root", nil
			},
		))
		target, _ := openAgentShell(t, manager, starter)
		if got, want := <-calls, (call{"workspace-a", "profile-a", "session-child"}); got != want {
			t.Fatalf("lineage read = %+v, want %+v", got, want)
		}
		want := Owner{SessionID: "session-child", HomeSessionID: "session-root", OpenedBy: ActorKindAgent}
		if info := target.Info(); info.Owner == nil || *info.Owner != want || info.BoundRun == nil {
			t.Fatalf("Info() = %+v, want owner %+v and a bound run", info, want)
		}
		if ended := manager.SessionRunEnded(
			t.Context(), "workspace-a", "profile-a", "session-child", "run-a", 1,
		); ended != 1 {
			t.Fatalf("SessionRunEnded() = %d, want 1", ended)
		}
		if info := target.Info(); info.Owner == nil || *info.Owner != want || info.BoundRun != nil {
			t.Fatalf("Info(after run) = %+v, want owner %+v and no bound run", info, want)
		}
	})

	t.Run("Should own an agent terminal by its own session when the lineage read fails", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(
			t, DefaultSettings(), withTestSessionHome("", errors.New("catalog unavailable")),
		)
		target, _ := openAgentShell(t, manager, starter)
		want := Owner{SessionID: "session-child", HomeSessionID: "session-child", OpenedBy: ActorKindAgent}
		if owner := target.Info().Owner; owner == nil || *owner != want {
			t.Fatalf("Owner = %+v, want %+v", owner, want)
		}
	})

	t.Run("Should verify the session that an operator names before the shell starts", func(t *testing.T) {
		t.Parallel()
		unavailable := errors.New("catalog unavailable")
		for _, tc := range []struct {
			name      string
			sessionID string
			home      string
			err       error
			want      *Owner
			wantErr   error
			wantCode  ErrorCode
		}{
			{
				name: "Should own the terminal by a verified session", sessionID: " session-child ", home: "session-root",
				want: &Owner{SessionID: "session-child", HomeSessionID: "session-root", OpenedBy: ActorKindHuman},
			},
			{
				name: "Should keep a verified session when a parent is unreadable", sessionID: "session-child",
				home: "session-parent", err: unavailable,
				want: &Owner{SessionID: "session-child", HomeSessionID: "session-child", OpenedBy: ActorKindHuman},
			},
			{name: "Should leave a terminal without a session unowned"},
			{
				name: "Should reject a session of another scope", sessionID: "session-foreign", err: ErrSessionScope,
				wantErr: ErrSessionScope, wantCode: ErrorCodeProfileSessionConflict,
			},
			{
				name: "Should reject a session that it cannot verify", sessionID: "session-child", err: unavailable,
				wantErr: ErrServiceUnavailable,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				manager, starter, _ := newTestManager(t, DefaultSettings(), withTestSessionHome(tc.home, tc.err))
				handle, err := manager.Open(t.Context(), OpenRequest{
					WS: "workspace-a", Shell: "sh", SessionID: tc.sessionID,
					Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
					Capabilities: Capabilities{Interactive: true},
				})
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) || terminalErrorCode(err) != string(tc.wantCode) {
						t.Fatalf("Open() error = %v, want %v with code %q", err, tc.wantErr, tc.wantCode)
					}
					if starts := starter.starts.Load(); starts != 0 {
						t.Fatalf("shell starts = %d, want none", starts)
					}
					return
				}
				if err != nil {
					t.Fatalf("Open() error = %v", err)
				}
				owner := handle.Info().Owner
				if (owner == nil) != (tc.want == nil) || owner != nil && *owner != *tc.want {
					t.Fatalf("Owner = %+v, want %+v", owner, tc.want)
				}
			})
		}
	})
}

func TestManagerCwdAndShell(t *testing.T) {
	// not parallel: fallback cases isolate the inherited SHELL with t.Setenv.

	t.Run("Should reject missing escaping foreign and symlinked cwd paths [UT-056]", func(t *testing.T) {
		t.Parallel()
		manager, starter, root := newTestManager(t, DefaultSettings())
		outside := t.TempDir()
		symlink := filepath.Join(root, "outside-link")
		if err := os.Symlink(outside, symlink); err != nil {
			t.Fatalf("os.Symlink() error = %v", err)
		}
		cases := []string{filepath.Join(root, "missing"), "../escape", outside, symlink}
		for _, cwd := range cases {
			t.Run("Should reject "+strings.ReplaceAll(cwd, string(filepath.Separator), "_"), func(t *testing.T) {
				t.Parallel()
				_, err := manager.Open(t.Context(), OpenRequest{
					WS: "workspace-a", Cwd: cwd, Shell: "sh",
					Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
					Capabilities: Capabilities{Interactive: true},
				})
				if terminalErr, ok := errors.AsType[*Error](err); !ok || terminalErr.Code != "invalid_cwd" ||
					!strings.Contains(err.Error(), cwd) {
					t.Fatalf("Open(cwd=%q) error = %#v", cwd, err)
				}
			})
		}
		if starter.starts.Load() != 0 {
			t.Fatalf("invalid cwd started %d processes", starter.starts.Load())
		}
	})

	t.Run("Should refuse a project whose folder is gone with an actionable invalid cwd", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithWorkspaceResolver(missingRootResolver{}))
		_, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh",
			Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			Capabilities: Capabilities{Interactive: true},
		})
		terminalErr, ok := errors.AsType[*Error](err)
		if !ok || terminalErr.Code != ErrorCodeInvalidCwd || !errors.Is(err, ErrInvalidCwd) ||
			!errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) || !strings.Contains(err.Error(), "folder") {
			t.Fatalf("Open(missing root) error = %#v", err)
		}
		if starter.starts.Load() != 0 {
			t.Fatalf("missing root started %d processes", starter.starts.Load())
		}
	})

	t.Run("Should start in a resolved worktree and confine cwd to that checkout", func(t *testing.T) {
		t.Parallel()
		checkout := t.TempDir()
		if err := os.Mkdir(filepath.Join(checkout, "child"), 0o700); err != nil {
			t.Fatal(err)
		}
		refused := &Error{Code: ErrorCodeWorktreeNotReady, Message: "worktree is pending", Err: ErrWorktreeNotReady}
		var calls, leases atomic.Int32
		manager, starter, root := newTestManager(t, DefaultSettings(), WithWorktreeRootResolver(
			func(_ context.Context, workspaceID, profileID, ref string) (string, func(), error) {
				calls.Add(1)
				if workspaceID != "workspace-a" || profileID != "profile-a" {
					return "", nil, worktreeNotFoundError(ref)
				}
				if ref == "wt-pending" {
					return "", nil, refused
				}
				leases.Add(1)
				return checkout, func() { leases.Add(-1) }, nil
			},
		))
		open := func(worktree, cwd, profileID string) (Handle, error) {
			return manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Worktree: worktree, Cwd: cwd, Shell: "sh",
				Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: profileID},
			})
		}
		procs := make([]*fakeProc, 0, 2)
		for cwd, want := range map[string]string{"": checkout, "child": filepath.Join(checkout, "child")} {
			handle, err := open("wt-ready", cwd, "profile-a")
			if err != nil {
				t.Fatalf("Open(worktree, cwd=%q) error = %v", cwd, err)
			}
			want, _ = filepath.EvalSymlinks(want)
			if got := handle.Info().Cwd; got != want {
				t.Fatalf("Open(worktree, cwd=%q).Cwd = %q, want %q", cwd, got, want)
			}
			procs = append(procs, receiveStartedProc(t, starter))
		}
		if got := leases.Load(); got != 2 {
			t.Fatalf("worktree usage leases = %d, want one per running terminal", got)
		}
		started := starter.starts.Load()
		for _, tc := range []struct {
			name, worktree, cwd, profile string
			code                         ErrorCode
			sentinel                     error
		}{
			{name: "project root cwd", worktree: "wt-ready", cwd: root, profile: "profile-a",
				code: ErrorCodeInvalidCwd, sentinel: ErrInvalidCwd},
			{name: "pending worktree", worktree: "wt-pending", profile: "profile-a",
				code: ErrorCodeWorktreeNotReady, sentinel: ErrWorktreeNotReady},
			{name: "foreign profile", worktree: "wt-ready", profile: "profile-b",
				code: ErrorCodeWorktreeNotFound, sentinel: ErrWorktreeNotFound},
		} {
			_, err := open(tc.worktree, tc.cwd, tc.profile)
			terminalErr, ok := errors.AsType[*Error](err)
			if !ok || terminalErr.Code != tc.code || !errors.Is(err, tc.sentinel) {
				t.Fatalf("%s: Open() error = %#v, want %s", tc.name, err, tc.code)
			}
		}
		if got := starter.starts.Load(); got != started {
			t.Fatalf("refused worktree opens started %d processes", got-started)
		}
		if got := leases.Load(); got != 2 {
			t.Fatalf("worktree usage leases after refusals = %d, want 2 (a refused open releases its lease)", got)
		}
		code := 0
		for _, proc := range procs {
			proc.complete(terminalExit("exited", &code, nil))
		}
		deadline := time.Now().Add(2 * time.Second)
		for leases.Load() != 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := leases.Load(); got != 0 {
			t.Fatalf("worktree usage leases after exit = %d, want 0", got)
		}
		if _, err := open("", "", "profile-a"); err != nil {
			t.Fatalf("Open(no worktree) error = %v", err)
		}
		if got := calls.Load(); got != 5 {
			t.Fatalf("worktree resolver calls = %d, want 5 (none without a worktree)", got)
		}
	})

	t.Run("Should keep the worktree lease until a rolled-back shell actually exits", func(t *testing.T) {
		t.Parallel()
		checkout := t.TempDir()
		var leases atomic.Int32
		var starter *fakePTY
		manager, starterPTY, _ := newTestManager(t, DefaultSettings(),
			WithWorktreeRootResolver(func(context.Context, string, string, string) (string, func(), error) {
				leases.Add(1)
				return checkout, func() { leases.Add(-1) }, nil
			}),
			withProcessRegister(func(context.Context, toolruntime.RegisterConfig) (processCheckpoint, error) {
				starter.latest().failKill(errors.New("kill refused"))
				return nil, errors.New("process registry unavailable")
			}),
		)
		starter = starterPTY
		_, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Worktree: "wt-ready", Shell: "sh",
			Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
		})
		if err == nil {
			t.Fatal("Open() with a failing process registry succeeded")
		}
		if got := leases.Load(); got != 1 {
			t.Fatalf("worktree leases while the unkilled shell lives = %d, want 1", got)
		}
		code := 0
		receiveStartedProc(t, starter).complete(terminalExit("exited", &code, nil))
		deadline := time.Now().Add(2 * time.Second)
		for leases.Load() != 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := leases.Load(); got != 0 {
			t.Fatalf("worktree leases after the shell exited = %d, want 0", got)
		}
	})

	t.Run("Should refuse a worktree outside an agent's bound execution root", func(t *testing.T) {
		t.Parallel()
		bound, other := t.TempDir(), t.TempDir()
		manager, starter, _ := newTestManager(t, DefaultSettings(),
			WithExecutionRootResolver(func(context.Context, string, Actor) (string, error) { return bound, nil }),
			WithWorktreeRootResolver(func(_ context.Context, _, _, ref string) (string, func(), error) {
				if ref == "wt-bound" {
					return bound, nil, nil
				}
				return other, nil, nil
			}),
		)
		actor := Actor{
			Kind: ActorKindAgent, ID: "agent-a", ProfileID: "profile-a",
			SessionID: "session-a", RunID: "run-a", Generation: 1,
		}
		_, err := manager.Open(
			t.Context(),
			OpenRequest{WS: "workspace-a", Worktree: "wt-other", Shell: "sh", Actor: actor},
		)
		if terminalErr, ok := errors.AsType[*Error](err); !ok || terminalErr.Code != ErrorCodeInvalidCwd {
			t.Fatalf("Open(foreign worktree) error = %#v, want invalid_cwd", err)
		}
		if starter.starts.Load() != 0 {
			t.Fatal("refused worktree started a process")
		}
		handle, err := manager.Open(
			t.Context(),
			OpenRequest{WS: "workspace-a", Worktree: "wt-bound", Shell: "sh", Actor: actor},
		)
		if err != nil {
			t.Fatalf("Open(bound worktree) error = %v", err)
		}
		want, _ := filepath.EvalSymlinks(bound)
		if got := handle.Info().Cwd; got != want {
			t.Fatalf("Open(bound worktree).Cwd = %q, want %q", got, want)
		}
	})

	t.Run(
		"Should fall back from an unavailable requested shell and report the actual shell [UT-005]",
		func(t *testing.T) {
			t.Parallel()
			settings := DefaultSettings()
			settings.DefaultShell = "sh"
			manager, _, _ := newTestManager(t, settings)
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "/definitely/not/a/shell",
				Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
				Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			if shell := handle.Info().Shell; filepath.Base(shell) != "sh" {
				t.Fatalf("Info.Shell = %q, want resolved sh", shell)
			}
		},
	)

	t.Run("Should default to the account login shell only when nothing names a shell", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Windows accounts record no login shell")
		}
		accountShell := filepath.Join(t.TempDir(), "fish")
		if err := os.WriteFile(accountShell, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name, requested, configured string
			wantBase                    string
			wantLookups                 int32
		}{
			{name: "default", wantBase: "fish", wantLookups: 1},
			{name: "configured", configured: "sh", wantBase: "sh"},
			{name: "requested", requested: "sh", configured: "/definitely/not/a/shell", wantBase: "sh"},
		}
		for _, tc := range cases {
			t.Run("Should resolve the "+tc.name+" shell", func(t *testing.T) {
				t.Parallel()
				var lookups atomic.Int32
				resolver := WithAccountShellResolver(func(context.Context) (string, error) {
					lookups.Add(1)
					return accountShell, nil
				})

				settings := DefaultSettings()
				settings.DefaultShell = tc.configured
				manager, _, _ := newTestManager(t, settings, resolver)
				handle, err := manager.Open(t.Context(), OpenRequest{
					WS: "workspace-a", Shell: tc.requested,
					Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
					Capabilities: Capabilities{Interactive: true},
				})
				if err != nil {
					t.Fatalf("%s: Open() error = %v", tc.name, err)
				}
				if shell := handle.Info().Shell; filepath.Base(shell) != tc.wantBase {
					t.Fatalf("%s: Info.Shell = %q, want %s", tc.name, shell, tc.wantBase)
				}
				if got := lookups.Load(); got != tc.wantLookups {
					t.Fatalf("%s: account shell lookups = %d, want %d", tc.name, got, tc.wantLookups)
				}
			})
		}
	})

	t.Run("Should fall back past a missing or failing account login shell", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows accounts record no login shell")
		}
		for name, resolver := range map[string]AccountShellResolver{
			"missing": func(context.Context) (string, error) { return "/definitely/not/fish", nil },
			"failing": func(context.Context) (string, error) { return "", errors.New("directory services down") },
		} {
			t.Run("Should recover from a "+name+" account shell", func(t *testing.T) {
				fallback := filepath.Join(t.TempDir(), "inherited-shell")
				if err := os.WriteFile(fallback, []byte("#!/bin/sh\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("SHELL", fallback)
				manager, _, _ := newTestManager(t, DefaultSettings(), WithAccountShellResolver(resolver))
				handle, err := manager.Open(t.Context(), OpenRequest{
					WS:           "workspace-a",
					Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
					Capabilities: Capabilities{Interactive: true},
				})
				if err != nil {
					t.Fatalf("%s: Open() error = %v", name, err)
				}
				shell := handle.Info().Shell
				if shell != fallback {
					t.Fatalf("%s: Info.Shell = %q, want inherited shell %q", name, shell, fallback)
				}
			})
		}
	})
}

func TestSessionTailReadContract(t *testing.T) {
	t.Parallel()

	t.Run("Should match screen modes to the applied VT sequence through a burst", func(t *testing.T) {
		t.Parallel()
		target, _, _, _ := openIdlePrompt(t)
		frames := [...]string{"\x1b[?1006h", "\x1b[?1016h"}
		width := uint64(len(frames[0]))
		check := func() uint64 {
			t.Helper()
			screen, err := target.Screen(t.Context(), ReadOptions{View: terminalViewScreen, IncludeModes: true})
			if err != nil {
				t.Fatal(err)
			}
			if screen.Busy || screen.Seq == 0 {
				return 0
			}
			want := resetSequence + frames[(screen.Seq/width-1)%2]
			if screen.ModePreamble != want {
				t.Fatalf("screen at %d has preamble %q, want %q", screen.Seq, screen.ModePreamble, want)
			}
			return screen.Seq
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for i := range 2 * screenModeHistoryLimit {
				target.acceptOutput([]byte(frames[i%2]))
			}
		}()
		defer func() { <-done }()
		for range 24 {
			check()
		}
		<-done
		waitForTerminalTail(t, target, "VT did not apply the last mode", func(tail *ReadResult) bool {
			return check() == tail.Seq
		})
	})

	t.Run("Should filter retained text before grep and byte limits on snapshots and cursor reads", func(t *testing.T) {
		t.Parallel()
		const secret = "terminal-tail-fixture-credential"
		const start = "\x1b[32mready\x1b[0m"
		s := &session{ring: NewRing(8192)}
		_, cursor := s.ring.Append([]byte("skip\n"))
		s.ring.Append([]byte(start + "\n" + secret + "€\n"))
		_, seq := s.ring.Append([]byte("end"))
		t.Cleanup(redact.RegisterDynamicSecret(secret))
		check := func(options ReadOptions, want string, truncated bool) {
			t.Helper()
			result, err := s.readTail(options)
			if err != nil || result.Content != want || result.Seq != seq || result.Truncated != truncated ||
				!result.Untrusted {
				t.Fatalf("readTail(%+v) content differs from %q, error = %v", options, want, err)
			}
		}
		check(ReadOptions{}, "skip\n"+start+"\n"+redact.Marker+"€\nend", false)
		check(ReadOptions{SinceSeq: cursor}, start+"\n"+redact.Marker+"€\nend", false)
		check(ReadOptions{Grep: "REDACTED", MaxBytes: 2}, "", true)
		check(ReadOptions{Grep: "REDACTED"}, redact.Marker+"€", false)
		check(ReadOptions{SinceSeq: cursor, Grep: "absent"}, "0 matches of 3 lines", false)
	})

	t.Run("Should recognize both C1 encodings and preserve a redacted input segment", func(t *testing.T) {
		t.Parallel()
		s := &session{ring: NewRing(8192)}
		s.ring.Append([]byte("a\x9d7;hidden\x9cb\u0090hidden\u009cc\x1b]8;;url\aok\x1b]8;;\a"))
		s.ring.AppendRedactedInput(5)
		_, seq := s.ring.Append([]byte("\x1bPdrop\x1b\\after"))
		got, err := s.readTail(ReadOptions{})
		if err != nil || got.Seq != seq || got.Content != "abcokhidden input · 5 charactersafter" ||
			len(got.Segments) != 3 || got.Segments[1] != RedactedInputMarker(5) {
			t.Fatalf("filtered tail = %+v, error = %v", got, err)
		}
	})

	t.Run("Should select pipe lines after filtering and before grep and byte limits", func(t *testing.T) {
		t.Parallel()
		const secret = "terminal-pipe-range-credential"
		t.Cleanup(redact.RegisterDynamicSecret(secret))
		s := &session{ring: NewRing(8192), info: Info{Mode: ModePipe}}
		s.ring.Append([]byte("first\n\nmid\x1b]7;private\nhidden\a€\n" + secret + "\n"))
		s.ring.AppendRedactedInput(4)
		_, seq := s.ring.Append([]byte("\nlast\n"))
		check := func(options ReadOptions, want string, truncated bool) {
			t.Helper()
			result, err := s.readLines(t.Context(), options)
			if err != nil || result.Content != want || result.Seq != seq ||
				result.Truncated != truncated || !result.Untrusted {
				t.Fatalf("readLines(%+v) = %+v, %v, want %q (truncated %v)", options, result, err, want, truncated)
			}
		}
		check(ReadOptions{FromLine: -1, ToLine: 2}, "first\n", false)
		check(ReadOptions{FromLine: 1, ToLine: 3}, "\nmid€", false)
		check(ReadOptions{FromLine: 2, ToLine: 4, Grep: "mid|REDACTED"}, "mid€\n"+redact.Marker, false)
		check(ReadOptions{ToLine: 3, Grep: "mid", MaxBytes: 2}, "", true)
		check(ReadOptions{FromLine: 4}, "hidden input · 4 characters\nlast\n", false)
		check(ReadOptions{FromLine: 5, ToLine: 6}, "last", false)
		check(ReadOptions{FromLine: 5, ToLine: 80}, "last\n", false)
		check(ReadOptions{FromLine: 5, ToLine: 4}, "", false)
		check(ReadOptions{FromLine: 7}, "", false)
		check(ReadOptions{FromLine: 9, Grep: "mid"}, "0 matches of 1 lines", false)
	})

	t.Run("Should select rendered PTY lines while preserving raw tail bytes", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		input := "one\r\ntwo\r\n❯ a\babc"
		if err := starter.latest().emit([]byte(input)); err != nil {
			t.Fatal(err)
		}
		tail := waitForTailContent(t, handle, "a\babc")
		if tail.Content != input {
			t.Fatalf("raw tail = %q, want %q", tail.Content, input)
		}
		lines, err := handle.Screen(t.Context(), ReadOptions{View: "lines", FromLine: 1, ToLine: 3, Grep: "^❯"})
		if err != nil || lines.Content != "❯ abc" || lines.Seq != tail.Seq || !lines.Untrusted {
			t.Fatalf("rendered lines = %#v, error = %v", lines, err)
		}
	})

	t.Run("Should render only retained bytes after scrollback trimming", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.ScrollbackBytes = 8
		manager, starter, _ := newTestManager(t, settings)
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		if err := starter.latest().emit([]byte("discarded history\r\nretained")); err != nil {
			t.Fatal(err)
		}
		waitForTailContent(t, handle, "retained")
		lines, err := handle.Screen(t.Context(), ReadOptions{View: "lines"})
		if err != nil || lines.Content != "retained" {
			t.Fatalf("retained rendered lines = %#v, error = %v", lines, err)
		}
	})

	t.Run("Should trim a partial UTF-8 rune from the front of a bounded tail", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		if err := starter.latest().emit([]byte("a€b")); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		deadline := time.NewTimer(time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			read, err := handle.Screen(t.Context(), ReadOptions{View: "tail", MaxBytes: 3})
			if err != nil {
				t.Fatalf("Screen(tail) error = %v", err)
			}
			if read.Seq == 5 {
				if got, want := read.Content, "b"; got != want {
					t.Fatalf("Screen(tail).Content = %q, want %q", got, want)
				}
				if !read.Truncated {
					t.Fatal("Screen(tail).Truncated = false, want true")
				}
				break
			}
			select {
			case <-deadline.C:
				t.Fatalf("Screen(tail).Seq = %d, want 5", read.Seq)
			case <-ticker.C:
			}
		}
	})
}

func TestSessionAttachReplayAndResizeContract(t *testing.T) {
	t.Parallel()

	t.Run("Should keep draining output while a device query reply waits on input", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		proc := starter.latest()
		release := make(chan struct{})
		proc.mu.Lock()
		proc.writeRelease = release
		proc.mu.Unlock()
		if err := proc.emit([]byte("\x1b[c drawing continues")); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		waitForTailContent(t, handle, "drawing continues")
		close(release)
		waitForInput(t, proc, primaryDeviceAttributesReply)
	})

	t.Run("Should answer a startup device query only while no viewer can answer it", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		proc := starter.latest()
		// One query split over three reads, then two in a row whose second spans the next read.
		for _, chunk := range []string{"fish \x1b", "[", "c", "\x1b[c\x1b[", "0c"} {
			if err := proc.emit([]byte(chunk)); err != nil {
				t.Fatalf("emit() error = %v", err)
			}
		}
		threeReplies := strings.Repeat(primaryDeviceAttributesReply, 3)
		waitForInput(t, proc, threeReplies)

		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		observer, err := handle.Attach(t.Context(), AttachOptions{Mode: "read", Actor: actor})
		if err != nil {
			t.Fatalf("Attach(read) error = %v", err)
		}
		if err := proc.emit([]byte("\x1b[c")); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		fourReplies := strings.Repeat(primaryDeviceAttributesReply, 4)
		waitForInput(t, proc, fourReplies)
		if err := observer.Close(); err != nil {
			t.Fatalf("Close(read) error = %v", err)
		}
		viewer, err := handle.Attach(t.Context(), AttachOptions{Mode: "write", Actor: actor, Cols: 80, Rows: 24})
		if err != nil {
			t.Fatalf("Attach() error = %v", err)
		}
		t.Cleanup(func() {
			if err := viewer.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		if err := proc.emit([]byte("\x1b[0c ready")); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		waitForTailContent(t, handle, "ready")
		if got := proc.inputString(); got != fourReplies {
			t.Fatalf("input = %q, want only the replies sent before the writer attached", got)
		}
	})

	for _, mode := range []string{"read", "write"} {
		t.Run("Should drain process output while an attached "+mode+" viewer stops consuming", func(t *testing.T) {
			t.Parallel()
			manager, starter, _ := newTestManager(t, DefaultSettings())
			handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
			actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			viewer, err := handle.Attach(t.Context(), AttachOptions{Mode: mode, Flow: "ack", Actor: actor})
			if err != nil {
				t.Fatalf("Attach() error = %v", err)
			}
			t.Cleanup(func() {
				if err := viewer.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			})
			assertAttachedFrame(t, receiveSubscriptionFrame(t, viewer), 0, false)
			payload := bytes.Repeat([]byte("progress\r\n"), 128*1024)
			emitted := make(chan error, 1)
			go func() { emitted <- starter.latest().emit(payload) }()
			select {
			case err := <-emitted:
				if err != nil {
					t.Fatalf("emit() error = %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("process output stalled behind an attached viewer without ACKs")
			}
			waitForTerminalTail(t, handle, "reader did not observe background progress", func(tail *ReadResult) bool {
				return tail.Seq == uint64(len(payload))
			})
			if err := viewer.Close(); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
			// A fresh subscription must get the complete retained output, however large it is.
			reconnected, err := handle.Attach(t.Context(), AttachOptions{Mode: mode, Flow: "ack", Actor: actor})
			if err != nil {
				t.Fatalf("Attach() after background output error = %v", err)
			}
			t.Cleanup(func() {
				if err := reconnected.Close(); err != nil {
					t.Errorf("Close() reconnected viewer error = %v", err)
				}
			})
			if err := starter.latest().emit([]byte("after reattach\r\n")); err != nil {
				t.Fatalf("emit() after reattach error = %v", err)
			}
			waitForTerminalTail(t, handle, "reader stalled after reattach", func(tail *ReadResult) bool {
				return tail.Seq == uint64(len(payload)+len("after reattach\r\n"))
			})
			// Only consume after proving that this fresh viewer cannot stall the PTY.
			assertAttachedFrame(t, receiveSubscriptionFrame(t, reconnected), uint64(len(payload)), true)
			stream := append(slices.Clone(payload), "after reattach\r\n"...)
			next := uint64(0)
			for next < uint64(len(stream)) {
				frame := receiveSubscriptionFrame(t, reconnected)
				if frame.Op == terminalwire.ServerOpGap {
					t.Fatalf("reattached viewer lost output at %d: %s", next, frame.Payload)
				}
				if frame.Op != terminalwire.ServerOpOutput {
					continue
				}
				if next == 0 {
					next = frame.Seq
					if kept := len(payload) - int(next); kept < DefaultSettings().ScrollbackBytes-256 {
						t.Fatalf("replay holds %d bytes, want the retained output", kept)
					}
				}
				end := frame.Seq + uint64(len(frame.Payload))
				if frame.Seq != next || len(frame.Payload) > outputReadBytes || end > uint64(len(stream)) ||
					!bytes.Equal(frame.Payload, stream[frame.Seq:end]) {
					t.Fatalf("output frame at %d with %d bytes, want the next bytes at %d",
						frame.Seq, len(frame.Payload), next)
				}
				next = end
			}
		})
	}

	t.Run(
		"Should allow concurrent writable attachments and serialize complete submissions [UT-018]",
		func(t *testing.T) {
			t.Parallel()
			manager, starter, _ := newTestManager(t, DefaultSettings())
			humanA := Actor{Kind: ActorKindHuman, ID: "human-a", ProfileID: "profile-a"}
			humanB := Actor{Kind: ActorKindHuman, ID: "human-b", ProfileID: "profile-a"}
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: humanA,
				Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			proc := receiveStartedProc(t, starter)
			subscriptions := make([]Subscription, 0, 2)
			for index, actor := range []Actor{humanA, humanB} {
				subscriber, attachErr := handle.Attach(t.Context(), AttachOptions{
					Mode: "write", Flow: "ack", Actor: actor,
				})
				if attachErr != nil {
					t.Fatalf("Attach(writer %d) error = %v", index, attachErr)
				}
				t.Cleanup(func() {
					if closeErr := subscriber.Close(); closeErr != nil {
						t.Errorf("subscriber Close() error = %v", closeErr)
					}
				})
				assertAttachedFrame(t, receiveSubscriptionFrame(t, subscriber), 0, false)
				assertPresenceFrame(t, receiveSubscriptionFrame(t, subscriber), index+1)
				subscriptions = append(subscriptions, subscriber)
			}
			assertPresenceFrame(t, receiveSubscriptionFrame(t, subscriptions[0]), 2)

			firstStarted := make(chan struct{})
			releaseFirst := make(chan struct{})
			proc.blockWrites(firstStarted, releaseFirst, nil)
			firstDone := make(chan error, 1)
			secondDone := make(chan error, 1)
			go func() { firstDone <- handle.Write(t.Context(), humanA, []byte("first")) }()
			<-firstStarted
			go func() { secondDone <- handle.Write(t.Context(), humanB, []byte("second")) }()
			select {
			case err := <-secondDone:
				close(releaseFirst)
				t.Fatalf("second Write() completed before the first submission: %v", err)
			default:
			}
			close(releaseFirst)
			if err := <-firstDone; err != nil {
				t.Fatalf("first Write() error = %v", err)
			}
			if err := <-secondDone; err != nil {
				t.Fatalf("second Write() error = %v", err)
			}
			if got := proc.inputString(); got != "firstsecond" {
				t.Fatalf("serialized input = %q, want %q", got, "firstsecond")
			}
		},
	)

	t.Run("Should keep the session running when the last viewer detaches [UT-121]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		proc := starter.latest()
		human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		writer, err := handle.Attach(t.Context(), AttachOptions{Mode: "write", Flow: "ack", Actor: human})
		if err != nil {
			t.Fatalf("Attach(writer) error = %v", err)
		}
		assertAttachedFrame(t, receiveSubscriptionFrame(t, writer), 0, false)
		if err := writer.Close(); err != nil {
			t.Fatalf("writer Close() error = %v", err)
		}
		select {
		case <-proc.done:
			t.Fatal("detaching the last viewer signaled the PTY")
		default:
		}
		info := handle.Info()
		if info.State != "running" || info.Exit != nil {
			t.Fatalf("post-detach info = state %q exit %#v, want running with no exit", info.State, info.Exit)
		}
	})

	t.Run("Should continue exactly or send a complete truncated resync [IT-004]", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.ScrollbackBytes = 8
		manager, _, _ := newTestManager(t, settings)
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		item := handle.(*session)
		item.ring.Append([]byte("abcdefghij"))
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}

		continued, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "read", Flow: "drop", AfterSeq: 6, Actor: actor,
		})
		if err != nil {
			t.Fatalf("Attach(continuation) error = %v", err)
		}
		t.Cleanup(func() {
			if err := continued.Close(); err != nil {
				t.Errorf("continuation Close() error = %v", err)
			}
		})
		attached := receiveSubscriptionFrame(t, continued)
		assertAttachedFrame(t, attached, 10, false)
		output := receiveSubscriptionFrame(t, continued)
		if output.Op != terminalwire.ServerOpOutput || output.Seq != 6 || !bytes.Equal(output.Payload, []byte("ghij")) {
			t.Fatalf("continuation OUTPUT = %#v", output)
		}

		resynced, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "read", Flow: "drop", AfterSeq: 0, Actor: actor,
		})
		if err != nil {
			t.Fatalf("Attach(resync) error = %v", err)
		}
		t.Cleanup(func() {
			if err := resynced.Close(); err != nil {
				t.Errorf("resync Close() error = %v", err)
			}
		})
		assertAttachedFrame(t, receiveSubscriptionFrame(t, resynced), 10, true)
		output = receiveSubscriptionFrame(t, resynced)
		wantResync := []byte("cdefghij")
		if output.Op != terminalwire.ServerOpOutput || output.Seq != 2 || !bytes.Equal(output.Payload, wantResync) {
			t.Fatalf("resync OUTPUT = %#v, want seq=2 payload=%q", output, wantResync)
		}

		// One line above the retention limit leaves no output, but the replay still has an end.
		item.ring.Append([]byte("0123456789\n"))
		emptied, err := handle.Attach(t.Context(), AttachOptions{Mode: "read", Flow: "drop", Actor: actor})
		if err != nil {
			t.Fatalf("Attach(empty replay) error = %v", err)
		}
		t.Cleanup(func() {
			if err := emptied.Close(); err != nil {
				t.Errorf("empty replay Close() error = %v", err)
			}
		})
		assertAttachedFrame(t, receiveSubscriptionFrame(t, emptied), 21, true)
		output = receiveSubscriptionFrame(t, emptied)
		if output.Op != terminalwire.ServerOpOutput || output.Seq != 21 || len(output.Payload) != 0 {
			t.Fatalf("empty replay OUTPUT = %#v, want an empty frame at 21", output)
		}
	})

	t.Run("Should take the minimum write vote and ignore read watchers [IT-006]", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxSubscribers = 3
		manager, starter, _ := newTestManager(t, settings)
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		first, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "write", Flow: "ack", Cols: 120, Rows: 40, Actor: actor,
		})
		if err != nil {
			t.Fatalf("Attach(first writer) error = %v", err)
		}
		t.Cleanup(func() {
			if err := first.Close(); err != nil {
				t.Errorf("first writer Close() error = %v", err)
			}
		})
		second, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "write", Flow: "ack", Cols: 100, Rows: 30, Actor: actor,
		})
		if err != nil {
			t.Fatalf("Attach(second writer) error = %v", err)
		}
		watcher, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "read", Flow: "drop", Cols: 20, Rows: 5, Actor: actor,
		})
		if err != nil {
			t.Fatalf("Attach(watcher) error = %v", err)
		}
		if err := watcher.Resize(20, 5); !errors.Is(err, ErrWriteAttachmentRequired) ||
			terminalErrorCode(err) != "" {
			t.Fatalf("watcher Resize() error = %v, want untyped write-attachment requirement", err)
		}
		if got, ok := starter.latest().latestResize(); !ok || got != (fakeResize{cols: 100, rows: 30}) {
			t.Fatalf("authoritative resize = %#v/%v, want 100x30", got, ok)
		}
		if handle.Info().Viewers != 3 {
			t.Fatalf("Viewers = %d, want 3", handle.Info().Viewers)
		}
		if err := second.Close(); err != nil {
			t.Fatalf("second writer Close() error = %v", err)
		}
		if got, ok := starter.latest().latestResize(); !ok || got != (fakeResize{cols: 120, rows: 40}) {
			t.Fatalf("resize after second writer = %#v/%v, want 120x40", got, ok)
		}
		if err := first.Resize(90, 20); err != nil {
			t.Fatalf("first writer Resize() error = %v", err)
		}
		if got, ok := starter.latest().latestResize(); !ok || got != (fakeResize{cols: 90, rows: 20}) {
			t.Fatalf("resize after first writer update = %#v/%v, want 90x20", got, ok)
		}
		if err := watcher.Close(); err != nil {
			t.Fatalf("watcher Close() error = %v", err)
		}
	})

	t.Run("Should roll the PTY size back when the emulator resize fails", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		writer, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "write", Flow: "ack", Cols: 120, Rows: 40, Actor: actor,
		})
		if err != nil {
			t.Fatalf("Attach(writer) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := writer.Close(); closeErr != nil {
				t.Errorf("writer Close() error = %v", closeErr)
			}
		})
		item := handle.(*session)
		if err := item.vt.Close(); err != nil {
			t.Fatalf("emulator Close() error = %v", err)
		}
		if err := writer.Resize(100, 30); err == nil {
			t.Fatal("Resize(with closed emulator) error = nil")
		}
		if got, ok := starter.latest().latestResize(); !ok || got != (fakeResize{cols: 120, rows: 40}) {
			t.Fatalf("PTY size after rollback = %#v/%v, want 120x40", got, ok)
		}
		item.mu.RLock()
		cols, rows := item.cols, item.rows
		item.mu.RUnlock()
		if cols != 120 || rows != 40 {
			t.Fatalf("session size after rollback = %dx%d, want 120x40", cols, rows)
		}
	})
}

func receiveSubscriptionFrame(t *testing.T, subscription Subscription) Frame {
	t.Helper()
	select {
	case frame := <-subscription.Frames():
		return frame
	case <-time.After(time.Second):
		t.Fatal("subscription frame timed out")
		return Frame{}
	}
}

func assertPresenceFrame(t *testing.T, frame Frame, viewers int) {
	t.Helper()
	if frame.Op != terminalwire.ServerOpPresence {
		t.Fatalf("presence opcode = 0x%02x, want PRESENCE", frame.Op)
	}
	var payload presenceFramePayload
	if err := json.Unmarshal(frame.Payload, &payload); err != nil {
		t.Fatalf("decode PRESENCE: %v", err)
	}
	if payload.Viewers != viewers {
		t.Fatalf("PRESENCE viewers = %d, want %d", payload.Viewers, viewers)
	}
}

func assertAttachedFrame(t *testing.T, frame Frame, sequence uint64, truncated bool) {
	t.Helper()
	if frame.Op != terminalwire.ServerOpAttached {
		t.Fatalf("initial opcode = 0x%02x, want ATTACHED", frame.Op)
	}
	var payload struct {
		Seq       string `json:"seq"`
		Truncated bool   `json:"truncated"`
		Preamble  string `json:"preamble"`
	}
	if err := json.Unmarshal(frame.Payload, &payload); err != nil {
		t.Fatalf("decode ATTACHED: %v", err)
	}
	if payload.Seq != strconv.FormatUint(sequence, 10) || payload.Truncated != truncated {
		t.Fatalf("ATTACHED = %#v, want seq=%d truncated=%v", payload, sequence, truncated)
	}
	wantPreamble := ""
	if truncated {
		wantPreamble = resetSequence
	}
	if payload.Preamble != wantPreamble {
		t.Fatalf("ATTACHED preamble = %q, want %q", payload.Preamble, wantPreamble)
	}
}

func TestManagerRetentionAndReaper(t *testing.T) {
	t.Parallel()

	t.Run("Should retain exited handles then expose bounded expiry tombstones [UT-058]", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
		var clockMu sync.Mutex
		clock := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		}
		settings := DefaultSettings()
		settings.ExitRetention = time.Minute
		manager, starter, _ := newTestManager(t, settings, WithClock(clock))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		id := handle.Info().ID
		code := 0
		starter.latest().complete(terminalExit("exited", &code, nil))
		waitDone(t, manager, "workspace-a", "profile-a", id)
		if _, err := manager.Handle(t.Context(), "workspace-a", "profile-a", id); err != nil {
			t.Fatalf("Handle(retained) error = %v", err)
		}
		if _, err := manager.Handle(
			t.Context(),
			"workspace-a",
			"profile-b",
			id,
		); !errors.Is(
			err,
			ErrNotFound,
		) {
			t.Fatalf("Handle(cross-profile exited) error = %v, want not found", err)
		}
		clockMu.Lock()
		now = now.Add(2 * time.Minute)
		clockMu.Unlock()
		manager.reap(t.Context())
		if _, err := manager.Handle(t.Context(), "workspace-a", "profile-a", id); !errors.Is(err, ErrExpired) {
			t.Fatalf("Handle(expired) error = %v, want expired", err)
		}

		for index := range maxTombstones + 4 {
			key := terminalKey{
				workspaceID: "workspace-a",
				profileID:   "profile-a",
				id:          ID(fmt.Sprintf("term_%03d", index)),
			}
			item := &session{}
			manager.mu.Lock()
			manager.terminals[key] = item
			manager.mu.Unlock()
			manager.removeWithTombstone(key, item, clock().Add(time.Hour))
		}
		manager.mu.RLock()
		count := len(manager.tombstones)
		manager.mu.RUnlock()
		if count != maxTombstones {
			t.Fatalf("tombstones = %d, want %d", count, maxTombstones)
		}
	})

	t.Run("Should return the recorded exit without error when closing an exited terminal [UT-119]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		id := handle.Info().ID
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		code := 0
		starter.latest().complete(terminalExit("exited", &code, nil))
		waitDone(t, manager, "workspace-a", "profile-a", id)
		for _, attempt := range []string{"first", "second"} {
			exit, err := manager.Close(t.Context(), "workspace-a", id, actor, SignalHUP)
			if err != nil {
				t.Fatalf("Close(exited, %s) error = %v, want nil", attempt, err)
			}
			if exit == nil || exit.Cause != "exited" || exit.Code == nil || *exit.Code != 0 {
				t.Fatalf("Close(exited, %s) exit = %#v, want recorded exit 0", attempt, exit)
			}
		}
	})

	t.Run("Should linearize idle reaping against attachment activity [UT-059][IT-018]", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
		var clockMu sync.Mutex
		clock := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		}
		settings := DefaultSettings()
		settings.DetachedTTL = time.Minute
		manager, _, _ := newTestManager(t, settings, WithClock(clock))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		item := handle.(*session)
		clockMu.Lock()
		now = now.Add(2 * time.Minute)
		clockMu.Unlock()
		subscription, err := handle.Attach(
			t.Context(),
			AttachOptions{Mode: "read", Actor: Actor{Kind: ActorKindHuman, ID: "viewer", ProfileID: "profile-a"}},
		)
		if err != nil {
			t.Fatalf("Attach() error = %v", err)
		}
		if item.claimDetachedReap(clock(), settings.DetachedTTL) {
			t.Fatal("reaper claimed an attached terminal")
		}
		if err := subscription.Close(); err != nil {
			t.Fatalf("subscription.Close() error = %v", err)
		}
		clockMu.Lock()
		now = now.Add(2 * time.Minute)
		clockMu.Unlock()
		if !item.claimDetachedReap(clock(), settings.DetachedTTL) {
			t.Fatal("reaper did not claim an idle detached terminal")
		}
		if _, err := handle.Attach(t.Context(), AttachOptions{
			Mode: "read", Actor: Actor{Kind: ActorKindHuman, ID: "viewer", ProfileID: "profile-a"},
		}); !errors.Is(err, ErrExpired) {
			t.Fatalf("Attach(after reap claim) error = %v, want expired", err)
		}
		item.cancelDetachedReap()
		manager.reap(t.Context())
		if _, err := manager.Handle(
			t.Context(),
			"workspace-a",
			"profile-a",
			handle.Info().ID,
		); !errors.Is(
			err,
			ErrExpired,
		) {
			t.Fatalf("Handle(after reap) error = %v, want expired", err)
		}
	})

	t.Run("Should close only a verified idle shell that an agent left behind", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			ttl        time.Duration
			human      bool
			remote     bool
			keepRun    bool
			viewer     bool
			viewerLeft bool
			nextRun    bool
			lateWrite  bool
			processes  terminalpty.ProcessActivity
			freshPrint bool
			wantClosed bool
		}{
			{
				name: "Should close an idle remote shell without a run notification", remote: true, ttl: time.Minute, wantClosed: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			}, {
				name: "Should close an idle shell", ttl: time.Minute, wantClosed: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{
				name: "Should keep a shell that runs a program", ttl: time.Minute,
				processes: terminalpty.ProcessActivity{Verified: true, Foreground: true},
			},
			{
				name: "Should keep a shell with a background job", ttl: time.Minute,
				processes: terminalpty.ProcessActivity{Verified: true, Subprocess: true},
			},
			{name: "Should keep a shell that it cannot verify", ttl: time.Minute},
			{
				name: "Should keep a shell that somebody views", ttl: time.Minute, viewer: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{
				name: "Should keep a shell for one period after its viewer left", ttl: time.Minute, viewerLeft: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{
				name: "Should keep a shell that a later run of its session uses", ttl: time.Minute, nextRun: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{
				name: "Should close a shell after a late write of the ended run", ttl: time.Minute, lateWrite: true,
				processes: terminalpty.ProcessActivity{Verified: true}, wantClosed: true,
			},
			{
				name: "Should keep a shell with an open run", ttl: time.Minute, keepRun: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{
				name: "Should keep a shell that printed within the period", ttl: time.Minute, freshPrint: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{
				name: "Should keep a shell that a human opened", ttl: time.Minute, human: true,
				processes: terminalpty.ProcessActivity{Verified: true},
			},
			{name: "Should keep every shell when the rule is off", processes: terminalpty.ProcessActivity{Verified: true}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				clock := newTestClock()
				bus := NewNotifier(nil)
				closed := make(chan Event, 1)
				bus.Observe(func(_ context.Context, event Event) {
					if event.Kind == EventKindClosed {
						closed <- event
					}
				})
				settings := DefaultSettings()
				settings.AgentIdleTTL, settings.DetachedTTL = tc.ttl, time.Hour
				manager, starter, _ := newTestManager(t, settings, WithClock(clock.Now), WithNotifier(bus))
				var target *session
				switch {
				case tc.remote:
					handle, err := manager.Open(
						t.Context(),
						OpenRequest{WS: "workspace-a", Shell: "sh", Actor: testRemoteActor()},
					)
					if err != nil {
						t.Fatal(err)
					}
					target = handle.(*session)
				case tc.human:
					target = openTestTerminal(t, manager, "workspace-a", "profile-a").(*session)
				default:
					target, _ = openAgentShell(t, manager, starter)
				}
				proc := starter.latest()
				proc.mu.Lock()
				proc.processActivity = tc.processes
				proc.mu.Unlock()
				target.consumeMarkerFacts([]MarkerFacts{{Kind: "P", Cwd: "/tmp"}})
				var leave func()
				if tc.viewer || tc.viewerLeft {
					viewer, err := target.Attach(t.Context(), AttachOptions{
						Mode: "read", Actor: Actor{Kind: ActorKindHuman, ID: "viewer", ProfileID: "profile-a"},
					})
					if err != nil {
						t.Fatalf("Attach() error = %v", err)
					}
					leave = sync.OnceFunc(func() {
						if err := viewer.Close(); err != nil {
							t.Errorf("Close(viewer) error = %v", err)
						}
					})
					defer leave()
				}
				if !tc.keepRun && !tc.human && !tc.remote {
					manager.SessionRunEnded(t.Context(), "workspace-a", "profile-a", "session-child", "run-a", 1)
				}
				run := testAgentActor()
				if tc.nextRun {
					run.RunID = "run-b"
				}
				if tc.nextRun || tc.lateWrite {
					if err := target.Write(t.Context(), run, []byte("cd /tmp\r")); err != nil {
						t.Fatalf("Write() error = %v", err)
					}
					target.consumeMarkerFacts([]MarkerFacts{{Kind: "P", Cwd: "/tmp"}})
				}
				clock.advance(59 * time.Second)
				manager.reap(t.Context())
				if target.exited() {
					t.Fatal("reaper closed a shell before the period ended")
				}
				if tc.viewerLeft {
					leave()
				}
				if tc.freshPrint {
					emitPrompt(t, target, proc, "$ ", "$")
				}
				clock.advance(2 * time.Second)
				manager.reap(t.Context())
				if target.exited() != tc.wantClosed {
					t.Fatalf("exited = %t, want %t", target.exited(), tc.wantClosed)
				}
				if tc.nextRun {
					manager.SessionRunEnded(t.Context(), "workspace-a", "profile-a", "session-child", "run-b", 1)
					clock.advance(59 * time.Second)
					manager.reap(t.Context())
					if target.exited() {
						t.Fatal("reaper closed a shell before a full period after its later run")
					}
					clock.advance(2 * time.Second)
					manager.reap(t.Context())
					if !target.exited() {
						t.Fatal("reaper kept an idle shell after its later run ended")
					}
				}
				if tc.wantClosed {
					event := receiveTerminalEvent(t, closed)
					if event.Reason != closeReasonAgentIdle || event.Actor.Kind != ActorKindSystem ||
						event.Actor.ID != reaperActorID {
						t.Fatalf("closed event = %+v, want reason agent_idle from the reaper", event)
					}
				}
			})
		}
	})

	t.Run("Should close the idle shells of a session that ends and keep the busy ones", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithClock(clock.Now))
		open := func(activity terminalpty.ProcessActivity) *session {
			t.Helper()
			target, proc := openAgentShell(t, manager, starter)
			proc.mu.Lock()
			proc.processActivity = activity
			proc.mu.Unlock()
			target.consumeMarkerFacts([]MarkerFacts{{Kind: "P", Cwd: "/tmp"}})
			return target
		}
		idle := open(terminalpty.ProcessActivity{Verified: true})
		busy := open(terminalpty.ProcessActivity{Verified: true, Foreground: true})
		busyProc := starter.latest()
		unverified := open(terminalpty.ProcessActivity{})
		human := openTestTerminal(t, manager, "workspace-a", "profile-a").(*session)
		if closed, err := manager.CloseIdleSessionTerminals(t.Context(), "session-other"); err != nil || closed != 0 {
			t.Fatalf("CloseIdleSessionTerminals(other) = %d, %v, want none", closed, err)
		}
		closed, err := manager.CloseIdleSessionTerminals(t.Context(), "session-child")
		if err != nil || closed != 1 {
			t.Fatalf("CloseIdleSessionTerminals() = %d, %v, want one", closed, err)
		}
		if !idle.exited() || busy.exited() || unverified.exited() || human.exited() {
			t.Fatalf(
				"exited idle/busy/unverified/human = %t/%t/%t/%t, want only idle",
				idle.exited(), busy.exited(), unverified.exited(), human.exited(),
			)
		}

		// No run end came for this session. The rule still closes the shell after its program ends.
		busyProc.mu.Lock()
		busyProc.processActivity = terminalpty.ProcessActivity{Verified: true}
		busyProc.mu.Unlock()
		clock.advance(DefaultSettings().AgentIdleTTL + time.Second)
		manager.reap(t.Context())
		if !busy.exited() || unverified.exited() || human.exited() {
			t.Fatalf(
				"exited busy/unverified/human = %t/%t/%t, want only the shell whose program ended",
				busy.exited(), unverified.exited(), human.exited(),
			)
		}
	})
}

type blockedRestartRead struct {
	relaunchTestStore
	started  chan struct{}
	released chan struct{}
}

func (db *blockedRestartRead) ListEndedTerminalRecords(ctx context.Context, _ RecordScope) ([]Record, error) {
	close(db.started)
	<-ctx.Done()
	// Simulate a read that needs time to release the database after cancellation.
	time.Sleep(time.Millisecond)
	close(db.released)
	return nil, ctx.Err()
}

func TestManagerProfileAndShutdownLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should cancel and join the restart query before shutdown returns", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			db := &blockedRestartRead{started: make(chan struct{}), released: make(chan struct{})}
			manager, _, _ := newTestManager(t, DefaultSettings(), WithRecordStore(db))
			ready := make(chan struct{})
			close(ready)
			if err := manager.StartRelaunch(t.Context(), ready, RelaunchBoot{}); err != nil {
				t.Fatal(err)
			}
			<-db.started
			if err := manager.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			select {
			case <-db.released:
			default:
				t.Fatal("restart query still holds the database")
			}
		})
	})
	t.Run("Should release the signal barrier before an exited terminal finishes its journal", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			item := &session{exit: &Exit{}, done: make(chan struct{})}
			released := make(chan struct{})
			result := make(chan error, 1)
			go func() {
				_, err := item.closeWith(
					t.Context(),
					"shutdown",
					Actor{},
					func(Proc) error { return errors.New("unexpected signal") },
					func() { close(released) },
				)
				result <- err
			}()
			synctest.Wait()
			select {
			case <-released:
			default:
				t.Error("an exited terminal held the signal barrier")
			}
			close(item.done)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should close all terminals in parallel within the shutdown budget", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			manager, starter, _ := newTestManager(t, DefaultSettings())
			for range 5 {
				openTestTerminal(t, manager, "workspace-a", "profile-a")
				proc := starter.latest()
				proc.mu.Lock()
				proc.beforeKill = func() { time.Sleep(time.Second) }
				proc.mu.Unlock()
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if err := manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should attempt producer and journal cleanup after a terminal close failure", func(t *testing.T) {
		t.Parallel()
		killErr := errors.New("kill failed")
		journalErr := errors.New("journal shutdown failed")
		starter := &fakePTY{started: make(chan *fakeProc, 1)}
		journal := &shutdownProbeJournal{
			Journal: journalContractOnly{journal: &fakeRecordingJournal{}},
			err:     journalErr,
		}
		manager, err := NewManager(
			WithPTY(starter),
			WithJournal(journal),
			WithWorkspaceResolver(&staticWorkspaceResolver{workspace: workspacepkg.ResolvedWorkspace{
				ID: "workspace-a", RootDir: t.TempDir(),
				WorkspaceID: "workspace-a",
			}}),
			WithSettingsProvider(func(context.Context, string, string) (Settings, error) {
				return DefaultSettings(), nil
			}),
		)
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		proc := receiveStartedProc(t, starter)
		proc.failKill(killErr)
		t.Cleanup(func() { proc.complete(terminalExit("exited", new(0), nil)) })
		shutdownErr := manager.Shutdown(t.Context())
		if !errors.Is(shutdownErr, killErr) || !errors.Is(shutdownErr, journalErr) {
			t.Fatalf("Shutdown() error = %v, want terminal and journal cleanup failures", shutdownErr)
		}
		if !journal.called.Load() {
			t.Fatal("Shutdown() skipped journal cleanup after terminal close failure")
		}
	})

	t.Run("Should bound startup rollback and preserve every cleanup failure", func(t *testing.T) {
		t.Parallel()
		primaryErr := errors.New("insert failed")
		killErr := errors.New("kill failed")
		closeErr := errors.New("close failed")
		waitErr := errors.New("wait failed")
		completeErr := errors.New("complete failed")
		proc := &cleanupProbeProc{
			killErr: killErr, closeErr: closeErr, waitErr: waitErr,
			waitCtx: make(chan cleanupContextObservation, 1),
		}
		checkpoint := &cleanupProbeCheckpoint{
			completeErr: completeErr, completeCtx: make(chan cleanupContextObservation, 1),
		}
		parent, cancel := context.WithCancelCause(
			context.WithValue(t.Context(), cleanupContextKey{}, "caller-value"),
		)
		cancel(errors.New("request ended"))
		err := cleanupRegisteredProcess(parent, proc, checkpoint, primaryErr)
		for _, want := range []error{primaryErr, killErr, closeErr, waitErr, completeErr} {
			if !errors.Is(err, want) {
				t.Fatalf("cleanup error = %v, want joined cause %v", err, want)
			}
		}
		for name, observation := range map[string]cleanupContextObservation{
			"wait": <-proc.waitCtx, "complete": <-checkpoint.completeCtx,
		} {
			if observation.err != nil || observation.value != "caller-value" {
				t.Fatalf("%s cleanup context = err %v value %v", name, observation.err, observation.value)
			}
			if !observation.hasDeadline {
				t.Fatalf("%s cleanup context has no deadline", name)
			}
		}
	})

	t.Run("Should give process cleanup and durable completion independent bounded contexts", func(t *testing.T) {
		for _, testCase := range []struct {
			name string
			run  func(context.Context, *cleanupProbeProc, *cleanupProbeCheckpoint, error) error
		}{
			{
				name: "registered startup",
				run: func(
					ctx context.Context,
					proc *cleanupProbeProc,
					checkpoint *cleanupProbeCheckpoint,
					cause error,
				) error {
					return cleanupRegisteredProcess(ctx, proc, checkpoint, cause)
				},
			},
			{
				name: "exec rollback",
				run: func(
					ctx context.Context,
					proc *cleanupProbeProc,
					checkpoint *cleanupProbeCheckpoint,
					cause error,
				) error {
					return cleanupExecRun(ctx, &execRun{
						item: &session{proc: proc, processRecord: checkpoint},
					}, cause)
				},
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					primaryErr := errors.New("rollback failed")
					completeErr := errors.New("completion failed")
					proc := &cleanupProbeProc{
						waitForBound: true,
						waitCtx:      make(chan cleanupContextObservation, 1),
					}
					checkpoint := &cleanupProbeCheckpoint{
						completeErr: completeErr,
						completeCtx: make(chan cleanupContextObservation, 1),
					}
					parent := context.WithValue(t.Context(), cleanupContextKey{}, "caller-value")
					err := testCase.run(parent, proc, checkpoint, primaryErr)
					if !errors.Is(err, primaryErr) || !errors.Is(err, context.DeadlineExceeded) ||
						!errors.Is(err, completeErr) {
						t.Fatalf("cleanup error = %v, want primary, deadline, and completion failures", err)
					}
					waitObservation := <-proc.waitCtx
					if !errors.Is(waitObservation.err, context.DeadlineExceeded) || !waitObservation.hasDeadline {
						t.Fatalf("wait context = %#v, want exhausted bounded context", waitObservation)
					}
					completeObservation := <-checkpoint.completeCtx
					if completeObservation.err != nil || !completeObservation.hasDeadline ||
						completeObservation.value != "caller-value" {
						t.Fatalf(
							"completion context = %#v, want active bounded context with caller values",
							completeObservation,
						)
					}
				})
			})
		}
	})

	t.Run("Should close the emulator when a visible exec fails before publication", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings())
		item := newSession(
			t.Context(), manager, newFakeProc(1003), Info{Mode: ModePTY}, nil,
			testAgentActor(), DefaultSettings(), "", "", 80, 24, true,
		)
		cause := errors.New("publication failed")
		if err := cleanupExecRun(t.Context(), &execRun{item: item}, cause); !errors.Is(err, cause) {
			t.Fatalf("rollback lost the publication error: %v", err)
		}
		snapshot, err := item.vt.Screen(t.Context())
		if err != nil || !snapshot.Ended || !errors.Is(item.ctx.Err(), context.Canceled) {
			t.Fatalf("rollback left the visible terminal active: %v", err)
		}
	})

	t.Run("Should release an exec command identity exactly once during rollback", func(t *testing.T) {
		t.Parallel()

		var releases atomic.Int64
		run := &execRun{releaseCommandID: func() { releases.Add(1) }}
		cause := errors.New("publication failed")
		if err := cleanupExecRun(t.Context(), run, cause); !errors.Is(err, cause) {
			t.Fatalf("cleanupExecRun() error = %v, want cause", err)
		}
		run.releaseCommandIdentity()
		if got := releases.Load(); got != 1 {
			t.Fatalf("command identity releases = %d, want 1", got)
		}
	})

	t.Run("Should reject unavailable owners while existing reads remain available [UT-112]", func(t *testing.T) {
		t.Parallel()
		archived := errors.New("profile_archived")
		unavailable := errors.New("profile_unavailable")
		guard := &fakeProfileGuard{errors: map[string]error{}}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithProfileGuard(guard))
		existing := openTestTerminal(t, manager, "workspace-a", "profile-a")
		guard.mu.Lock()
		guard.errors["profile-a"] = archived
		guard.errors["profile-b"] = unavailable
		guard.mu.Unlock()
		for profileID, want := range map[string]error{"profile-a": archived, "profile-b": unavailable} {
			_, err := manager.Open(t.Context(), OpenRequest{
				WS:           "workspace-a",
				Shell:        "sh",
				Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: profileID},
				Capabilities: Capabilities{Interactive: true},
			})
			if !errors.Is(err, want) {
				t.Fatalf("Open(%s) error = %v, want %v", profileID, err, want)
			}
			_, err = manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "printf",
				Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: profileID},
			})
			if !errors.Is(err, want) {
				t.Fatalf("Exec(%s) error = %v, want %v", profileID, err, want)
			}
		}
		if got := starter.starts.Load(); got != 1 {
			t.Fatalf("process starts after unavailable exec = %d, want existing terminal only", got)
		}
		if _, err := existing.Screen(t.Context(), ReadOptions{View: "tail"}); err != nil {
			t.Fatalf("existing Screen() error = %v", err)
		}
	})

	t.Run("Should archive only the selected profile and emit one close per terminal [UT-111]", func(t *testing.T) {
		t.Parallel()
		bus := NewNotifier(nil)
		var mu sync.Mutex
		closed := make([]Event, 0)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindClosed {
				mu.Lock()
				closed = append(closed, event)
				mu.Unlock()
			}
		})
		manager, _, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus))
		first := openTestTerminal(t, manager, "workspace-a", "profile-a")
		second := openTestTerminal(t, manager, "workspace-b", "profile-a")
		other := openTestTerminal(t, manager, "workspace-a", "profile-b")
		if err := manager.ArchiveProfile(t.Context(), "profile-a"); err != nil {
			t.Fatalf("ArchiveProfile() error = %v", err)
		}
		for _, handle := range []Handle{first, second} {
			if _, err := manager.Handle(
				t.Context(),
				handle.Info().WS,
				"profile-a",
				handle.Info().ID,
			); !errors.Is(
				err,
				ErrExpired,
			) {
				t.Fatalf("archived Handle(%s) error = %v", handle.Info().ID, err)
			}
		}
		if _, err := manager.Handle(t.Context(), other.Info().WS, "profile-b", other.Info().ID); err != nil {
			t.Fatalf("other profile Handle() error = %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(closed) != 2 {
			t.Fatalf("profile-archived close events = %d, want 2", len(closed))
		}
		for _, event := range closed {
			if event.Reason != "profile_archived" || event.ProfileID != "profile-a" ||
				event.Actor.Kind != ActorKindSystem || event.Actor.ProfileID != "profile-a" {
				t.Fatalf("close event = %#v", event)
			}
		}
	})

	t.Run("Should archive only the selected workspace through the shared drain path", func(t *testing.T) {
		t.Parallel()
		bus := NewNotifier(nil)
		closed := make(chan Event, 2)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindClosed {
				closed <- event
			}
		})
		manager, _, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus))
		first := openTestTerminal(t, manager, "workspace-a", "profile-a")
		second := openTestTerminal(t, manager, "workspace-a", "profile-b")
		other := openTestTerminal(t, manager, "workspace-b", "profile-a")
		if err := manager.ArchiveWorkspace(t.Context(), "workspace-a"); err != nil {
			t.Fatalf("ArchiveWorkspace() error = %v", err)
		}
		for _, handle := range []Handle{first, second} {
			if _, err := manager.Handle(
				t.Context(),
				"workspace-a",
				handle.Info().ProfileID,
				handle.Info().ID,
			); !errors.Is(
				err,
				ErrExpired,
			) {
				t.Fatalf("archived Handle(%s) error = %v", handle.Info().ID, err)
			}
		}
		if _, err := manager.Handle(t.Context(), "workspace-b", "profile-a", other.Info().ID); err != nil {
			t.Fatalf("other workspace Handle() error = %v", err)
		}
		for range 2 {
			select {
			case event := <-closed:
				if event.Reason != "workspace_deleted" || event.WorkspaceID != "workspace-a" ||
					event.Actor.Kind != ActorKindSystem || event.Actor.ID != "workspace-lifecycle" {
					t.Fatalf("close event = %#v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("workspace archive emitted too few close events")
			}
		}
	})

	t.Run(
		"Should contain observer panics register before output and drain every process [IT-017][IT-030]",
		func(t *testing.T) {
			t.Parallel()
			bus := NewNotifier(nil)
			bus.Observe(func(context.Context, Event) { panic("observer bug") })
			observerStarted := make(chan struct{}, 1)
			releaseObserver := make(chan struct{})
			releaseBlockedObserver := sync.OnceFunc(func() { close(releaseObserver) })
			t.Cleanup(releaseBlockedObserver)
			var later atomic.Int32
			bus.Observe(func(_ context.Context, event Event) {
				if event.Kind == EventKindClosed {
					select {
					case observerStarted <- struct{}{}:
					default:
					}
					<-releaseObserver
					later.Add(1)
				}
			})
			var registered atomic.Bool
			var starterRef *fakePTY
			manager, starter, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus), withProcessRegister(
				func(_ context.Context, config toolruntime.RegisterConfig) (processCheckpoint, error) {
					proc := starterRef.latest()
					if proc == nil || proc.reads.Load() != 0 {
						return nil, errors.New("process output flowed before registration")
					}
					if config.PID == 0 || config.ProcessGroupID == 0 ||
						config.Source != toolruntime.ProcessSourceTerminal {
						return nil, fmt.Errorf("invalid process registration: %#v", config)
					}
					registered.Store(true)
					return &fakeCheckpoint{}, nil
				},
			))
			starterRef = starter
			openTestTerminal(t, manager, "workspace-a", "profile-a")
			openTestTerminal(t, manager, "workspace-a", "profile-a")
			openTestTerminal(t, manager, "workspace-a", "profile-a")
			if !registered.Load() {
				t.Fatal("terminal process was not registered")
			}
			shutdownDone := make(chan error, 1)
			go func() { shutdownDone <- manager.Shutdown(t.Context()) }()
			select {
			case <-observerStarted:
			case <-time.After(time.Second):
				t.Fatal("shutdown did not reach the blocking observer")
			}
			startErr := manager.Start(t.Context())
			if !errors.Is(startErr, ErrShuttingDown) || terminalErrorCode(startErr) != "" {
				t.Fatalf("Start(during shutdown) error = %v, want untyped ErrShuttingDown", startErr)
			}
			shortCtx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
			defer cancel()
			if err := manager.Shutdown(shortCtx); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Shutdown(short) error = %v, want deadline exceeded while drain continues", err)
			}
			releaseBlockedObserver()
			if err := <-shutdownDone; err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
			items, err := manager.List(t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"})
			if err != nil || len(items) != 0 || later.Load() != 3 {
				t.Fatalf("after shutdown items=%d laterObservers=%d error=%v", len(items), later.Load(), err)
			}
		},
	)
}

func TestManagerHotSettings(t *testing.T) {
	t.Run("Should apply a lowered workspace cap without reopening the manager [IT-033]", func(t *testing.T) {
		t.Parallel()
		initial := DefaultSettings()
		initial.MaxPerWorkspace = 2
		var active atomic.Pointer[Settings]
		active.Store(&initial)
		manager, _, _ := newTestManager(
			t,
			initial,
			WithSettingsProvider(func(context.Context, string, string) (Settings, error) {
				return *active.Load(), nil
			}),
		)
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		lowered := initial
		lowered.MaxPerWorkspace = 1
		active.Store(&lowered)
		_, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			Capabilities: Capabilities{Interactive: true},
		})
		if !errors.Is(err, ErrLimitReached) {
			t.Fatalf("Open(after hot cap) error = %v, want limit reached [IT-033]", err)
		}
	})
}

func TestManagerRecordingLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should list only active recordings in the requested workspace and profile", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings(), WithJournal(&fakeRecordingJournal{}))
		profileA := openTestTerminal(t, manager, "workspace-a", "profile-a")
		profileB := openTestTerminal(t, manager, "workspace-a", "profile-b")
		workspaceB := openTestTerminal(t, manager, "workspace-b", "profile-a")
		actors := []Actor{
			{Kind: ActorKindHuman, ID: "operator-a", ProfileID: "profile-a"},
			{Kind: ActorKindHuman, ID: "operator-b", ProfileID: "profile-b"},
			{Kind: ActorKindHuman, ID: "operator-c", ProfileID: "profile-a"},
		}
		for index, handle := range []Handle{profileA, profileB, workspaceB} {
			if _, err := handle.StartRecording(t.Context(), actors[index]); err != nil {
				t.Fatalf("StartRecording(%d) error = %v", index, err)
			}
		}

		active, err := manager.ActiveRecordings(
			t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"},
		)
		if err != nil {
			t.Fatalf("ActiveRecordings() error = %v", err)
		}
		if len(active) != 1 || active[0].TerminalID != profileA.Info().ID || active[0].ProfileID != "profile-a" {
			t.Fatalf("active recordings = %#v, want only workspace-a/profile-a", active)
		}

		if _, err := profileA.StopRecording(t.Context(), actors[0]); err != nil {
			t.Fatalf("StopRecording() error = %v", err)
		}
		active, err = manager.ActiveRecordings(
			t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"},
		)
		if err != nil {
			t.Fatalf("ActiveRecordings(after stop) error = %v", err)
		}
		if len(active) != 0 {
			t.Fatalf("active recordings after stop = %#v, want none", active)
		}
	})

	t.Run("Should wait for every accepted stop persistence before finalization", func(t *testing.T) {
		t.Parallel()

		called := make(chan struct{})
		releasePersistence := make(chan struct{})
		release := sync.OnceFunc(func() { close(releasePersistence) })
		t.Cleanup(release)
		journal := &fakeRecordingJournal{called: called, release: releasePersistence}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		if _, err := handle.StartRecording(t.Context(), actor); err != nil {
			t.Fatalf("StartRecording() error = %v", err)
		}
		stopDone := make(chan error, 1)
		go func() {
			_, err := handle.StopRecording(t.Context(), actor)
			stopDone <- err
		}()
		select {
		case <-called:
		case <-time.After(time.Second):
			t.Fatal("StopRecording() did not enter persistence")
		}
		code := 0
		starter.latest().complete(terminalExit("exited", &code, nil))
		item := handle.(*session)
		select {
		case <-item.done:
			t.Fatal("terminal finalized before accepted recording persistence completed")
		default:
		}
		release()
		if err := <-stopDone; err != nil {
			t.Fatalf("StopRecording() error = %v", err)
		}
		select {
		case <-item.done:
		case <-time.After(time.Second):
			t.Fatal("terminal did not finalize after recording persistence completed")
		}
	})

	t.Run("Should persist asciicast output and enforce start-stop state [IT-014][IT-031]", func(t *testing.T) {
		t.Parallel()
		journal := &fakeRecordingJournal{}
		bus := NewNotifier(nil)
		events := make(chan Event, 4)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindRecordingStarted || event.Kind == EventKindRecordingStopped {
				events <- event
			}
		})
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal), WithNotifier(bus))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		started, err := handle.StartRecording(t.Context(), actor)
		if err != nil || started.ID == "" {
			t.Fatalf("StartRecording() = %#v error=%v", started, err)
		}
		if _, err := handle.StartRecording(
			t.Context(),
			actor,
		); terminalErrorCode(
			err,
		) != "recording_already_started" {
			t.Fatalf("second StartRecording() error = %v", err)
		}
		output := []byte("safe output\x1b]52;c;forbidden-clipboard\x1b\\done\n")
		if err := starter.latest().emit(output); err != nil {
			t.Fatalf("emit output error = %v", err)
		}
		waitForTerminalTail(t, handle, "filtered output did not reach the terminal tail", func(tail *ReadResult) bool {
			return strings.Contains(tail.Content, "done")
		})
		stopped, err := handle.StopRecording(t.Context(), actor)
		if err != nil || stopped.ID != started.ID || stopped.Digest == "" || stopped.Bytes == 0 {
			t.Fatalf("StopRecording() = %#v error=%v", stopped, err)
		}
		if _, err := handle.StopRecording(
			t.Context(),
			actor,
		); terminalErrorCode(
			err,
		) != "recording_not_active" {
			t.Fatalf("idle StopRecording() error = %v", err)
		}
		persisted, cast := journal.snapshot()
		if persisted.ID != started.ID || !bytes.Contains(cast, []byte(`"version":2`)) ||
			!bytes.Contains(cast, []byte("safe output")) || bytes.Contains(cast, []byte("forbidden-clipboard")) {
			t.Fatalf("persisted recording = %#v contents=%q", persisted, cast)
		}
		first := receiveRecordingEvent(t, events)
		second := receiveRecordingEvent(t, events)
		if first.Kind != EventKindRecordingStarted || second.Kind != EventKindRecordingStopped ||
			first.Detail.RecordingID != started.ID || second.Detail.Digest != stopped.Digest {
			t.Fatalf("recording events = %#v then %#v", first, second)
		}
	})

	t.Run("Should stop at one MiB while blocked storage never stalls terminal bytes [UT-101]", func(t *testing.T) {
		t.Parallel()
		called := make(chan struct{})
		release := make(chan struct{})
		releaseStorage := sync.OnceFunc(func() { close(release) })
		t.Cleanup(releaseStorage)
		journal := &fakeRecordingJournal{called: called, release: release}
		bus := NewNotifier(nil)
		stoppedEvents := make(chan Event, 1)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindRecordingStopped {
				stoppedEvents <- event
			}
		})
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal), WithNotifier(bus))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		if _, err := handle.StartRecording(t.Context(), actor); err != nil {
			t.Fatalf("StartRecording() error = %v", err)
		}
		payload := bytes.Repeat([]byte("x"), recorderBufferLimit+32*1024)
		emitDone := make(chan error, 1)
		go func() { emitDone <- starter.latest().emit(payload) }()
		select {
		case err := <-emitDone:
			if err != nil {
				t.Fatalf("emit flood error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("terminal byte delivery stalled behind recorder storage")
		}
		select {
		case <-called:
		case <-time.After(time.Second):
			t.Fatal("truncated recording did not enter persistence")
		}
		select {
		case event := <-stoppedEvents:
			t.Fatalf("recording stop event preceded durable artifact: %#v", event)
		default:
		}
		waitForTerminalTail(
			t,
			handle,
			"terminal output did not drain during blocked persistence",
			func(tail *ReadResult) bool {
				return tail.Seq == uint64(len(payload))
			},
		)
		releaseStorage()
		event := receiveRecordingEvent(t, stoppedEvents)
		if event.Reason != "storage_stall" || !event.Detail.Truncated ||
			event.Detail.Digest == "" || event.Detail.Bytes == 0 {
			t.Fatalf("recording stop event = %#v, want retained partial artifact metadata", event)
		}
		deadline := time.NewTimer(time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			_, cast := journal.snapshot()
			if len(cast) > 0 {
				if len(cast) > recorderBufferLimit {
					t.Fatalf("recorder buffer bytes = %d, want <= %d", len(cast), recorderBufferLimit)
				}
				break
			}
			select {
			case <-deadline.C:
				t.Fatal("truncated recording did not finish persistence")
			case <-ticker.C:
			}
		}
	})

	t.Run("Should retain a storage failure for retry and emit one enriched stop event", func(t *testing.T) {
		t.Parallel()
		persistErr := errors.New("recording store failed")
		journal := &fakeRecordingJournal{recordingErr: persistErr}
		bus := NewNotifier(nil)
		stoppedEvents := make(chan Event, 2)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindRecordingStopped {
				stoppedEvents <- event
			}
		})
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal), WithNotifier(bus))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		if _, err := handle.StartRecording(t.Context(), actor); err != nil {
			t.Fatalf("StartRecording() error = %v", err)
		}
		if err := starter.latest().emit([]byte("retained output")); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		if _, err := handle.StopRecording(t.Context(), actor); !errors.Is(err, persistErr) {
			t.Fatalf("StopRecording(failed store) error = %v, want %v", err, persistErr)
		}
		event := receiveRecordingEvent(t, stoppedEvents)
		if event.Reason != "storage_error" || event.Detail.Digest == "" || event.Detail.Bytes == 0 {
			t.Fatalf("storage failure event = %#v, want retained digest and bytes", event)
		}
		journal.mu.Lock()
		journal.recordingErr = nil
		journal.mu.Unlock()
		retried, err := handle.StopRecording(t.Context(), actor)
		if err != nil || retried.Digest == "" || retried.Bytes == 0 {
			t.Fatalf("StopRecording(retry) = %#v error = %v", retried, err)
		}
		select {
		case duplicate := <-stoppedEvents:
			t.Fatalf("recording emitted a second stop event after retry: %#v", duplicate)
		default:
		}
	})

	t.Run("Should auto-record from open when configured [IT-031]", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.Recording = true
		journal := &fakeRecordingJournal{}
		manager, _, _ := newTestManager(t, settings, WithJournal(journal))
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		if _, err := handle.StartRecording(
			t.Context(),
			actor,
		); terminalErrorCode(
			err,
		) != "recording_already_started" {
			t.Fatalf("StartRecording(auto-active) error = %v", err)
		}
		if _, err := handle.StopRecording(t.Context(), actor); err != nil {
			t.Fatalf("StopRecording(auto) error = %v", err)
		}
	})

	t.Run("Should roll back open when automatic recording identifier creation fails [IT-031]", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.Recording = true
		journal := &fakeRecordingJournal{recordingIDHook: func(context.Context, string) (string, error) {
			return "", io.EOF
		}}
		manager, starter, _ := newTestManager(
			t, settings, WithEntropy(bytes.NewReader(make([]byte, 22))), WithJournal(journal),
		)

		_, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh",
			Actor:        Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
			Capabilities: Capabilities{Interactive: true},
		})
		if !errors.Is(err, io.EOF) {
			t.Fatalf("Open(auto-record with exhausted entropy) error = %v, want io.EOF", err)
		}
		if code := terminalErrorCode(err); code != "" {
			t.Fatalf("Open(auto-record with exhausted entropy) terminal code = %q, want none", code)
		}
		items, listErr := manager.List(t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"})
		if listErr != nil || len(items) != 0 {
			t.Fatalf("List(after failed auto-record) = %#v, error=%v", items, listErr)
		}
		proc := starter.latest()
		if proc == nil {
			t.Fatal("Open() did not start a process")
		}
		select {
		case <-proc.done:
		default:
			t.Fatal("failed automatic recording left the process running")
		}
	})
}

func receiveRecordingEvent(t *testing.T, events <-chan Event) Event {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("recording event was not emitted")
		return Event{}
	}
}

func waitForTerminalTail(t *testing.T, handle Handle, failure string, ready func(*ReadResult) bool) *ReadResult {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		tail, err := handle.Screen(t.Context(), ReadOptions{View: "tail"})
		if err != nil {
			t.Fatalf("Screen(tail) error = %v", err)
		}
		if ready(tail) {
			return tail
		}
		select {
		case <-deadline.C:
			t.Fatal(failure)
			return nil
		case <-ticker.C:
		}
	}
}

func terminalErrorCode(err error) string {
	if terminalErr, ok := errors.AsType[*Error](err); ok {
		return string(terminalErr.Code)
	}
	return ""
}

func resolvedTestWorkspace(root string) workspacepkg.ResolvedWorkspace {
	return workspacepkg.ResolvedWorkspace{
		ID: "workspace-a", RootDir: root, WorkspaceID: "workspace-a",
	}
}

func waitDone(t *testing.T, manager *Service, workspaceID, profileID string, id ID) {
	t.Helper()
	item, err := manager.lookup(terminalKey{workspaceID: workspaceID, profileID: profileID, id: id})
	if err != nil {
		t.Fatalf("lookup() error = %v", err)
	}
	select {
	case <-item.done:
	case <-time.After(time.Second):
		t.Fatal("terminal did not finalize")
	}
}

func terminalExit(cause string, code *int, signal *string) terminalpty.Exit {
	return terminalpty.Exit{Cause: cause, Code: code, Signal: signal}
}

func TestManagerExecShapesAndOutputContract(t *testing.T) {
	t.Parallel()
	actor := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}

	for _, visible := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should retain the worktree lease across exec yield visible=%t", visible),
			func(t *testing.T) {
				t.Parallel()
				checkout := t.TempDir()
				child := filepath.Join(checkout, "child")
				if err := os.Mkdir(child, 0o700); err != nil {
					t.Fatal(err)
				}
				var leases atomic.Int32
				manager, starter, _ := newTestManager(t, DefaultSettings(), WithWorktreeRootResolver(
					func(_ context.Context, ws, profile, ref string) (string, func(), error) {
						if ws != "workspace-a" || profile != "profile-a" || ref != "wt-ready" {
							return "", nil, worktreeNotFoundError(ref)
						}
						leases.Add(1)
						return checkout, func() { leases.Add(-1) }, nil
					},
				))
				result, err := manager.Exec(t.Context(), ExecRequest{
					WS: "workspace-a", Worktree: "wt-ready", Cwd: "child", Command: "pwd",
					Actor: Actor{
						Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a",
						SessionID: "session-a", RunID: "run-a", Generation: 1,
					},
					Approval: "allowlisted", Visible: visible, YieldMs: 250,
				})
				if err != nil {
					t.Fatal(err)
				}
				if !result.StillRunning || result.TerminalID == nil {
					t.Fatalf("Exec() = %#v, want running terminal", result)
				}
				proc := receiveStartedProc(t, starter)
				want, err := filepath.EvalSymlinks(child)
				if err != nil {
					t.Fatal(err)
				}
				if proc.spec.Cwd != want || leases.Load() != 1 {
					t.Fatalf("cwd=%q leases=%d, want %q and 1", proc.spec.Cwd, leases.Load(), want)
				}
				proc.complete(terminalExit("exited", new(0), nil))
				handle, err := manager.Handle(t.Context(), "workspace-a", "profile-a", *result.TerminalID)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := handle.Wait(t.Context(), WaitCondition{Until: "exit", TimeoutMs: 2000}); err != nil {
					t.Fatal(err)
				}
				if leases.Load() != 0 {
					t.Fatalf("leases after exit=%d, want 0", leases.Load())
				}
			},
		)
	}

	t.Run("Should reject unauthorized worktrees and cwd escapes before exec spawn", func(t *testing.T) {
		t.Parallel()
		checkout, bound := t.TempDir(), t.TempDir()
		var leases atomic.Int32
		manager, starter, root := newTestManager(t, DefaultSettings(),
			WithExecutionRootResolver(func(_ context.Context, _ string, actor Actor) (string, error) {
				if actor.SessionID == "bound" {
					return bound, nil
				}
				return "", nil
			}),
			WithWorktreeRootResolver(func(_ context.Context, ws, profile, ref string) (string, func(), error) {
				if ref == "wt-pending" {
					return "", nil, &Error{Code: ErrorCodeWorktreeNotReady, Err: ErrWorktreeNotReady}
				}
				if ws != "workspace-a" || profile != "profile-a" || ref != "wt-ready" {
					return "", nil, worktreeNotFoundError(ref)
				}
				leases.Add(1)
				return checkout, func() { leases.Add(-1) }, nil
			}),
		)
		for _, tc := range []struct {
			name, ref, cwd, profile, session string
			want                             error
		}{
			{"Should reject cwd outside checkout", "wt-ready", root, "profile-a", "unbound", ErrInvalidCwd},
			{"Should reject foreign profile", "wt-ready", "", "profile-b", "unbound", ErrWorktreeNotFound},
			{"Should reject unknown worktree", "wt-unknown", "", "profile-a", "unbound", ErrWorktreeNotFound},
			{"Should reject cwd outside workspace", "", checkout, "profile-a", "unbound", ErrInvalidCwd},
			{"Should reject bound session worktree", "wt-ready", "", "profile-a", "bound", ErrInvalidCwd},
			{"Should reject pending worktree", "wt-pending", "", "profile-a", "unbound", ErrWorktreeNotReady},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := manager.Exec(t.Context(), ExecRequest{
					WS: "workspace-a", Worktree: tc.ref, Cwd: tc.cwd, Command: "pwd", Approval: "allowlisted",
					Actor: Actor{
						Kind: ActorKindAgent, ID: "agent", ProfileID: tc.profile,
						SessionID: tc.session, RunID: "run-a", Generation: 1,
					},
				})
				if !errors.Is(err, tc.want) {
					t.Fatalf("Exec(%+v) error=%v, want %v", tc, err, tc.want)
				}
				if errors.Is(err, ErrInvalidCwd) && tc.session != "bound" &&
					!strings.Contains(err.Error(), "worktree option") {
					t.Fatalf("missing alternative in error: %v", err)
				}
				if starter.starts.Load() != 0 || leases.Load() != 0 {
					t.Fatalf("starts=%d leases=%d after refusal", starter.starts.Load(), leases.Load())
				}
			})
		}
	})

	for _, stage := range []string{"registration", "visible publication"} {
		t.Run("Should retain the worktree lease until exec rollback exits after failed "+stage, func(t *testing.T) {
			t.Parallel()
			checkout := t.TempDir()
			var releases atomic.Int32
			released := make(chan struct{}, 1)
			failure := errors.New("registration refused")
			var manager *Service
			var starter *fakePTY
			manager, starter, _ = newTestManager(t, DefaultSettings(),
				WithWorktreeRootResolver(func(context.Context, string, string, string) (string, func(), error) {
					return checkout, func() {
						releases.Add(1)
						released <- struct{}{}
					}, nil
				}),
				withProcessRegister(
					func(ctx context.Context, _ toolruntime.RegisterConfig) (processCheckpoint, error) {
						starter.latest().failKill(errors.New("kill refused"))
						if stage == "registration" {
							return nil, failure
						}
						return nil, manager.sealWorkspace(ctx, "workspace-a")
					},
				),
			)
			if stage == "visible publication" {
				failure = ErrServiceUnavailable
			}
			_, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Worktree: "wt-ready", Command: "exec-test", Actor: actor,
				Visible: stage == "visible publication",
			})
			if !errors.Is(err, failure) {
				t.Fatalf("Exec() error=%v, want %v", err, failure)
			}
			proc := receiveStartedProc(t, starter)
			if releases.Load() != 0 {
				t.Fatal("lease released while the process survived rollback")
			}
			proc.complete(terminalExit("exited", new(0), nil))
			select {
			case <-released:
			case <-time.After(2 * time.Second):
				t.Fatal("lease retained after process exit")
			}
			if releases.Load() != 1 {
				t.Fatalf("lease releases=%d, want 1", releases.Load())
			}
		})
	}

	t.Run("Should bind declared environment and retain redaction through command completion", func(t *testing.T) {
		t.Parallel()
		released := make(chan struct{})
		journal := &fakeRecordingJournal{}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal), WithEnvironmentProvider(
			func(_ context.Context, workspaceID string, owner Actor) (LaunchEnvironment, error) {
				if workspaceID != "workspace-a" || owner != actor {
					t.Error("environment resolved outside the terminal owner scope")
				}
				cleanup := redact.RegisterRequiredSecret("declared-token")
				return LaunchEnvironment{
					Values:  map[string]string{"GH_TOKEN": "declared-token", "SSH_AUTH_SOCK": "/tmp/test.sock"},
					Unset:   []string{"GH_TOKEN", "SSH_AUTH_SOCK", "OPTIONAL_TOKEN"},
					Release: func() { cleanup(); close(released) },
				}, nil
			},
		))
		finished := make(chan error, 1)
		go func() {
			result, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "printf", Actor: actor,
				Env: map[string]string{
					"OPTIONAL_TOKEN": "stale", "optional_token": "distinct-unix-name",
					"GH_TOKEN": "stale", "KEEP": "yes",
				},
			})
			if err == nil &&
				(strings.Contains(result.Output, "declared-token") || !strings.Contains(result.Output, "visible")) {
				t.Error("exec output did not protect declared secret and preserve ordinary output")
			}
			finished <- err
		}()
		proc := receiveStartedProc(t, starter)
		if proc.spec.Env["GH_TOKEN"] != "declared-token" || proc.spec.Env["SSH_AUTH_SOCK"] != "/tmp/test.sock" ||
			proc.spec.Env["KEEP"] != "yes" {
			t.Fatal("terminal did not apply declarations over caller environment")
		}
		if _, exists := proc.spec.Env["OPTIONAL_TOKEN"]; exists {
			t.Fatal("optional target retained stale value")
		}
		if _, exists := proc.spec.Env["optional_token"]; exists != (runtime.GOOS != "windows") {
			t.Fatal("declaration removal did not follow platform environment-name semantics")
		}
		select {
		case <-released:
			t.Fatal("redaction released while process active")
		default:
		}
		if err := proc.emit([]byte("visible declared-token")); err != nil {
			t.Fatal(err)
		}
		code := 0
		proc.complete(terminalExit("exited", &code, nil))
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
		journal.mu.Lock()
		if len(journal.rows) != 1 ||
			strings.Contains(RenderOutputSegments(journal.rows[0].OutputTail), "declared-token") ||
			!strings.Contains(RenderOutputSegments(journal.rows[0].OutputTail), "visible") {
			t.Error("journal output leaked secret or dropped ordinary output")
		}
		journal.mu.Unlock()
		select {
		case <-released:
		case <-time.After(time.Second):
			t.Fatal("redaction lifetime leaked after command completion")
		}
	})

	t.Run("Should reject missing declared environment before spawning a terminal process", func(t *testing.T) {
		t.Parallel()
		missing := errors.New("required reference unavailable")
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithEnvironmentProvider(
			func(context.Context, string, Actor) (LaunchEnvironment, error) { return LaunchEnvironment{}, missing },
		))
		_, err := manager.Exec(t.Context(), ExecRequest{WS: "workspace-a", Command: "printf", Actor: actor})
		if !errors.Is(err, missing) || starter.starts.Load() != 0 {
			t.Fatalf("Exec error=%v starts=%d, want refusal before spawn", err, starter.starts.Load())
		}
	})

	t.Run(
		"Should refuse agent exec without caller-supplied approval before spawn [UT-068][IT-008]",
		func(t *testing.T) {
			t.Parallel()
			manager, starter, _ := newTestManager(t, DefaultSettings())
			_, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "printf",
				Actor: Actor{
					Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a",
					SessionID: "session-a", RunID: "run-a", Generation: 1,
				},
			})
			if !errors.Is(err, ErrApprovalRequired) {
				t.Fatalf("Exec(agent without approval) error = %v, want ErrApprovalRequired", err)
			}
			if starter.starts.Load() != 0 {
				t.Fatalf("process starts = %d, want 0", starter.starts.Load())
			}
		},
	)

	t.Run("Should return a catalog ID for a short remote pipe and keep the command policy", func(t *testing.T) {
		t.Parallel()
		journal := &fakeRecordingJournal{}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		remote := testRemoteActor()
		request := ExecRequest{
			WS:       "workspace-a",
			Actor:    remote,
			Command:  "rm",
			Args:     []string{"-rf", "/"},
			Approval: ApprovalOnSource,
		}
		if _, err := manager.Exec(
			t.Context(),
			request,
		); !errors.Is(err, ErrPolicyDenied) ||
			starter.starts.Load() != 0 {
			t.Fatalf("remote command denial = %v", err)
		}
		request.Command, request.Args = "pwd", nil
		request.Env = map[string]string{"COMPOZY_SESSION_ID": "fake"}
		done := make(chan error, 1)
		var result *ExecResult
		go func() {
			var err error
			result, err = manager.Exec(t.Context(), request)
			done <- err
		}()
		proc := receiveStartedProc(t, starter)
		if proc.spec.Env["COMPOZY_SESSION_ID"] != "" || proc.spec.Env["COMPOZY_AGENT"] != remote.ID {
			t.Error("incorrect remote process identity")
		}
		if err := proc.emit([]byte("result")); err != nil {
			t.Fatal(err)
		}
		proc.complete(terminalExit("exited", new(7), nil))
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if result.TerminalID == nil || result.ExitCode == nil || *result.ExitCode != 7 || result.Output != "result" {
			t.Fatalf("remote result = %+v", result)
		}
		info, err := manager.Get(t.Context(), request.WS, remote.ProfileID, *result.TerminalID)
		if err != nil || info.Mode != ModePipe || !info.Owner.BelongsTo(remote) {
			t.Fatalf("remote pipe = %+v, %v", info, err)
		}
		journal.mu.Lock()
		defer journal.mu.Unlock()
		if len(journal.rows) != 1 || journal.rows[0].Approval != ApprovalOnSource {
			t.Fatalf("remote approval = %+v", journal.rows)
		}
	})
	t.Run("Should require local approval despite a source label", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		_, err := manager.Exec(t.Context(), ExecRequest{
			WS: "workspace-a", Actor: testAgentActor(), Command: "pwd", Approval: ApprovalOnSource,
		})
		if !errors.Is(err, ErrApprovalRequired) || starter.starts.Load() != 0 {
			t.Fatalf("local approval = %v, starts = %d", err, starter.starts.Load())
		}
	})
	t.Run("Should preserve an irreversible policy denial instead of requesting approval", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		_, err := manager.Exec(t.Context(), ExecRequest{
			WS: "workspace-a", Command: "rm", Args: []string{"-rf", "/"},
			Actor: Actor{
				Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a",
				SessionID: "session-a", RunID: "run-a", Generation: 1,
			},
		})
		if _, ok := errors.AsType[*Error](
			err,
		); !errors.Is(err, ErrPolicyDenied) ||
			errors.Is(err, ErrApprovalRequired) ||
			ok {
			t.Fatalf("Exec(blocked irreversible) error = %v, want untyped policy denial", err)
		}
		if starter.starts.Load() != 0 {
			t.Fatalf("process starts = %d, want 0", starter.starts.Load())
		}
	})

	t.Run("Should publish the collision-resolved command identity before starting exec", func(t *testing.T) {
		t.Parallel()
		const resolvedID = "cmd-08090a0b0c0d0e0f"
		reservationEntered := make(chan struct{})
		releaseReservation := make(chan struct{})
		journal := &fakeRecordingJournal{commandIDHook: func(_ context.Context, workspaceID string) (string, error) {
			if workspaceID != "workspace-a" {
				t.Fatalf("ReserveCommandID() workspace = %q, want workspace-a", workspaceID)
			}
			close(reservationEntered)
			<-releaseReservation
			return resolvedID, nil
		}}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		type execCompletion struct {
			result *ExecResult
			err    error
		}
		completed := make(chan execCompletion, 1)
		go func() {
			result, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "printf", Args: []string{"ok"}, YieldMs: 1000, Actor: actor,
			})
			completed <- execCompletion{result: result, err: err}
		}()
		<-reservationEntered
		if starter.starts.Load() != 0 {
			t.Fatalf("process starts before identity reservation = %d, want 0", starter.starts.Load())
		}
		close(releaseReservation)
		proc := receiveStartedProc(t, starter)
		code := 0
		proc.complete(terminalExit("exited", &code, nil))
		completion := <-completed
		if completion.err != nil || completion.result == nil || completion.result.CommandID != resolvedID {
			t.Fatalf("Exec() = %#v error = %v, want command %q", completion.result, completion.err, resolvedID)
		}
		journal.mu.Lock()
		defer journal.mu.Unlock()
		if len(journal.rows) != 1 || journal.rows[0].ID != resolvedID {
			t.Fatalf("journal rows = %#v, want collision-resolved identity", journal.rows)
		}
	})

	t.Run("Should report failed background cleanup on each later wait and close", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		result, err := manager.Exec(t.Context(), ExecRequest{
			WS: "workspace-a", Command: "server", YieldMs: 250, Actor: actor,
		})
		if err != nil || result == nil || result.TerminalID == nil || !result.StillRunning {
			t.Fatalf("Exec() = %+v, error = %v", result, err)
		}
		handle, err := manager.Handle(t.Context(), "workspace-a", "profile-a", *result.TerminalID)
		if err != nil {
			t.Fatal(err)
		}
		proc := receiveStartedProc(t, starter)
		exit := terminalExit("exited", new(0), nil)
		exit.BackgroundCleanupFailed = true
		proc.completeWithError(exit, errors.New("process group survived"))
		for range 2 {
			wait, err := handle.Wait(t.Context(), WaitCondition{Until: "exit"})
			if err != nil || wait == nil || wait.Reason != "exit" || wait.ExitCode == nil || *wait.ExitCode != 0 ||
				!wait.BackgroundCleanupFailed || wait.BackgroundProcessesStopped {
				t.Fatalf("Wait() = %+v, error = %v", wait, err)
			}
		}
		closed, err := handle.(*session).close(t.Context(), SignalHUP, closeReasonOperator, actor)
		if err != nil || closed == nil || !closed.BackgroundCleanupFailed || closed.BackgroundProcessesStopped ||
			closed.Code == nil || *closed.Code != 0 {
			t.Fatalf("close() = %+v, error = %v", closed, err)
		}
	})

	for _, tc := range []struct {
		name       string
		cleanupErr error
	}{
		{"Should return a completed plain command without a terminal object [IT-027]", nil},
		{"Should report failed cleanup separately from the code of a completed command", errors.New("group survived")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			journal := &fakeRecordingJournal{}
			manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
			type execCompletion struct {
				result *ExecResult
				err    error
			}
			completed := make(chan execCompletion, 1)
			go func() {
				result, err := manager.Exec(t.Context(), ExecRequest{
					WS: "workspace-a", Command: "printf", Args: []string{"ok"}, YieldMs: 1000,
					Output: OutputShape{MaxBytes: 64, Strategy: "head_tail"}, Actor: actor,
				})
				completed <- execCompletion{result: result, err: err}
			}()
			proc := receiveStartedProc(t, starter)
			if err := proc.emit([]byte("plain output")); err != nil {
				t.Fatalf("emit() error = %v", err)
			}
			code := 0
			exit := terminalExit("exited", &code, nil)
			exit.BackgroundProcessesStopped = tc.cleanupErr == nil
			exit.BackgroundCleanupFailed = tc.cleanupErr != nil
			proc.completeWithError(exit, tc.cleanupErr)
			completion := <-completed
			if completion.err != nil || completion.result == nil ||
				completion.result.BackgroundProcessesStopped != exit.BackgroundProcessesStopped ||
				completion.result.BackgroundCleanupFailed != exit.BackgroundCleanupFailed ||
				completion.result.ExitCode == nil || *completion.result.ExitCode != code ||
				completion.result.TerminalID != nil ||
				completion.result.Output != "plain output" ||
				len(completion.result.CommandID) != 20 ||
				!completion.result.Untrusted ||
				completion.result.StillRunning {
				t.Fatalf("Exec(plain) = %#v error=%v", completion.result, completion.err)
			}
			journal.mu.Lock()
			defer journal.mu.Unlock()
			if len(journal.rows) != 1 || journal.rows[0].TerminalID != nil || journal.rows[0].DetectedBy != "exact" {
				t.Fatalf("plain journal rows = %#v", journal.rows)
			}
		})
	}

	t.Run("Should finish spill persistence with a bounded context after caller cancellation", func(t *testing.T) {
		t.Parallel()
		artifactCtx := make(chan cleanupContextObservation, 1)
		parentCtx, cancelParent := context.WithCancel(context.WithValue(
			t.Context(), cleanupContextKey{}, "exec-spill",
		))
		journal := &fakeRecordingJournal{
			artifactHook: cancelParent,
			artifactCtx:  artifactCtx,
			artifactRef:  SpillRef{ArtifactID: "art-spill", Path: "/retained/spill"},
		}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		type execCompletion struct {
			result *ExecResult
			err    error
		}
		completed := make(chan execCompletion, 1)
		go func() {
			result, err := manager.Exec(parentCtx, ExecRequest{
				WS: "workspace-a", Command: "printf", YieldMs: 1000,
				Output: OutputShape{MaxBytes: 16, Strategy: "head_tail"}, Actor: actor,
			})
			completed <- execCompletion{result: result, err: err}
		}()
		proc := receiveStartedProc(t, starter)
		if err := proc.emit(bytes.Repeat([]byte("output"), 16)); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		code := 0
		proc.complete(terminalExit("exited", &code, nil))
		completion := <-completed
		if completion.err != nil || completion.result == nil || completion.result.Spill == nil ||
			completion.result.Spill.ArtifactID != "art-spill" {
			t.Fatalf("Exec(spill after cancellation) = %#v error=%v", completion.result, completion.err)
		}
		observation := <-artifactCtx
		if observation.err != nil || !observation.hasDeadline || observation.value != "exec-spill" {
			t.Fatalf("spill context = %#v, want active bounded context with values", observation)
		}
	})

	t.Run("Should propagate a real final spill persistence failure", func(t *testing.T) {
		t.Parallel()
		persistErr := errors.New("artifact store failed")
		journal := &fakeRecordingJournal{artifactErr: persistErr}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		completed := make(chan error, 1)
		go func() {
			_, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "printf", YieldMs: 1000,
				Output: OutputShape{MaxBytes: 16, Strategy: "head_tail"}, Actor: actor,
			})
			completed <- err
		}()
		proc := receiveStartedProc(t, starter)
		if err := proc.emit(bytes.Repeat([]byte("output"), 16)); err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		code := 0
		proc.complete(terminalExit("exited", &code, nil))
		if err := <-completed; !errors.Is(err, persistErr) {
			t.Fatalf("Exec(spill persistence failure) error = %v, want %v", err, persistErr)
		}
	})

	t.Run(
		"Should expose a visible terminal from byte zero and close with actor attribution [IT-027][IT-034]",
		func(t *testing.T) {
			t.Parallel()
			bus := NewNotifier(nil)
			closed := make(chan Event, 1)
			bus.Observe(func(_ context.Context, event Event) {
				if event.Kind == EventKindClosed {
					closed <- event
				}
			})
			manager, starter, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus))
			resultCh := make(chan *ExecResult, 1)
			errCh := make(chan error, 1)
			go func() {
				result, err := manager.Exec(t.Context(), ExecRequest{
					WS: "workspace-a", Command: "interactive", YieldMs: 250, Visible: true,
					Actor: actor, Capabilities: Capabilities{Interactive: true},
				})
				resultCh <- result
				errCh <- err
			}()
			proc := receiveStartedProc(t, starter)
			if err := proc.emit([]byte("visible from byte zero")); err != nil {
				t.Fatalf("emit() error = %v", err)
			}
			result := <-resultCh
			if err := <-errCh; err != nil {
				t.Fatalf("Exec(visible) error = %v", err)
			}
			if !result.StillRunning || result.TerminalID == nil {
				t.Fatalf("Exec(visible) = %#v", result)
			}
			handle, err := manager.Handle(t.Context(), "workspace-a", "profile-a", *result.TerminalID)
			if err != nil || handle.Info().Mode != ModePTY {
				t.Fatalf("Handle(visible) = %#v error=%v", handle, err)
			}
			read := waitForTailContent(t, handle, "visible from byte zero")
			if read.Content != "visible from byte zero" || !read.Untrusted {
				t.Fatalf("visible tail = %#v", read)
			}
			if _, err := manager.Close(
				t.Context(),
				"workspace-a",
				*result.TerminalID,
				actor,
				SignalHUP,
			); err != nil {
				t.Fatalf("Close(visible) error = %v", err)
			}
			event := receiveTerminalEvent(t, closed)
			if !sameActor(event.Actor, actor) || event.Reason != "operator_close" {
				t.Fatalf("close event = %#v", event)
			}
		},
	)

	t.Run("Should persist the exact caller-owned approval label [IT-008]", func(t *testing.T) {
		t.Parallel()
		for _, approval := range []string{"approved_once", "approved_always", "allowlisted"} {
			t.Run(approval, func(t *testing.T) {
				journal := &fakeRecordingJournal{}
				manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
				resultCh := make(chan error, 1)
				go func() {
					_, err := manager.Exec(t.Context(), ExecRequest{
						WS: "workspace-a", Command: "printf", YieldMs: 1000, Approval: approval,
						Actor: Actor{
							Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a",
							SessionID: "session-a", RunID: "run-a", Generation: 1,
						},
					})
					resultCh <- err
				}()
				proc := receiveStartedProc(t, starter)
				code := 0
				proc.complete(terminalExit("exited", &code, nil))
				if err := <-resultCh; err != nil {
					t.Fatalf("Exec(%s) error = %v", approval, err)
				}
				journal.mu.Lock()
				defer journal.mu.Unlock()
				if len(journal.rows) != 1 || journal.rows[0].Approval != approval {
					t.Fatalf("journal approval rows = %#v, want %q", journal.rows, approval)
				}
			})
		}
	})

	t.Run("Should persist a visible exec before publishing its exit [IT-008]", func(t *testing.T) {
		t.Parallel()
		recordStarted := make(chan struct{})
		releaseRecord := make(chan struct{})
		journal := &fakeRecordingJournal{
			recordHook: func(ctx context.Context, _ Info, _ CommandRow) error {
				close(recordStarted)
				select {
				case <-releaseRecord:
					return nil
				case <-ctx.Done():
					return context.Cause(ctx)
				}
			},
		}
		bus := NewNotifier(nil)
		closed := make(chan Event, 1)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindClosed {
				closed <- event
			}
		})
		manager, starter, _ := newTestManager(
			t,
			DefaultSettings(),
			WithJournal(journal),
			WithNotifier(bus),
		)
		resultCh := make(chan *ExecResult, 1)
		errCh := make(chan error, 1)
		go func() {
			result, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "interactive", YieldMs: 250, Visible: true,
				Actor: actor, Capabilities: Capabilities{Interactive: true},
			})
			resultCh <- result
			errCh <- err
		}()
		proc := receiveStartedProc(t, starter)
		result := <-resultCh
		if err := <-errCh; err != nil {
			t.Fatalf("Exec(visible) error = %v", err)
		}
		if !result.StillRunning || result.TerminalID == nil {
			t.Fatalf("Exec(visible) = %#v", result)
		}
		code := 0
		proc.complete(terminalExit("exited", &code, nil))
		select {
		case <-recordStarted:
		case <-time.After(time.Second):
			t.Fatal("visible exec journal write did not start")
		}
		select {
		case event := <-closed:
			t.Fatalf("terminal exit published before journal persistence: %#v", event)
		default:
		}
		close(releaseRecord)
		event := receiveTerminalEvent(t, closed)
		if event.TerminalID != *result.TerminalID {
			t.Fatalf("closed terminal = %q, want %q", event.TerminalID, *result.TerminalID)
		}
		journal.mu.Lock()
		defer journal.mu.Unlock()
		if len(journal.rows) != 1 || journal.rows[0].TerminalID == nil ||
			*journal.rows[0].TerminalID != *result.TerminalID {
			t.Fatalf("journal rows at exit = %#v", journal.rows)
		}
	})

	t.Run("Should keep a running command when the terminal limit is full at yield [IT-027]", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxPerWorkspace = 1
		manager, starter, _ := newTestManager(t, settings)
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		receiveStartedProc(t, starter)
		result, err := manager.Exec(t.Context(), ExecRequest{
			WS: "workspace-a", Command: "server", YieldMs: 250, Actor: actor,
		})
		if err != nil || !result.StillRunning || result.TerminalID == nil {
			t.Fatalf("Exec(limit full) = %#v error=%v, want a running terminal", result, err)
		}
		proc := receiveStartedProc(t, starter)
		select {
		case <-proc.done:
			t.Fatal("the terminal limit stopped a running command")
		default:
		}
		items, err := manager.List(t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"})
		if err != nil || len(items) != 2 {
			t.Fatalf("List(above the limit) = %#v error=%v, want two terminals", items, err)
		}
		_, err = manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: actor, Capabilities: Capabilities{Interactive: true},
		})
		if !errors.Is(err, ErrLimitReached) {
			t.Fatalf("Open(above the limit) error = %v, want ErrLimitReached", err)
		}
	})

	t.Run("Should clean up a running command when its workspace closes before publication", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		errCh := make(chan error, 1)
		go func() {
			_, err := manager.Exec(t.Context(), ExecRequest{
				WS: "workspace-a", Command: "server", YieldMs: 250, Actor: actor,
			})
			errCh <- err
		}()
		proc := receiveStartedProc(t, starter)
		if err := manager.sealWorkspace(t.Context(), "workspace-a"); err != nil {
			t.Fatalf("sealWorkspace() error = %v", err)
		}
		if err := <-errCh; !errors.Is(err, ErrServiceUnavailable) {
			t.Fatalf("Exec(closed workspace) error = %v, want ErrServiceUnavailable", err)
		}
		select {
		case <-proc.done:
		default:
			t.Fatal("unpublished command survived its closed workspace")
		}
	})

	t.Run("Should refuse a visible command at the terminal limit before it starts", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxPerWorkspace = 1
		manager, starter, _ := newTestManager(t, settings)
		openTestTerminal(t, manager, "workspace-a", "profile-a")
		_, err := manager.Exec(t.Context(), ExecRequest{
			WS: "workspace-a", Command: "server", YieldMs: 250, Visible: true, Actor: actor,
		})
		if !errors.Is(err, ErrLimitReached) || !strings.Contains(err.Error(), "did not start") {
			t.Fatalf("Exec(visible at the limit) error = %v, want a refusal before the start", err)
		}
		if starts := starter.starts.Load(); starts != 1 {
			t.Fatalf("process starts = %d, want only the open terminal", starts)
		}
	})

	t.Run("Should refuse a hidden command above the ceiling for running commands", func(t *testing.T) {
		t.Parallel()
		settings := DefaultSettings()
		settings.MaxPerWorkspace, settings.MaxPerDaemon = 1, 1
		manager, starter, _ := newTestManager(t, settings)
		request := ExecRequest{WS: "workspace-a", Command: "server", YieldMs: 250, Actor: actor}
		results := make(chan error, execCeilingFactor)
		for range execCeilingFactor {
			go func() {
				_, err := manager.Exec(t.Context(), request)
				results <- err
			}()
		}
		for range execCeilingFactor {
			if err := <-results; err != nil {
				t.Fatalf("Exec(below the ceiling) error = %v", err)
			}
		}
		_, err := manager.Exec(t.Context(), request)
		limit, ok := errors.AsType[*Error](err)
		if !ok || limit.Code != ErrorCodeLimitReached || limit.Current != execCeilingFactor ||
			limit.Max != execCeilingFactor {
			t.Fatalf("Exec(at the ceiling) error = %#v, want the running command limit", err)
		}
		if starts := starter.starts.Load(); starts != execCeilingFactor {
			t.Fatalf("process starts = %d, want %d", starts, execCeilingFactor)
		}
	})

	t.Run("Should keep a published command when the remote sender disconnects before yield", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		bus := NewNotifier(nil)
		var id ID
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindOpened {
				id = event.TerminalID
				cancel()
			}
		})
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus))
		remote := testRemoteActor()
		_, err := manager.Exec(ctx, ExecRequest{
			WS: "workspace-a", Command: "server", Actor: remote, Approval: "approved_once",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("sender error = %v", err)
		}
		info, err := manager.Get(t.Context(), "workspace-a", remote.ProfileID, id)
		if err != nil || info.Exit != nil || !info.Owner.BelongsTo(remote) {
			t.Fatalf("terminal after disconnect = %+v, %v", info, err)
		}
		select {
		case <-starter.latest().done:
			t.Fatal("sender disconnect stopped the remote command")
		default:
		}
		person := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: remote.ProfileID}
		if _, err := manager.Close(t.Context(), info.WS, id, person, SignalHUP); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should stop a canceled command with TERM before a kill", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		ctx, cancel := context.WithCancelCause(t.Context())
		errCh := make(chan error, 1)
		go func() {
			_, err := manager.Exec(ctx, ExecRequest{
				WS: "workspace-a", Command: "server", YieldMs: 30_000, Actor: actor,
			})
			errCh <- err
		}()
		proc := receiveStartedProc(t, starter)
		cause := errors.New("operator canceled the turn")
		cancel(cause)
		if err := <-errCh; !errors.Is(err, cause) {
			t.Fatalf("Exec(canceled) error = %v, want the cause", err)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil || exit.Signal == nil || *exit.Signal != string(SignalTERM) {
			t.Fatalf("exit = %#v error=%v, want TERM", exit, err)
		}
	})

	t.Run(
		"Should promote a running non-visible command to a pipe terminal at yield [UT-053][UT-097][IT-009][IT-025]",
		func(t *testing.T) {
			t.Parallel()
			journal := &fakeRecordingJournal{}
			manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
			resultCh := make(chan *ExecResult, 1)
			errCh := make(chan error, 1)
			go func() {
				result, err := manager.Exec(t.Context(), ExecRequest{
					WS: "workspace-a", Command: "server", YieldMs: 250, Actor: actor,
				})
				resultCh <- result
				errCh <- err
			}()
			proc := receiveStartedProc(t, starter)
			result := <-resultCh
			if err := <-errCh; err != nil {
				t.Fatalf("Exec(yielded) error = %v", err)
			}
			if !result.StillRunning || result.TerminalID == nil {
				t.Fatalf("Exec(yielded) = %#v", result)
			}
			handle, err := manager.Handle(t.Context(), "workspace-a", "profile-a", *result.TerminalID)
			if err != nil || handle.Info().Mode != ModePipe {
				t.Fatalf("Handle(promoted) = %#v error=%v", handle, err)
			}
			if _, err := handle.Screen(
				t.Context(),
				ReadOptions{View: "screen"},
			); !errors.Is(
				err,
				ErrNotInteractive,
			) {
				t.Fatalf("Screen(pipe) error = %v", err)
			}
			if _, err := handle.Attach(
				t.Context(),
				AttachOptions{Mode: "read", Actor: actor},
			); !errors.Is(
				err,
				ErrNotInteractive,
			) {
				t.Fatalf("Attach(pipe) error = %v", err)
			}
			ticket, ticketErr := manager.MintAttachTicket(t.Context(), AttachTicketBinding{
				WorkspaceID: "workspace-a", ProfileID: "profile-a", TerminalID: *result.TerminalID,
				Mode: "read",
			}, actor)
			typedTicketErr, typedTicketErrOK := errors.AsType[*Error](ticketErr)
			if !errors.Is(ticketErr, ErrNotInteractive) || !typedTicketErrOK ||
				typedTicketErr.Code != ErrorCodeNotInteractive || ticket.Token != "" {
				t.Fatalf("MintAttachTicket(pipe) = %#v error=%v", ticket, ticketErr)
			}
			if err := handle.Write(t.Context(), actor, []byte("input")); !errors.Is(err, ErrNotInteractive) {
				t.Fatalf("Write(pipe) error = %v", err)
			}
			if _, err := handle.RequestInput(
				t.Context(),
				actor,
				InputRequest{Reason: "prompt"},
			); !errors.Is(
				err,
				ErrNotInteractive,
			) {
				t.Fatalf("RequestInput(pipe) error = %v", err)
			}
			if err := proc.emit([]byte("one\ntwo\nthree\n")); err != nil {
				t.Fatalf("emit() error = %v", err)
			}
			tail := waitForTailContent(t, handle, "three")
			if tail.Content != "one\ntwo\nthree\n" || !tail.Untrusted {
				t.Fatalf("tail(pipe) = %#v", tail)
			}
			lines, err := handle.Screen(t.Context(), ReadOptions{View: "lines", FromLine: 1, ToLine: 3})
			if err != nil || lines.Content != "two\nthree" || !lines.Untrusted {
				t.Fatalf("lines(pipe) = %#v error=%v", lines, err)
			}
			matched, err := handle.Wait(
				t.Context(),
				WaitCondition{Until: "match", Pattern: "three", TimeoutMs: 100},
			)
			if err != nil || matched.Reason != "match" || !matched.Untrusted {
				t.Fatalf("Wait(match pipe) = %#v error=%v", matched, err)
			}
			if err := handle.Signal(t.Context(), actor, SignalTERM); err != nil {
				t.Fatalf("Signal(pipe) error = %v", err)
			}
			wait, err := handle.Wait(t.Context(), WaitCondition{Until: "exit"})
			if err != nil || wait.Reason != "exit" || !wait.Untrusted {
				t.Fatalf("Wait(pipe) = %#v error=%v", wait, err)
			}
			deadline := time.NewTimer(time.Second)
			defer deadline.Stop()
			for {
				journal.mu.Lock()
				rows := append([]CommandRow(nil), journal.rows...)
				journal.mu.Unlock()
				if len(rows) == 1 {
					if rows[0].TerminalID == nil || *rows[0].TerminalID != *result.TerminalID ||
						RenderOutputSegments(rows[0].OutputTail) != "one\ntwo\nthree\n" {
						t.Fatalf("yielded journal rows = %#v", rows)
					}
					if retained, _, _ := handle.(*session).capturedOutput(); len(retained) != 0 {
						t.Fatalf("published exec retains %d captured bytes after its journal row", len(retained))
					}
					break
				}
				select {
				case <-deadline.C:
					t.Fatalf("yielded journal rows = %#v, want exactly one", rows)
				case <-time.After(time.Millisecond):
				}
			}
		},
	)
}

func TestCommandClassificationAndOutputShaping(t *testing.T) {
	t.Parallel()

	t.Run("Should let only exact classifiable allowlist shapes bypass approval [UT-064][UT-065]", func(t *testing.T) {
		t.Parallel()
		allowlist := []ArgvPattern{{"bun", "test", "*"}}
		if got := ClassifyArgv(
			[]string{"/usr/local/bin/bun", "test", "web"},
			allowlist,
		); got.Verdict != CommandVerdictAllowlisted ||
			got.Digest == "" {
			t.Fatalf("ClassifyArgv(allowlisted) = %#v", got)
		}
		if got := ClassifyArgv([]string{"bun", "run", "web"}, allowlist); got.Verdict != CommandVerdictPrompt {
			t.Fatalf("ClassifyArgv(nonmatch) = %#v", got)
		}
		denylist := []ArgvPattern{{"bun", "test", "*"}}
		if got := ClassifyArgv(
			[]string{"bun", "test", "web"},
			allowlist,
			denylist,
		); got.Verdict != CommandVerdictPrompt ||
			got.Reason != "denylist" {
			t.Fatalf("ClassifyArgv(overlapping safer rule) = %#v", got)
		}
	})

	t.Run(
		"Should classify direct wrapped and obscured command shapes before policy [UT-066][UT-067]",
		func(t *testing.T) {
			t.Parallel()
			tests := []struct {
				name        string
				argv        []string
				wantVerdict CommandVerdict
				wantReason  string
			}{
				{
					name:        "Should classify direct recursive forced deletion as irreversible",
					argv:        []string{"rm", "-rf", "/var/lib/atlas/journal-backups"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify long recursive forced deletion as irreversible",
					argv:        []string{"rm", "--recursive", "--force", "--", "/srv/build-cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify sudo recursive forced deletion as irreversible",
					argv:        []string{"sudo", "-u", "root", "--", "rm", "--recursive", "--force", "/srv/cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify doas recursive forced deletion as irreversible",
					argv:        []string{"doas", "-u", "root", "rm", "-rf", "/opt/build-cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify env recursive forced deletion as irreversible",
					argv:        []string{"env", "-i", "CI=1", "PATH=/usr/bin", "rm", "-rf", "/tmp/build-cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify nested wrappers by their effective argv",
					argv:        []string{"sudo", "env", "CI=1", "doas", "rm", "-rf", "/var/cache/compozy"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify documented destructive peers as irreversible",
					argv:        []string{"shred", "-n", "1", "/dev/vdb"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify direct disk overwrite as irreversible",
					argv:        []string{"dd", "if=/dev/zero", "of=/dev/disk2"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify existing mkfs peers as irreversible",
					argv:        []string{"mkfs.ext4", "/dev/vdb1"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify wipe as irreversible",
					argv:        []string{"wipe", "-r", "/srv/archive"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify mkfs ntfs as irreversible",
					argv:        []string{"mkfs.ntfs", "/dev/vdb1"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify mkntfs as irreversible",
					argv:        []string{"mkntfs", "/dev/vdb1"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify Windows format as irreversible",
					argv:        []string{"format.com", "E:", "/Q"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should classify cipher wipe as irreversible",
					argv:        []string{"cipher.exe", "/W:C:\\scratch"},
					wantVerdict: CommandVerdictPrompt, wantReason: "irreversible",
				},
				{
					name:        "Should keep shell strings unclassifiable",
					argv:        []string{"sudo", "sh", "-c", "rm -rf /var/cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep combined bash command options unclassifiable through sudo",
					argv:        []string{"sudo", "bash", "-ec", "echo hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep combined sh command options unclassifiable",
					argv:        []string{"sh", "-xc", "echo hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep combined zsh command options unclassifiable through env",
					argv:        []string{"env", "CI=1", "zsh", "-fc", "echo hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep case insensitive PowerShell command options unclassifiable",
					argv:        []string{"powershell.exe", "-cOmMaNd", "echo hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep PowerShell encoded command aliases unclassifiable through env",
					argv:        []string{"env", "CI=1", "pwsh", "-ENC", "SQBFAFgA"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep the PowerShell en encoded command alias unclassifiable",
					argv:        []string{"pwsh", "-En", "SQBFAFgA"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep an unambiguous PowerShell encoded command abbreviation unclassifiable",
					argv:        []string{"pwsh", "-EnCoDeDc", "SQBFAFgA"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep PowerShell command with args unclassifiable",
					argv:        []string{"pwsh", "-CommandWithArgs", "echo hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep case insensitive cmd command options unclassifiable through sudo",
					argv:        []string{"sudo", "cmd.exe", "/C", "echo hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep an attached cmd command payload unclassifiable through env",
					argv:        []string{"env", "ComSpec=cmd.exe", "cmd.exe", "/CeChO", "hidden"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep an attached cmd keep-open payload unclassifiable",
					argv:        []string{"cmd.exe", "/Kdir"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should preserve a direct POSIX shell script argv",
					argv:        []string{"bash", "-x", "./scripts/check.sh", "--mode", "fast"},
					wantVerdict: CommandVerdictAllowlisted, wantReason: "allowlist",
				},
				{
					name:        "Should preserve a direct PowerShell script argv",
					argv:        []string{"pwsh", "-NoProfile", "-File", "./scripts/check.ps1", "-Mode", "fast"},
					wantVerdict: CommandVerdictAllowlisted, wantReason: "allowlist",
				},
				{
					name:        "Should keep eval unclassifiable",
					argv:        []string{"env", "CI=1", "eval", "rm -rf /var/cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep obfuscated argv unclassifiable",
					argv:        []string{"doas", "echo", "$(hidden)"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep encoded argv unclassifiable",
					argv:        []string{"echo", "\\x72m"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep quoted executable names unclassifiable",
					argv:        []string{"r''m", "-rf", "/"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep env split strings unclassifiable",
					argv:        []string{"env", "-S", "rm -rf /var/cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should keep unknown wrapper options unclassifiable",
					argv:        []string{"sudo", "--future-option", "rm", "-rf", "/var/cache"},
					wantVerdict: CommandVerdictPrompt, wantReason: "unclassifiable",
				},
				{
					name:        "Should allowlist an ordinary wrapped command only by its exact shape",
					argv:        []string{"env", "CI=1", "bun", "test", "web"},
					wantVerdict: CommandVerdictAllowlisted, wantReason: "allowlist",
				},
				{
					name:        "Should block direct root deletion",
					argv:        []string{"rm", "-rf", "/"},
					wantVerdict: CommandVerdictDenied, wantReason: "irreversible",
				},
				{
					name:        "Should block root deletion through sudo",
					argv:        []string{"sudo", "rm", "-rf", "/"},
					wantVerdict: CommandVerdictDenied, wantReason: "irreversible",
				},
				{
					name:        "Should block a wrapped fork bomb",
					argv:        []string{"env", "CI=1", "bash", "-c", ":(){ :|:& };:"},
					wantVerdict: CommandVerdictDenied, wantReason: "irreversible",
				},
			}
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					t.Parallel()

					got := ClassifyArgv(test.argv, []ArgvPattern{ArgvPattern(test.argv)})
					if got.Verdict != test.wantVerdict || got.Reason != test.wantReason || got.Digest == "" {
						t.Fatalf(
							"ClassifyArgv(%q) = %#v, want verdict %q reason %q with digest",
							test.argv,
							got,
							test.wantVerdict,
							test.wantReason,
						)
					}
				})
			}
		},
	)

	t.Run("Should mark exact head-tail elision and report zero grep matches [UT-044][UT-045]", func(t *testing.T) {
		t.Parallel()
		content := []byte(strings.Repeat("x", 128))
		shaped, truncated, err := shapeOutput(content, OutputShape{MaxBytes: 64, Strategy: "head_tail"})
		if err != nil {
			t.Fatalf("shapeOutput() error = %v", err)
		}
		if !truncated || !strings.Contains(shaped, "bytes elided") || len(shaped) > 64 {
			t.Fatalf("shapeOutput() = %q truncated=%v bytes=%d", shaped, truncated, len(shaped))
		}
		matched, truncated, err := shapeOutput([]byte("one\ntwo\nthree"), OutputShape{MaxBytes: 64, Grep: "absent"})
		if err != nil {
			t.Fatalf("shapeOutput(grep) error = %v", err)
		}
		if truncated || matched != "0 matches of 3 lines" {
			t.Fatalf("shapeOutput(grep) = %q truncated=%v", matched, truncated)
		}
		matched, truncated, err = shapeOutput(
			[]byte("INFO\nWARN disk\nERROR net"),
			OutputShape{MaxBytes: 64, Grep: "^(WARN|ERROR)"},
		)
		if err != nil {
			t.Fatalf("shapeOutput(regex) error = %v", err)
		}
		if truncated || matched != "WARN disk\nERROR net" {
			t.Fatalf("shapeOutput(regex) = %q truncated=%v", matched, truncated)
		}
		if _, _, err = shapeOutput([]byte("content"), OutputShape{Grep: "["}); err == nil {
			t.Fatal("shapeOutput(invalid regex) error = nil")
		}
		covered, truncated, err := shapeOutput([]byte("complete"), OutputShape{MaxBytes: 64, Strategy: "head_tail"})
		if err != nil {
			t.Fatalf("shapeOutput(covered) error = %v", err)
		}
		if truncated || covered != "complete" || strings.Contains(covered, "bytes elided") {
			t.Fatalf("shapeOutput(covered) = %q truncated=%v", covered, truncated)
		}
	})

	t.Run("Should retain only bounded plain text for a journal preview", func(t *testing.T) {
		t.Parallel()
		tail := []OutputSegment{
			{Kind: OutputSegmentBytes, Text: "\x1b[31mfailed\x1b[0m\r\n\x1b]52;c;secret"},
			{Kind: OutputSegmentBytes, Text: "\x07\x1bPprivate\x1b\\\u202e☃"},
		}
		if got := JournalOutputText(tail); got != "failed\n☃" {
			t.Fatalf("plain output = %q", got)
		}
		if got := JournalOutputText(append(tail, RedactedInputMarker(3))); got != "" {
			t.Fatalf("private output was available for preview: %q", got)
		}
		long := strings.Repeat("A", MaximumOutputTailBytes+100)
		control := "\x1b]1337;" + long + "\afailed"
		for _, segments := range [][]OutputSegment{
			{{Kind: OutputSegmentBytes, Text: control}},
			OutputTailFromBytes([]byte(control)),
		} {
			if got := JournalOutputText(segments); got != "failed" {
				t.Fatalf("preview retained %d bytes after oversized OSC, want only the failure text", len(got))
			}
		}
		if got := JournalOutputText(
			[]OutputSegment{{Kind: OutputSegmentBytes, Text: long}},
		); len(
			got,
		) != MaximumOutputTailBytes {
			t.Fatalf("preview bytes = %d, want %d", len(got), MaximumOutputTailBytes)
		}
	})

	t.Run(
		"Should retain valid UTF-8 around malformed output without discarding literal replacement runes",
		func(t *testing.T) {
			t.Parallel()
			const prefix = "x\uFFFD"
			content := []byte(prefix + "\xff" + strings.Repeat("z", 128))
			shaped, truncated, err := shapeOutput(content, OutputShape{MaxBytes: 64, Strategy: "head_tail"})
			want := prefix + "\n⟨97 bytes elided⟩\n" + strings.Repeat("z", 32)
			if err != nil || !truncated || shaped != want {
				t.Fatalf("shaped = %q (truncated %v), %v, want %q", shaped, truncated, err, want)
			}

			padding := strings.Repeat("a", MaximumOutputTailBytes)
			for _, tc := range []struct{ input, want string }{
				{padding + "\xffbad\x80ok\uFFFD€", "ok\uFFFD€"},
				{padding + "\xe2\x82", ""},
				{"€" + padding[2:], padding[2:]},
				{padding + "z", padding[1:] + "z"},
			} {
				tail := BoundedOutputTail([]OutputSegment{{Kind: OutputSegmentBytes, Text: tc.input}})
				if got := RenderOutputSegments(tail); got != tc.want {
					t.Fatalf("tail has %d bytes, want %d valid suffix bytes", len(got), len(tc.want))
				}
			}
		},
	)

	t.Run("Should bound exec capture while preserving the exact head tail and byte count", func(t *testing.T) {
		t.Parallel()
		item := &session{captureOutput: true}
		input := append(bytes.Repeat([]byte("h"), execCaptureLimit/2), bytes.Repeat([]byte("t"), execCaptureLimit)...)
		item.appendCaptureLocked(input)
		captured, truncated, total := item.capturedOutput()
		if !truncated || len(captured) != execCaptureLimit || total != int64(len(input)) {
			t.Fatalf(
				"capture bytes/truncated/total = %d/%t/%d, want %d/true/%d",
				len(captured),
				truncated,
				total,
				execCaptureLimit,
				len(input),
			)
		}
		if !bytes.Equal(captured[:execCaptureLimit/2], bytes.Repeat([]byte("h"), execCaptureLimit/2)) ||
			!bytes.Equal(captured[execCaptureLimit/2:], bytes.Repeat([]byte("t"), execCaptureLimit/2)) {
			t.Fatal("capture did not preserve the exact head and tail")
		}
	})

	t.Run("Should keep the exact tail across chunked writes after truncation", func(t *testing.T) {
		t.Parallel()
		item := &session{captureOutput: true}
		var written []byte
		next := byte(0)
		for _, size := range []int{execCaptureLimit - 1, 8, 8191, execCaptureLimit / 2, 1, execCaptureLimit, 4093} {
			chunk := make([]byte, size)
			for index := range chunk {
				chunk[index] = next
				next = next*31 + 7
			}
			next++
			written = append(written, chunk...)
			item.appendCaptureLocked(chunk)
			captured, truncated, total := item.capturedOutput()
			if total != int64(len(written)) || truncated != (len(written) > execCaptureLimit) {
				t.Fatalf("after %d bytes: truncated/total = %t/%d", len(written), truncated, total)
			}
			want := written
			if truncated {
				want = slices.Concat(written[:execCaptureHead], written[len(written)-execCaptureTail:])
			}
			if !bytes.Equal(captured, want) {
				t.Fatalf("after %d bytes: capture lost the exact head and tail", len(written))
			}
		}
	})
}

func receiveStartedProc(t *testing.T, starter *fakePTY) *fakeProc {
	t.Helper()
	select {
	case proc := <-starter.started:
		return proc
	case <-time.After(time.Second):
		t.Fatal("terminal process did not start")
		return nil
	}
}

type noEchoPTY struct{}

func (noEchoPTY) Start(_ context.Context, _ ProcSpec) (Proc, error) {
	return &noEchoProc{Proc: newFakeProc(3001)}, nil
}

type noEchoProc struct {
	Proc
}

func TestSessionTypingGrantAndInputRequestLifecycle(t *testing.T) {
	t.Parallel()
	agent := Actor{
		Kind:       ActorKindAgent,
		ID:         "agent",
		ProfileID:  "profile-a",
		SessionID:  "session-a",
		RunID:      "run-a",
		Generation: 1,
	}

	t.Run("Should count only complete redacted characters in a partial write", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			value           string
			delivered, want int
		}{
			{"a€b", 2, 1},
			{"a€b", 4, 2},
			{"\uFFFD\xffbc", 5, 1},
		} {
			if got := deliveredRedactedCharacters([]byte(tc.value), tc.delivered, 3); got != tc.want {
				t.Fatalf("delivered characters for %d bytes = %d, want %d", tc.delivered, got, tc.want)
			}
		}
	})

	t.Run("Should reject input requests when the PTY cannot guarantee echo suppression", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings(), WithPTY(noEchoPTY{}))
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent) error = %v", err)
		}
		if _, err := handle.RequestInput(
			t.Context(),
			agent,
			InputRequest{Reason: "password", Redact: true},
		); !errors.Is(err, ErrInteractive) || terminalErrorCode(err) != "" {
			t.Fatalf("RequestInput(without echo guard) error = %v, want untyped PTY capability failure", err)
		}
		pending, err := manager.InputRequests(
			t.Context(),
			"workspace-a",
			store.ReadScope{ProfileID: "profile-a"},
			"",
		)
		if err != nil {
			t.Fatalf("InputRequests() error = %v", err)
		}
		if len(pending) != 0 {
			t.Fatalf("pending input requests = %#v, want none", pending)
		}
	})

	t.Run("Should reject redacted input requests while foreground input is visible", func(t *testing.T) {
		t.Parallel()
		manager, _, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		if _, err := handle.RequestInput(
			t.Context(),
			agent,
			InputRequest{Reason: "password", Redact: true},
		); !errors.Is(err, ErrInputRequiresHidden) ||
			terminalErrorCode(err) != string(ErrorCodeInputRequestRequiresHidden) {
			t.Fatalf("RequestInput(visible) error = %v, want typed hidden-input requirement", err)
		}
		pending, err := manager.InputRequests(
			t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"}, "",
		)
		if err != nil {
			t.Fatalf("InputRequests() error = %v", err)
		}
		if len(pending) != 0 {
			t.Fatalf("pending input requests = %#v, want none", pending)
		}
	})

	for _, tc := range []struct {
		name        string
		lineEditing bool
	}{
		{name: "Should resolve delivered redacted input once while foreground input stays hidden"},
		{name: "Should resolve explicitly redacted raw input without recording its contents", lineEditing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			journal := &fakeRecordingJournal{}
			manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			proc := receiveStartedProc(t, starter)
			proc.hideInputEcho()
			proc.mu.Lock()
			proc.lineEditing = tc.lineEditing
			proc.mu.Unlock()
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			requestDone := make(chan requestResult, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(
					t.Context(),
					agent,
					InputRequest{Reason: "password", Redact: true},
				)
				requestDone <- requestResult{outcome: outcome, err: requestErr}
			}()
			pending := waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
			human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			answer, answerErr := handle.AnswerInput(
				t.Context(), human, pending[0].ID, InputAnswer{Input: []byte("secret")},
			)
			if answerErr != nil || answer == nil || answer.Outcome != "answered" || answer.Length != len("secret") {
				t.Fatalf(
					"AnswerInput(hidden foreground) = %#v error=%v, want answered",
					answer,
					answerErr,
				)
			}
			request := <-requestDone
			if request.err != nil || request.outcome == nil || request.outcome.Outcome != "answered" {
				t.Fatalf("RequestInput() = %#v error=%v, want answered", request.outcome, request.err)
			}
			if got := proc.inputString(); got != "secret\n" {
				t.Fatalf("delivered input = %q, want one secret delivery", got)
			}
			read, err := handle.Screen(t.Context(), ReadOptions{View: "tail"})
			if err != nil {
				t.Fatalf("Screen() error = %v", err)
			}
			if len(read.Segments) != 1 || read.Segments[0].Kind != OutputSegmentRedactedInput ||
				read.Segments[0].Characters != len("secret") {
				t.Fatalf("redacted segments = %#v, want one trusted length-only marker", read.Segments)
			}
			journal.mu.Lock()
			journalInputs := slices.Clone(journal.inputs)
			journal.mu.Unlock()
			if len(journalInputs) != 1 || !journalInputs[0].Redacted ||
				journalInputs[0].Characters != len("secret") || len(journalInputs[0].Content) != 0 {
				t.Fatalf("journal inputs = %#v, want one length-only redacted input", journalInputs)
			}
			if _, retryErr := handle.AnswerInput(
				t.Context(), human, pending[0].ID, InputAnswer{Input: []byte("secret")},
			); !errors.Is(retryErr, ErrInputAnswered) ||
				terminalErrorCode(retryErr) != string(ErrorCodeInputRequestAnswered) {
				t.Fatalf("AnswerInput(retry) error = %v, want already answered", retryErr)
			}
			if got := proc.inputString(); got != "secret\n" {
				t.Fatalf("delivered input after retry = %q, want no duplicate", got)
			}
		})
	}

	t.Run(
		"Should supersede a redacted request when foreground input becomes visible before delivery",
		func(t *testing.T) {
			t.Parallel()
			manager, starter, _ := newTestManager(t, DefaultSettings())
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent,
				Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			proc := receiveStartedProc(t, starter)
			proc.hideInputEcho()
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			requestDone := make(chan requestResult, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(
					t.Context(), agent, InputRequest{Reason: "password", Redact: true},
				)
				requestDone <- requestResult{outcome: outcome, err: requestErr}
			}()
			pending := waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
			proc.showInputEcho()
			human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			answer, answerErr := handle.AnswerInput(
				t.Context(), human, pending[0].ID, InputAnswer{Input: []byte("secret")},
			)
			if answer != nil || !errors.Is(answerErr, ErrInputRequiresHidden) ||
				terminalErrorCode(answerErr) != string(ErrorCodeInputRequestRequiresHidden) {
				t.Fatalf("AnswerInput(visible) = %#v error=%v, want typed hidden-input requirement", answer, answerErr)
			}
			request := <-requestDone
			if request.err != nil || request.outcome == nil || request.outcome.Outcome != "superseded" {
				t.Fatalf("RequestInput() = %#v error=%v, want superseded", request.outcome, request.err)
			}
			if got := proc.inputString(); got != "" {
				t.Fatalf("delivered input = %q, want none", got)
			}
			if _, err := handle.PendingInput(pending[0].ID); !errors.Is(err, ErrInputSuperseded) {
				t.Fatalf("PendingInput(after visibility change) error = %v, want superseded", err)
			}
		},
	)

	t.Run("Should resolve partially delivered redacted input without retrying secret bytes", func(t *testing.T) {
		t.Parallel()
		journal := &fakeRecordingJournal{}
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithJournal(journal))
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent) error = %v", err)
		}
		proc := receiveStartedProc(t, starter)
		proc.hideInputEcho()
		writeFailure := errors.New("redacted write interrupted")
		proc.failNextWriteAfter(3, writeFailure)
		type requestResult struct {
			outcome *InputOutcome
			err     error
		}
		requestDone := make(chan requestResult, 1)
		go func() {
			outcome, requestErr := handle.RequestInput(
				t.Context(),
				agent,
				InputRequest{Reason: "password", Redact: true},
			)
			requestDone <- requestResult{outcome: outcome, err: requestErr}
		}()
		pending := waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
		human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		answer, answerErr := handle.AnswerInput(
			t.Context(), human, pending[0].ID, InputAnswer{Input: []byte("secret")},
		)
		if answer == nil || answer.Outcome != "answered" || answer.Length != 3 || answer.DeliveredBytes != 3 ||
			!errors.Is(answerErr, writeFailure) {
			t.Fatalf("AnswerInput(partial) = %#v error=%v, want three delivered characters", answer, answerErr)
		}
		request := <-requestDone
		if request.err != nil || request.outcome == nil || request.outcome.Outcome != "answered" ||
			request.outcome.Length != 3 {
			t.Fatalf("RequestInput() = %#v error=%v, want one partial answered outcome", request.outcome, request.err)
		}
		if got := proc.inputString(); got != "sec" {
			t.Fatalf("partially delivered input = %q, want %q", got, "sec")
		}
		read, err := handle.Screen(t.Context(), ReadOptions{View: "tail"})
		if err != nil {
			t.Fatalf("Screen() error = %v", err)
		}
		if len(read.Segments) != 1 || read.Segments[0].Kind != OutputSegmentRedactedInput ||
			read.Segments[0].Characters != 3 || read.Segments[0].Text != "" {
			t.Fatalf("redacted segments = %#v, want trusted three-character marker", read.Segments)
		}
		journal.mu.Lock()
		journalInputs := slices.Clone(journal.inputs)
		journal.mu.Unlock()
		if len(journalInputs) != 1 || !journalInputs[0].Redacted || journalInputs[0].Characters != 3 ||
			len(journalInputs[0].Content) != 0 {
			t.Fatalf("journal inputs = %#v, want one length-only partial marker", journalInputs)
		}
		if _, retryErr := handle.AnswerInput(
			t.Context(), human, pending[0].ID, InputAnswer{Input: []byte("secret")},
		); !errors.Is(retryErr, ErrInputAnswered) {
			t.Fatalf("AnswerInput(retry) error = %v, want already answered", retryErr)
		}
		if got := proc.inputString(); got != "sec" {
			t.Fatalf("partially delivered input after retry = %q, want no duplicate", got)
		}
	})

	t.Run("Should drain process output while a redacted input write is blocked", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle := openTestTerminal(t, manager, "workspace-a", "profile-a")
		proc := receiveStartedProc(t, starter)
		proc.hideInputEcho()
		writeStarted := make(chan struct{})
		releaseWrite := make(chan struct{})
		proc.blockWrites(writeStarted, releaseWrite, nil)
		writeDone := make(chan error, 1)
		go func() {
			writeDone <- handle.Write(
				t.Context(),
				Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"},
				[]byte("secret"),
			)
		}()
		select {
		case <-writeStarted:
		case <-time.After(time.Second):
			t.Fatal("redacted write did not reach the process")
		}
		emitDone := make(chan error, 1)
		go func() { emitDone <- proc.emit([]byte("output while input is blocked")) }()
		read := waitForTailContent(t, handle, "output while input is blocked")
		if read.Content != "output while input is blocked" {
			t.Fatalf("tail during redacted write = %q", read.Content)
		}
		if err := <-emitDone; err != nil {
			t.Fatalf("emit() error = %v", err)
		}
		close(releaseWrite)
		if err := <-writeDone; err != nil {
			t.Fatalf("Write(redacted) error = %v", err)
		}
		read, err := handle.Screen(t.Context(), ReadOptions{View: "tail"})
		if err != nil {
			t.Fatalf("Screen() error = %v", err)
		}
		if len(read.Segments) != 2 || read.Segments[0].Kind != OutputSegmentBytes ||
			read.Segments[1].Kind != OutputSegmentRedactedInput || read.Segments[1].Characters != len("secret") {
			t.Fatalf("segments after redacted write = %#v", read.Segments)
		}
	})

	t.Run("Should retain a canceled caller's request until it expires", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bus := NewNotifier(nil)
			requested := make(chan Event, 1)
			type observedEvent struct {
				event       Event
				contextErr  error
				hasDeadline bool
			}
			provided := make(chan observedEvent, 1)
			bus.Observe(func(ctx context.Context, event Event) {
				switch event.Kind {
				case EventKindInputRequested:
					requested <- event
				case EventKindInputProvided:
					_, hasDeadline := ctx.Deadline()
					provided <- observedEvent{event: event, contextErr: ctx.Err(), hasDeadline: hasDeadline}
				}
			})
			manager, starter, _ := newTestManager(
				t,
				DefaultSettings(),
				WithNotifier(bus),
				withShortInputRequestTTL(),
			)
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			receiveStartedProc(t, starter)
			cause := errors.New("agent turn canceled")
			requestCtx, cancel := context.WithCancelCause(t.Context())
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			requestDone := make(chan requestResult, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(requestCtx, agent, InputRequest{Reason: "confirm"})
				requestDone <- requestResult{outcome: outcome, err: requestErr}
			}()
			requestEvent := <-requested
			cancel(cause)
			result := <-requestDone
			if result.outcome != nil || !errors.Is(result.err, cause) {
				t.Fatalf(
					"RequestInput(canceled) = %#v error=%v, want nil outcome and caller cause",
					result.outcome,
					result.err,
				)
			}
			pending, err := manager.InputRequests(
				t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"}, "",
			)
			if err != nil {
				t.Fatalf("InputRequests(after cancellation) error = %v", err)
			}
			if len(pending) != 1 || pending[0].ID != requestEvent.DetailValue().RequestID {
				t.Fatalf("pending after cancellation = %#v, want original request", pending)
			}
			synctest.Wait()
			select {
			case event := <-provided:
				t.Fatalf("event before TTL = %#v, want request to remain pending", event)
			default:
			}
			expired := <-provided
			if expired.event.DetailValue().Outcome != "expired" {
				t.Fatalf("expiration event = %#v, want expired outcome", expired.event)
			}
			if expired.contextErr != nil || !expired.hasDeadline {
				t.Fatalf(
					"expiration event context error/deadline = %v/%t, want active bounded context",
					expired.contextErr,
					expired.hasDeadline,
				)
			}
			pending, err = manager.InputRequests(
				t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"}, "",
			)
			if err != nil || len(pending) != 0 {
				t.Fatalf("pending after expiration = %#v error=%v, want none", pending, err)
			}
		})
	})

	t.Run("Should fence expiry while an answer is being delivered", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bus := NewNotifier(nil)
			requested := make(chan Event, 1)
			provided := make(chan Event, 2)
			bus.Observe(func(_ context.Context, event Event) {
				switch event.Kind {
				case EventKindInputRequested:
					requested <- event
				case EventKindInputProvided:
					provided <- event
				}
			})
			const ttl = 100 * time.Millisecond
			manager, starter, _ := newTestManager(
				t, DefaultSettings(), WithNotifier(bus), withShortInputRequestTTL(),
			)
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			proc := receiveStartedProc(t, starter)
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			requestDone := make(chan requestResult, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm"})
				requestDone <- requestResult{outcome: outcome, err: requestErr}
			}()
			requestID := (<-requested).DetailValue().RequestID
			human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			writeStarted := make(chan struct{})
			writeRelease := make(chan struct{})
			releaseWrite := sync.OnceFunc(func() { close(writeRelease) })
			t.Cleanup(releaseWrite)
			proc.blockWrites(writeStarted, writeRelease, nil)
			answerDone := make(chan requestResult, 1)
			go func() {
				outcome, answerErr := handle.AnswerInput(
					t.Context(), human, requestID, InputAnswer{Input: []byte("yes")},
				)
				answerDone <- requestResult{outcome: outcome, err: answerErr}
			}()
			<-writeStarted
			<-time.After(2 * ttl)
			synctest.Wait()
			select {
			case result := <-requestDone:
				releaseWrite()
				t.Fatalf("request resolved during delivery = %#v", result)
			default:
			}
			select {
			case event := <-provided:
				releaseWrite()
				t.Fatalf("input event during delivery = %#v", event)
			default:
			}
			releaseWrite()
			answer := <-answerDone
			if answer.err != nil || answer.outcome == nil || answer.outcome.Outcome != "answered" {
				t.Fatalf("AnswerInput() = %#v error=%v", answer.outcome, answer.err)
			}
			request := <-requestDone
			if request.err != nil || request.outcome == nil || request.outcome.Outcome != "answered" {
				t.Fatalf("RequestInput() = %#v error=%v", request.outcome, request.err)
			}
			if event := <-provided; event.DetailValue().Outcome != "answered" {
				t.Fatalf("input event = %#v, want answered", event)
			}
		})
	})

	t.Run("Should let a claimed successful answer win over run-end supersession", func(t *testing.T) {
		t.Parallel()
		bus := NewNotifier(nil)
		requested := make(chan Event, 1)
		provided := make(chan Event, 2)
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus))
		bus.Observe(func(_ context.Context, event Event) {
			switch event.Kind {
			case EventKindInputRequested:
				requested <- event
			case EventKindInputProvided:
				provided <- event
			}
		})
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent) error = %v", err)
		}
		proc := receiveStartedProc(t, starter)
		type requestResult struct {
			outcome *InputOutcome
			err     error
		}
		requestDone := make(chan requestResult, 1)
		go func() {
			outcome, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm"})
			requestDone <- requestResult{outcome: outcome, err: requestErr}
		}()
		requestID := (<-requested).DetailValue().RequestID
		human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		visibilityStarted := make(chan struct{})
		visibilityRelease := make(chan struct{})
		releaseVisibility := sync.OnceFunc(func() { close(visibilityRelease) })
		t.Cleanup(releaseVisibility)
		proc.blockInputVisibility(visibilityStarted, visibilityRelease)
		answerDone := make(chan requestResult, 1)
		go func() {
			outcome, answerErr := handle.AnswerInput(
				t.Context(), human, requestID, InputAnswer{Input: []byte("yes")},
			)
			answerDone <- requestResult{outcome: outcome, err: answerErr}
		}()
		<-visibilityStarted
		if changed := manager.RunEnded(t.Context(), "workspace-a", agent); changed != 1 {
			t.Fatalf("RunEnded() = %d, want 1", changed)
		}
		select {
		case result := <-requestDone:
			t.Fatalf("request resolved before successful delivery completed: %#v", result)
		default:
		}
		select {
		case event := <-provided:
			t.Fatalf("input event emitted before successful delivery completed: %#v", event)
		default:
		}
		releaseVisibility()
		answer := <-answerDone
		if answer.err != nil || answer.outcome == nil || answer.outcome.Outcome != "answered" {
			t.Fatalf("AnswerInput() = %#v error=%v, want answered", answer.outcome, answer.err)
		}
		request := <-requestDone
		if request.err != nil || request.outcome == nil || request.outcome.Outcome != "answered" {
			t.Fatalf("RequestInput() = %#v error=%v, want answered", request.outcome, request.err)
		}
		if got := proc.inputString(); got != "yes\n" {
			t.Fatalf("delivered input = %q, want %q", got, "yes\\n")
		}
		if event := <-provided; event.DetailValue().Outcome != "answered" {
			t.Fatalf("input event = %#v, want answered", event)
		}
		select {
		case event := <-provided:
			t.Fatalf("second terminal outcome event = %#v", event)
		default:
		}
	})

	t.Run("Should apply deferred run-end supersession after claimed delivery fails", func(t *testing.T) {
		t.Parallel()
		bus := NewNotifier(nil)
		requested := make(chan Event, 1)
		provided := make(chan Event, 1)
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithNotifier(bus))
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindInputRequested {
				requested <- event
			}
			if event.Kind == EventKindInputProvided {
				provided <- event
			}
		})
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent) error = %v", err)
		}
		proc := receiveStartedProc(t, starter)
		type requestResult struct {
			outcome *InputOutcome
			err     error
		}
		requestDone := make(chan requestResult, 1)
		go func() {
			outcome, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm"})
			requestDone <- requestResult{outcome: outcome, err: requestErr}
		}()
		requestID := (<-requested).DetailValue().RequestID
		human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		deliveryErr := errors.New("PTY rejected input")
		visibilityStarted := make(chan struct{})
		visibilityRelease := make(chan struct{})
		releaseVisibility := sync.OnceFunc(func() { close(visibilityRelease) })
		t.Cleanup(releaseVisibility)
		proc.blockInputVisibility(visibilityStarted, visibilityRelease)
		proc.blockWrites(nil, nil, deliveryErr)
		answerDone := make(chan error, 1)
		go func() {
			_, answerErr := handle.AnswerInput(
				t.Context(), human, requestID, InputAnswer{Input: []byte("yes")},
			)
			answerDone <- answerErr
		}()
		<-visibilityStarted
		if changed := manager.RunEnded(t.Context(), "workspace-a", agent); changed != 1 {
			t.Fatalf("RunEnded() = %d, want 1", changed)
		}
		releaseVisibility()
		if answerErr := <-answerDone; !errors.Is(answerErr, deliveryErr) {
			t.Fatalf("AnswerInput() error = %v, want delivery error", answerErr)
		}
		request := <-requestDone
		if request.err != nil || request.outcome == nil || request.outcome.Outcome != "superseded" {
			t.Fatalf("RequestInput() = %#v error=%v, want superseded", request.outcome, request.err)
		}
		if got := proc.inputString(); got != "" {
			t.Fatalf("delivered input after failed delivery = %q, want empty", got)
		}
		if event := <-provided; event.DetailValue().Outcome != "superseded" {
			t.Fatalf("input event = %#v, want superseded", event)
		}
		if _, pendingErr := handle.PendingInput(requestID); !errors.Is(pendingErr, ErrInputSuperseded) ||
			terminalErrorCode(pendingErr) != string(ErrorCodeInputRequestSuperseded) {
			t.Fatalf("PendingInput(after supersession) error = %v, want typed superseded", pendingErr)
		}
	})

	t.Run("Should restore the original expiry after failed answer delivery", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bus := NewNotifier(nil)
			requested := make(chan Event, 1)
			provided := make(chan Event, 1)
			bus.Observe(func(_ context.Context, event Event) {
				switch event.Kind {
				case EventKindInputRequested:
					requested <- event
				case EventKindInputProvided:
					provided <- event
				}
			})
			const ttl = 100 * time.Millisecond
			manager, starter, _ := newTestManager(
				t, DefaultSettings(), WithNotifier(bus), withShortInputRequestTTL(),
			)
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			proc := receiveStartedProc(t, starter)
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			requestDone := make(chan requestResult, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm"})
				requestDone <- requestResult{outcome: outcome, err: requestErr}
			}()
			requestID := (<-requested).DetailValue().RequestID
			human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			deliveryErr := errors.New("input delivery failed")
			writeStarted := make(chan struct{})
			writeRelease := make(chan struct{})
			releaseWrite := sync.OnceFunc(func() { close(writeRelease) })
			t.Cleanup(releaseWrite)
			proc.blockWrites(writeStarted, writeRelease, deliveryErr)
			answerDone := make(chan error, 1)
			go func() {
				_, answerErr := handle.AnswerInput(
					t.Context(), human, requestID, InputAnswer{Input: []byte("yes")},
				)
				answerDone <- answerErr
			}()
			<-writeStarted
			<-time.After(40 * time.Millisecond)
			releasedAt := time.Now()
			releaseWrite()
			if answerErr := <-answerDone; !errors.Is(answerErr, deliveryErr) {
				t.Fatalf("AnswerInput() error = %v, want delivery failure", answerErr)
			}
			pending, err := manager.InputRequests(
				t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"}, "",
			)
			if err != nil || len(pending) != 1 || pending[0].ID != requestID {
				t.Fatalf("pending after failed delivery = %#v error=%v", pending, err)
			}
			event := <-provided
			if elapsed := time.Since(releasedAt); elapsed != 60*time.Millisecond {
				t.Fatalf("expiration after release = %s, want remaining 60ms", elapsed)
			}
			if event.DetailValue().Outcome != "expired" {
				t.Fatalf("input event = %#v, want expired", event)
			}
			request := <-requestDone
			if request.err != nil || request.outcome == nil || request.outcome.Outcome != "expired" {
				t.Fatalf("RequestInput() = %#v error=%v", request.outcome, request.err)
			}

			requestDone = make(chan requestResult, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm again"})
				requestDone <- requestResult{outcome: outcome, err: requestErr}
			}()
			requestID = (<-requested).DetailValue().RequestID
			writeStarted = make(chan struct{})
			writeRelease = make(chan struct{})
			secondReleaseWrite := sync.OnceFunc(func() { close(writeRelease) })
			t.Cleanup(secondReleaseWrite)
			proc.blockWrites(writeStarted, writeRelease, deliveryErr)
			answerDone = make(chan error, 1)
			go func() {
				_, answerErr := handle.AnswerInput(
					t.Context(), human, requestID, InputAnswer{Input: []byte("yes")},
				)
				answerDone <- answerErr
			}()
			<-writeStarted
			<-time.After(2 * ttl)
			releasedAt = time.Now()
			secondReleaseWrite()
			if answerErr := <-answerDone; !errors.Is(answerErr, deliveryErr) {
				t.Fatalf("AnswerInput(after TTL) error = %v, want delivery failure", answerErr)
			}
			event = <-provided
			if elapsed := time.Since(releasedAt); elapsed != 0 {
				t.Fatalf("expiration after elapsed TTL = %s, want immediate", elapsed)
			}
			if event.DetailValue().Outcome != "expired" {
				t.Fatalf("input event after elapsed TTL = %#v, want expired", event)
			}
			request = <-requestDone
			if request.err != nil || request.outcome == nil || request.outcome.Outcome != "expired" {
				t.Fatalf("RequestInput(after elapsed TTL) = %#v error=%v", request.outcome, request.err)
			}
			pending, err = manager.InputRequests(
				t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"}, "",
			)
			if err != nil || len(pending) != 0 {
				t.Fatalf("pending after immediate expiration = %#v error=%v, want none", pending, err)
			}
		})
	})

	t.Run("Should let an authorized agent write without a typing grant [UT-025][IT-028]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent) error = %v", err)
		}
		proc := receiveStartedProc(t, starter)
		peer := Actor{
			Kind: ActorKindAgent, ID: "peer", ProfileID: "profile-a",
			SessionID: "session-b", RunID: "run-b", Generation: 1,
		}
		if err := handle.Write(t.Context(), peer, []byte("accepted")); err != nil {
			t.Fatalf("Write(peer) error = %v", err)
		}
		if got := proc.inputString(); got != "accepted" {
			t.Fatalf("agent input = %q, want %q", got, "accepted")
		}
	})

	t.Run("Should allow peer input while an input request is pending [IT-029]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open(agent) error = %v", err)
		}
		proc := receiveStartedProc(t, starter)
		requestDone := make(chan error, 1)
		go func() {
			_, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm"})
			requestDone <- requestErr
		}()
		pending := waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
		peer := Actor{
			Kind: ActorKindAgent, ID: "peer", ProfileID: "profile-a",
			SessionID: "session-b", RunID: "run-b", Generation: 1,
		}
		if err := handle.Write(t.Context(), peer, []byte("background")); err != nil {
			t.Fatalf("Write(peer while input pending) error = %v", err)
		}
		if got := proc.inputString(); got != "background" {
			t.Fatalf("peer input = %q, want %q", got, "background")
		}
		human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
		if err := handle.RejectInput(t.Context(), human, pending[0].ID, "not now"); err != nil {
			t.Fatalf("RejectInput() error = %v", err)
		}
		if err := <-requestDone; err != nil {
			t.Fatalf("RequestInput() error = %v", err)
		}
	})

	t.Run(
		"Should keep redacted input out of every output sink [UT-026][UT-073][UT-074][UT-075][UT-090][UT-092][IT-029]",
		func(t *testing.T) {
			t.Parallel()
			bus := NewNotifier(nil)
			inputEvents := make(chan Event, 1)
			bus.Observe(func(_ context.Context, event Event) {
				if event.Kind == EventKindInputProvided {
					inputEvents <- event
				}
			})
			journal := &fakeRecordingJournal{}
			manager, starter, _ := newTestManager(
				t,
				DefaultSettings(),
				WithNotifier(bus),
				WithJournal(journal),
			)
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			proc := receiveStartedProc(t, starter)
			proc.enableWriteEcho()
			human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			if _, err := handle.StartRecording(t.Context(), human); err != nil {
				t.Fatalf("StartRecording() error = %v", err)
			}
			if err := handle.Write(t.Context(), agent, []byte("ordinary-visible")); err != nil {
				t.Fatalf("Write(ordinary) error = %v", err)
			}
			waitForTailContent(t, handle, "ordinary-visible")
			proc.hideInputEcho()
			outcomeCh := make(chan *InputOutcome, 1)
			errCh := make(chan error, 1)
			go func() {
				outcome, requestErr := handle.RequestInput(t.Context(), agent, InputRequest{
					Reason: "password", PromptExcerpt: "Password:", Redact: true,
				})
				outcomeCh <- outcome
				errCh <- requestErr
			}()
			pending := waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
			if _, err := handle.AnswerInput(
				t.Context(), human, pending[0].ID, InputAnswer{Input: []byte("secret")},
			); err != nil {
				t.Fatalf("AnswerInput() error = %v", err)
			}
			outcome := <-outcomeCh
			if err := <-errCh; err != nil {
				t.Fatalf("RequestInput() error = %v", err)
			}
			if outcome.Outcome != "answered" || !outcome.Redacted || outcome.Length != len("secret") {
				t.Fatalf("input outcome = %#v", outcome)
			}
			if _, pendingErr := handle.PendingInput(pending[0].ID); !errors.Is(pendingErr, ErrInputAnswered) ||
				terminalErrorCode(pendingErr) != string(ErrorCodeInputRequestAnswered) {
				t.Fatalf("PendingInput(after answer) error = %v, want typed already answered", pendingErr)
			}
			if proc.inputString() != "ordinary-visiblesecret\n" || proc.redactedWrites.Load() != 1 {
				t.Fatalf("delivered input/redacted writes = %q/%d", proc.inputString(), proc.redactedWrites.Load())
			}
			provided := receiveTerminalEvent(t, inputEvents)
			encodedEvent, err := json.Marshal(provided)
			if err != nil {
				t.Fatalf("json.Marshal(input event) error = %v", err)
			}
			if strings.Contains(string(encodedEvent), "secret") {
				t.Fatalf("input event leaked redacted bytes: %s", encodedEvent)
			}
			read, err := handle.Screen(t.Context(), ReadOptions{View: "tail"})
			if err != nil {
				t.Fatalf("Screen() error = %v", err)
			}
			if !strings.Contains(read.Content, "ordinary-visible") ||
				!strings.Contains(read.Content, "hidden input · 6 characters") ||
				strings.Contains(read.Content, "secret") {
				t.Fatalf("terminal ring redaction result = %q", read.Content)
			}
			if len(read.Segments) != 2 || read.Segments[0].Kind != OutputSegmentBytes ||
				read.Segments[1].Kind != OutputSegmentRedactedInput || read.Segments[1].Characters != 6 {
				t.Fatalf("terminal ring segments = %#v, want output + trusted redacted marker", read.Segments)
			}
			journal.mu.Lock()
			if len(journal.inputs) != 2 || !journal.inputs[1].Redacted || journal.inputs[1].Characters != 6 ||
				len(journal.inputs[1].Content) != 0 {
				journal.mu.Unlock()
				t.Fatalf("journal input metadata = %#v", journal.inputs)
			}
			journal.mu.Unlock()
			if _, err := handle.StopRecording(t.Context(), human); err != nil {
				t.Fatalf("StopRecording() error = %v", err)
			}
			_, recording := journal.snapshot()
			if strings.Contains(string(recording), "secret") {
				t.Fatalf("recording leaked redacted bytes: %q", recording)
			}
			if !bytes.Contains(recording, []byte(`"m",{"characters":6,"kind":"redacted_input"}`)) {
				t.Fatalf("recording lacks trusted redacted marker: %q", recording)
			}
			if got, err := manager.InputRequests(
				t.Context(),
				"workspace-a",
				store.ReadScope{ProfileID: "profile-a"},
				"",
			); err != nil ||
				len(got) != 0 {
				t.Fatalf("pending after answer = %#v error=%v", got, err)
			}
		},
	)

	t.Run(
		"Should preserve rejected and expired outcomes as distinct terminal states [UT-026][IT-013]",
		func(t *testing.T) {
			t.Parallel()
			bus := NewNotifier(nil)
			provided := make(chan Event, 2)
			bus.Observe(func(_ context.Context, event Event) {
				if event.Kind == EventKindInputProvided {
					provided <- event
				}
			})
			manager, starter, _ := newTestManager(
				t,
				DefaultSettings(),
				withShortInputRequestTTL(),
				WithNotifier(bus),
			)
			handle, err := manager.Open(t.Context(), OpenRequest{
				WS: "workspace-a", Shell: "sh", Actor: agent, Capabilities: Capabilities{Interactive: true},
			})
			if err != nil {
				t.Fatalf("Open(agent) error = %v", err)
			}
			receiveStartedProc(t, starter)
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			request := func(reason string) <-chan requestResult {
				result := make(chan requestResult, 1)
				go func() {
					outcome, requestErr := handle.RequestInput(
						t.Context(),
						agent,
						InputRequest{Reason: reason},
					)
					result <- requestResult{outcome: outcome, err: requestErr}
				}()
				return result
			}
			rejectedResult := request("reject")
			pending := waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
			human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
			if err := handle.RejectInput(t.Context(), human, pending[0].ID, "not now"); err != nil {
				t.Fatalf("RejectInput() error = %v", err)
			}
			if result := <-rejectedResult; result.err != nil || result.outcome == nil ||
				result.outcome.Outcome != "rejected" {
				t.Fatalf("rejected request = %#v", result)
			}
			if event := receiveTerminalEvent(t, provided); event.Reason != "not now" ||
				event.DetailValue().Outcome != "rejected" {
				t.Fatalf("rejected event = %#v", event)
			}
			if _, pendingErr := handle.PendingInput(pending[0].ID); !errors.Is(pendingErr, ErrInputResolved) ||
				terminalErrorCode(pendingErr) != "" {
				t.Fatalf("PendingInput(after rejection) error = %v, want untyped resolved conflict", pendingErr)
			}
			expiredResult := request("expire")
			expiredPending := waitForInputRequests(
				t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1,
			)
			expired := <-expiredResult
			if expired.err != nil || expired.outcome == nil || expired.outcome.Outcome != "expired" {
				t.Fatalf("expired request = %#v", expired)
			}
			if _, pendingErr := handle.PendingInput(expiredPending[0].ID); !errors.Is(pendingErr, ErrInputNotFound) ||
				terminalErrorCode(pendingErr) != string(ErrorCodeInputRequestNotFound) {
				t.Fatalf("PendingInput(after expiry) error = %v, want typed not found", pendingErr)
			}
		},
	)

	t.Run(
		"Should enforce terminal and scope caps then reject every archived request exactly once [IT-029][IT-037]",
		func(t *testing.T) {
			t.Parallel()
			settings := DefaultSettings()
			settings.MaxPerWorkspace = 9
			settings.MaxPerDaemon = 9
			bus := NewNotifier(nil)
			provided := make(chan Event, maxInputRequestsPerScope+1)
			bus.Observe(func(_ context.Context, event Event) {
				if event.Kind == EventKindInputProvided {
					provided <- event
				}
			})
			manager, starter, _ := newTestManager(t, settings, WithNotifier(bus))
			type requestResult struct {
				outcome *InputOutcome
				err     error
			}
			results := make(chan requestResult, maxInputRequestsPerScope)
			handles := make([]Handle, 0, 9)
			for index := range 9 {
				owner := agent
				owner.RunID = fmt.Sprintf("run-%d", index)
				handle, err := manager.Open(t.Context(), OpenRequest{
					WS: "workspace-a", Shell: "sh", Actor: owner, Capabilities: Capabilities{Interactive: true},
				})
				if err != nil {
					t.Fatalf("Open(%d) error = %v", index, err)
				}
				receiveStartedProc(t, starter)
				handles = append(handles, handle)
			}
			requestAsync := func(handle Handle) {
				go func() {
					outcome, err := handle.RequestInput(t.Context(), agent, InputRequest{Reason: "confirm"})
					results <- requestResult{outcome: outcome, err: err}
				}()
			}
			for range maxInputRequestsPerTerminal {
				requestAsync(handles[0])
			}
			waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 4)
			if _, err := handles[0].RequestInput(
				t.Context(),
				agent,
				InputRequest{Reason: "fifth"},
			); !errors.Is(
				err,
				ErrInputLimit,
			) {
				t.Fatalf("fifth terminal request error = %v", err)
			}
			for terminalIndex := 1; terminalIndex < 8; terminalIndex++ {
				for range maxInputRequestsPerTerminal {
					requestAsync(handles[terminalIndex])
				}
			}
			waitForInputRequests(
				t,
				manager,
				"workspace-a",
				store.ReadScope{ProfileID: "profile-a"},
				maxInputRequestsPerScope,
			)
			if _, err := handles[8].RequestInput(
				t.Context(),
				agent,
				InputRequest{Reason: "thirty-third"},
			); !errors.Is(
				err,
				ErrInputLimit,
			) {
				t.Fatalf("thirty-third scope request error = %v", err)
			}
			if _, err := manager.InputRequests(
				t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a", AllProfiles: true}, "",
			); err == nil {
				t.Fatal("InputRequests(invalid scope) error = nil")
			}
			if err := manager.ArchiveProfile(t.Context(), "profile-a"); err != nil {
				t.Fatalf("ArchiveProfile() error = %v", err)
			}
			for index := range maxInputRequestsPerScope {
				result := <-results
				if result.err != nil || result.outcome == nil || result.outcome.Outcome != "rejected" {
					t.Fatalf("archived request %d = %#v", index, result)
				}
			}
			if got := len(provided); got != maxInputRequestsPerScope {
				t.Fatalf("input-provided events = %d, want %d", got, maxInputRequestsPerScope)
			}
			if err := manager.ArchiveProfile(t.Context(), "profile-a"); err != nil {
				t.Fatalf("ArchiveProfile(second) error = %v", err)
			}
			if got := len(provided); got != maxInputRequestsPerScope {
				t.Fatalf("input-provided events after second archive = %d, want unchanged", got)
			}
		},
	)

	t.Run("Should fence a recovered runtime generation and let its replacement write [IT-010]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		previous := Actor{
			Kind: ActorKindAgent, ID: "agent-a", ProfileID: "profile-a",
			SessionID: "session-a", RunID: "run-a", Generation: 1,
		}
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: previous, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		proc := receiveStartedProc(t, starter)
		current := previous
		current.Generation = 2
		if got := manager.RuntimeRecovered(t.Context(), "workspace-a", previous, current); got != 1 {
			t.Fatalf("RuntimeRecovered() = %d, want 1", got)
		}
		select {
		case <-proc.done:
			t.Fatal("runtime recovery closed the terminal process")
		default:
		}
		if err := handle.Write(t.Context(), previous, []byte("stale")); !errors.Is(err, ErrGenerationFenced) {
			t.Fatalf("Write(stale generation) error = %v", err)
		}
		if err := handle.Write(t.Context(), current, []byte("current")); err != nil {
			t.Fatalf("Write(replacement generation) error = %v", err)
		}
		if got := proc.inputString(); got != "current" {
			t.Fatalf("terminal input = %q, want current", got)
		}
	})

	t.Run("Should clear the current run provenance and resolve its pending input once [IT-013]", func(t *testing.T) {
		t.Parallel()
		manager, starter, _ := newTestManager(t, DefaultSettings())
		running := Actor{
			Kind: ActorKindAgent, ID: "agent-a", ProfileID: "profile-a",
			SessionID: "session-a", RunID: "run-a", Generation: 3,
		}
		handle, err := manager.Open(t.Context(), OpenRequest{
			WS: "workspace-a", Shell: "sh", Actor: running, Capabilities: Capabilities{Interactive: true},
		})
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		receiveStartedProc(t, starter)
		outcome := make(chan *InputOutcome, 1)
		go func() {
			resolved, requestErr := handle.RequestInput(t.Context(), running, InputRequest{Reason: "confirm"})
			if requestErr != nil {
				outcome <- nil
				return
			}
			outcome <- resolved
		}()
		waitForInputRequests(t, manager, "workspace-a", store.ReadScope{ProfileID: "profile-a"}, 1)
		if got := manager.SessionRunEnded(
			t.Context(), "workspace-a", "profile-a", "session-a", "run-a", 3,
		); got != 1 {
			t.Fatalf("SessionRunEnded() = %d, want 1", got)
		}
		resolved := <-outcome
		if resolved == nil || resolved.Outcome != "superseded" {
			t.Fatalf("run-ended input outcome = %#v", resolved)
		}
		peer := Actor{
			Kind: ActorKindAgent, ID: "agent-peer", ProfileID: "profile-a",
			SessionID: "session-b", RunID: "run-b", Generation: 1,
		}
		if err := handle.Write(t.Context(), peer, []byte("peer")); err != nil {
			t.Fatalf("Write(peer after run end) error = %v", err)
		}
		if got := manager.SessionRunEnded(
			t.Context(), "workspace-a", "profile-a", "session-a", "run-a", 3,
		); got != 0 {
			t.Fatalf("SessionRunEnded(second) = %d, want 0", got)
		}
	})
}

// TestTerminalWatch covers the facts that the daemon reads from a live terminal without a caller:
// the foreground program, and a program that waits for the operator.
func TestTerminalWatch(t *testing.T) {
	t.Parallel()
	human := Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: "profile-a"}
	scope := store.ReadScope{ProfileID: "profile-a"}
	setup := func(t *testing.T) (*Service, *session, *fakeProc, *testClock, chan Event) {
		t.Helper()
		clock, bus, events := newTestClock(), NewNotifier(nil), make(chan Event, 32)
		bus.Observe(func(_ context.Context, event Event) {
			if event.Kind == EventKindActivityChanged || event.Kind == EventKindInputRequested {
				events <- event
			}
		})
		manager, starter, _ := newTestManager(
			t, DefaultSettings(), WithClock(clock.Now), WithNotifier(bus), withTestSessionHome("session-root", nil),
			WithProfileNameResolver(profileNameMap{"profile-a": "marketing"}),
		)
		manager.inspectProcess = func(pid int) (procutil.ScannedProcess, error) {
			names := map[int]string{42: "vim", 43: "/usr/bin/node"}
			return procutil.ScannedProcess{PID: pid, KernelName: names[pid], StartedAt: time.Unix(int64(pid), 0)}, nil
		}
		target, proc := openAgentShell(t, manager, starter)
		return manager, target, proc, clock, events
	}
	tick := func(t *testing.T, manager *Service, clock *testClock, step time.Duration) {
		t.Helper()
		clock.advance(step)
		manager.watchTerminals(t.Context(), nil)
	}
	noEvent := func(t *testing.T, events chan Event) {
		t.Helper()
		select {
		case event := <-events:
			t.Fatalf("unexpected event %+v", event)
		default:
		}
	}
	// detectHidden leaves one detected request for a hidden prompt.
	detectHidden := func(
		t *testing.T, manager *Service, target *session, proc *fakeProc, clock *testClock,
	) PendingInputRequest {
		t.Helper()
		proc.setForeground(42)
		proc.hideInputEcho()
		emitPrompt(t, target, proc, "\r\nPassword: ", "Password:")
		tick(t, manager, clock, hiddenPromptQuiet)
		waitForInputRequests(t, manager, "workspace-a", scope, 0)
		tick(t, manager, clock, hiddenPromptQuiet)
		return waitForInputRequests(t, manager, "workspace-a", scope, 1)[0]
	}

	t.Run("Should publish the foreground program only when it changes", func(t *testing.T) {
		t.Parallel()
		manager, target, proc, clock, events := setup(t)
		tick(t, manager, clock, activityWatchPeriod)
		noEvent(t, events)
		for _, step := range []struct {
			group   int
			command string
		}{{42, "vim"}, {43, "node"}, {0, ""}} {
			proc.setForeground(step.group)
			tick(t, manager, clock, activityWatchPeriod)
			event := receiveTerminalEvent(t, events)
			if event.Kind != EventKindActivityChanged || event.Info == nil || event.ProfileName != "marketing" ||
				event.TerminalID != target.Info().ID {
				t.Fatalf("event = %+v, want a complete activity event", event)
			}
			for source, foreground := range map[string]*Foreground{
				"event": event.Info.Foreground, "info": target.Info().Foreground,
			} {
				if step.command == "" {
					if foreground != nil {
						t.Fatalf("%s foreground = %+v, want none", source, foreground)
					}
					continue
				}
				want := Foreground{Command: step.command, StartedAt: time.Unix(int64(step.group), 0).UTC()}
				if foreground == nil || *foreground != want {
					t.Fatalf("%s foreground = %+v, want %+v", source, foreground, want)
				}
			}
			proc.failTerminalState(errors.New("read failed"))
			tick(t, manager, clock, activityWatchPeriod)
			proc.failTerminalState(nil)
			tick(t, manager, clock, activityWatchPeriod)
			noEvent(t, events)
		}
	})

	// IT-008. The receipt follows bytes written, even when the request disappears.
	for _, tc := range []struct {
		name  string
		count int
		want  credential.ReceiptOutcome
	}{
		{"Should release the claim after zero bytes", 0, credential.NotStarted},
		{"Should consume the claim after a partial answer", 2, credential.Delivered},
		{"Should consume the claim after a lost resolution", -1, credential.Delivered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, target, proc, clock, _ := setup(t)
			lease := &terminalLeaseStub{manager: m, binding: credential.Binding{Prompt: true}}
			if err := WithCredentialLeaser(lease)(m); err != nil {
				t.Fatal(err)
			}
			req := detectHidden(t, m, target, proc, clock)
			ref := credential.Ref("op://test/login/password")
			answer := func() error {
				_, err := target.AnswerInput(t.Context(), testAgentActor(), req.ID, InputAnswer{Credential: &ref})
				return err
			}
			var err error
			switch tc.count {
			case 0:
				proc.blockWrites(nil, nil, io.ErrClosedPipe)
				err = answer()
			case 2:
				proc.failNextWriteAfter(tc.count, io.ErrClosedPipe)
				err = answer()
			default:
				started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
				proc.blockWrites(started, release, nil)
				go func() { done <- answer() }()
				<-started
				lost := InputOutcome{Outcome: InputResolutionOutcomeSuperseded, Redacted: true}
				m.inputs.mu.Lock()
				pending := m.inputs.resolveLocked(m.inputs.pending[req.ID], lost, testAgentActor(), "")
				m.inputs.mu.Unlock()
				m.inputs.finishResolution(pending, lost)
				close(release)
				err = <-done
			}
			if err == nil || lease.receipt.Outcome != tc.want {
				t.Fatalf("unexpected receipt %q", lease.receipt.Outcome)
			}
			if tc.count < 0 && proc.inputString() != lease.Values()[0].Value.Reveal()+"\n" {
				t.Fatal("lost resolution did not follow a full write")
			}
		})
	}
	t.Run("Should reject a credential for a visible question", func(t *testing.T) {
		t.Parallel()
		m, target, proc, clock, _ := setup(t)
		proc.setForeground(42)
		emitPrompt(t, target, proc, "\r\nOverwrite the file? [y/N] ", "Overwrite the file? [y/N]")
		tick(t, m, clock, visiblePromptQuiet)
		m.SessionRunEnded(t.Context(), "workspace-a", "profile-a", "session-child", "run-a", 1)
		tick(t, m, clock, activityWatchPeriod)
		req := waitForInputRequests(t, m, "workspace-a", scope, 1)[0]
		ref := credential.Ref("op://test/login/password")
		_, err := target.AnswerInput(t.Context(), testAgentActor(), req.ID, InputAnswer{Credential: &ref})
		if !errors.Is(err, credential.ErrPromptVisible) || proc.inputString() != "" {
			t.Fatal("visible prompt accepted a credential")
		}
	})

	t.Run("Should ask again after a wrong hidden answer", func(t *testing.T) {
		t.Parallel()
		manager, target, proc, clock, events := setup(t)
		first := detectHidden(t, manager, target, proc, clock)
		if first.Source != InputSourceDetected || !first.Redacted || first.PromptExcerpt != "Password:" ||
			first.ExpiresAt != nil || first.SessionID != "session-child" || first.HomeSessionID != "session-root" {
			t.Fatalf("detected request = %+v, want a hidden prompt of session-child", first)
		}
		if event := receiveTerminalEvent(t, events); event.Kind != EventKindActivityChanged {
			t.Fatalf("first event = %+v, want the foreground program", event)
		}
		asked := receiveTerminalEvent(t, events)
		if asked.Kind != EventKindInputRequested || asked.Detail == nil || asked.Detail.RequestID != first.ID ||
			!asked.Detail.Redacted {
			t.Fatalf("second event = %+v, want one input request", asked)
		}
		tick(t, manager, clock, time.Minute)
		noEvent(t, events)

		answer, err := target.AnswerInput(t.Context(), human, first.ID, InputAnswer{Input: []byte("wrong-secret")})
		if err != nil || answer.Outcome != InputResolutionOutcomeAnswered {
			t.Fatalf("AnswerInput() = %+v, %v, want answered", answer, err)
		}
		if got := proc.inputString(); got != "wrong-secret\n" {
			t.Fatalf("delivered input = %q", got)
		}
		for range 3 {
			tick(t, manager, clock, time.Minute)
		}
		waitForInputRequests(t, manager, "workspace-a", scope, 0)

		second := detectHidden(t, manager, target, proc, clock)
		if second.ID == first.ID || second.Source != InputSourceDetected {
			t.Fatalf("second request = %+v, want a new detected request", second)
		}
		resolved, err := manager.ResolvedInputRequests(t.Context(), "workspace-a", scope, "")
		if err != nil {
			t.Fatalf("ResolvedInputRequests() error = %v", err)
		}
		encoded, err := json.Marshal(map[string]any{"resolved": resolved, "pending": second, "event": asked})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(encoded, []byte("wrong-secret")) {
			t.Fatalf("hidden answer leaked into %s", encoded)
		}
	})

	t.Run("Should interrupt the program when the operator rejects a detected prompt", func(t *testing.T) {
		t.Parallel()
		manager, target, proc, clock, _ := setup(t)
		request := detectHidden(t, manager, target, proc, clock)
		if err := target.RejectInput(t.Context(), human, request.ID, "not now"); err != nil {
			t.Fatalf("RejectInput() error = %v", err)
		}
		if got := proc.inputString(); got != "\x03" {
			t.Fatalf("delivered input = %q, want one interrupt", got)
		}
		for range 3 {
			tick(t, manager, clock, time.Minute)
		}
		waitForInputRequests(t, manager, "workspace-a", scope, 0)
	})

	t.Run("Should let an agent request replace a detected request", func(t *testing.T) {
		t.Parallel()
		manager, target, proc, clock, _ := setup(t)
		detected := detectHidden(t, manager, target, proc, clock)
		requestCtx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := target.RequestInput(requestCtx, testAgentActor(), InputRequest{Reason: "password", Redact: true})
			done <- err
		}()
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, err := target.PendingInput(detected.ID)
			if errors.Is(err, ErrInputSuperseded) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("PendingInput(detected) error = %v, want superseded", err)
			}
			time.Sleep(time.Millisecond)
		}
		pending := waitForInputRequests(t, manager, "workspace-a", scope, 1)[0]
		if pending.Source != InputSourceAgent || pending.ExpiresAt == nil || pending.SessionID != "session-child" ||
			pending.HomeSessionID != "session-root" {
			t.Fatalf("pending request = %+v, want the agent request with an expiry", pending)
		}
		for range 3 {
			tick(t, manager, clock, time.Second)
		}
		if again := waitForInputRequests(t, manager, "workspace-a", scope, 1)[0]; again.ID != pending.ID {
			t.Fatalf("pending request = %+v, want only %q", again, pending.ID)
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("RequestInput() error = %v, want canceled", err)
		}
	})

	t.Run("Should withdraw a detected request when the program stops waiting", func(t *testing.T) {
		t.Parallel()
		for name, stop := range map[string]func(*testing.T, *session, *fakeProc){
			"echo returns":        func(_ *testing.T, _ *session, proc *fakeProc) { proc.showInputEcho() },
			"the program ends":    func(_ *testing.T, _ *session, proc *fakeProc) { proc.setForeground(0) },
			"another one follows": func(_ *testing.T, _ *session, proc *fakeProc) { proc.setForeground(43) },
			"the program asks a second question": func(t *testing.T, target *session, proc *fakeProc) {
				emitPrompt(t, target, proc, "\r\nToken: ", "Token:")
			},
		} {
			t.Run("Should withdraw it when "+name, func(t *testing.T) {
				t.Parallel()
				manager, target, proc, clock, _ := setup(t)
				request := detectHidden(t, manager, target, proc, clock)
				stop(t, target, proc)
				tick(t, manager, clock, activityWatchPeriod)
				waitForInputRequests(t, manager, "workspace-a", scope, 0)
				if _, err := target.PendingInput(request.ID); !errors.Is(err, ErrInputSuperseded) {
					t.Fatalf("PendingInput() error = %v, want superseded", err)
				}
			})
		}
	})

	t.Run("Should send nothing when the prompt ended before its answer", func(t *testing.T) {
		t.Parallel()
		// The line editor of a shell also has no echo, so an answer that arrives late would run there.
		atShell := func(_ *testing.T, _ *session, proc *fakeProc) {
			proc.setForeground(0)
			proc.startLineEditing()
		}
		atProgram := func(_ *testing.T, _ *session, proc *fakeProc) { proc.setForeground(43) }
		// The first hidden read timed out, and the same program reads another credential.
		atSecondPrompt := func(t *testing.T, target *session, proc *fakeProc) {
			emitPrompt(t, target, proc, "\r\nToken: ", "Token:")
		}
		answer := func(ctx context.Context, target *session, id InputRequestID) error {
			_, err := target.AnswerInput(ctx, human, id, InputAnswer{Input: []byte("late-secret")})
			return err
		}
		reject := func(ctx context.Context, target *session, id InputRequestID) error {
			return target.RejectInput(ctx, human, id, "")
		}
		for name, tc := range map[string]struct {
			end     func(*testing.T, *session, *fakeProc)
			resolve func(context.Context, *session, InputRequestID) error
		}{
			"an answer finds the shell":           {atShell, answer},
			"an answer finds another program":     {atProgram, answer},
			"an answer finds a second question":   {atSecondPrompt, answer},
			"a rejection finds the shell":         {atShell, reject},
			"a rejection finds another program":   {atProgram, reject},
			"a rejection finds a second question": {atSecondPrompt, reject},
			"the shell takes the terminal itself": {
				func(_ *testing.T, _ *session, proc *fakeProc) { proc.startLineEditing() }, answer,
			},
		} {
			t.Run("Should send nothing when "+name, func(t *testing.T) {
				t.Parallel()
				manager, target, proc, clock, _ := setup(t)
				request := detectHidden(t, manager, target, proc, clock)
				tc.end(t, target, proc)
				if err := tc.resolve(t.Context(), target, request.ID); !errors.Is(err, ErrInputSuperseded) {
					t.Fatalf("error = %v, want superseded", err)
				}
				if got := proc.inputString(); got != "" {
					t.Fatalf("delivered input = %q, want none", got)
				}
				waitForInputRequests(t, manager, "workspace-a", scope, 0)
			})
		}

		t.Run("Should send nothing when the prompt ends while the answer waits its turn", func(t *testing.T) {
			t.Parallel()
			manager, target, proc, clock, _ := setup(t)
			request := detectHidden(t, manager, target, proc, clock)
			target.inputMu.Lock()
			done := make(chan error, 1)
			go func() { done <- answer(t.Context(), target, request.ID) }()
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := target.PendingInput(request.ID); err != nil {
					break
				}
				if time.Now().After(deadline) {
					target.inputMu.Unlock()
					t.Fatal("the answer did not claim its request")
				}
				time.Sleep(time.Millisecond)
			}
			proc.setForeground(0)
			tick(t, manager, clock, activityWatchPeriod)
			// The same program asks a second question. The first answer does not belong to it.
			proc.setForeground(42)
			target.inputMu.Unlock()
			if err := <-done; !errors.Is(err, ErrInputSuperseded) {
				t.Fatalf("AnswerInput() error = %v, want superseded", err)
			}
			if got := proc.inputString(); got != "" {
				t.Fatalf("delivered input = %q, want none", got)
			}
		})
	})

	t.Run("Should ask for a visible prompt only when the line reads like a question", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			line string
			want bool
		}{
			{"Overwrite the file? [y/N]", true},
			{"Are you sure you want to continue connecting (yes/no/[fingerprint])?", true},
			{"Username for 'https://github.com':", true},
			{"Press any key to continue . . .", true},
			{"Listening on http://localhost:3000", false},
			{"Compiling 12 of 40", false},
		} {
			t.Run(tc.line, func(t *testing.T) {
				t.Parallel()
				manager, target, proc, clock, _ := setup(t)
				proc.setForeground(42)
				emitPrompt(t, target, proc, "\r\n"+tc.line+" ", tc.line)
				tick(t, manager, clock, visiblePromptQuiet)
				waitForInputRequests(t, manager, "workspace-a", scope, 0)
				manager.SessionRunEnded(t.Context(), "workspace-a", "profile-a", "session-child", "run-a", 1)
				tick(t, manager, clock, activityWatchPeriod)
				if !tc.want {
					waitForInputRequests(t, manager, "workspace-a", scope, 0)
					return
				}
				request := waitForInputRequests(t, manager, "workspace-a", scope, 1)[0]
				if request.Redacted || request.PromptExcerpt != tc.line || request.Source != InputSourceDetected {
					t.Fatalf("request = %+v, want the visible prompt %q", request, tc.line)
				}
			})
		}
	})

	t.Run("Should never ask for the terminal of a human", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		manager, starter, _ := newTestManager(t, DefaultSettings(), WithClock(clock.Now))
		target, proc := openTestTerminal(t, manager, "workspace-a", "profile-a").(*session), starter.latest()
		proc.setForeground(42)
		proc.hideInputEcho()
		emitPrompt(t, target, proc, "Password: ", "Password:")
		for range 4 {
			tick(t, manager, clock, time.Minute)
		}
		waitForInputRequests(t, manager, "workspace-a", scope, 0)
	})
}

// TestTerminalWatchAllocations is not parallel, because testing.AllocsPerRun counts every goroutine.
func TestTerminalWatchAllocations(t *testing.T) {
	manager, starter, _ := newTestManager(t, DefaultSettings())
	manager.inspectProcess = func(pid int) (procutil.ScannedProcess, error) {
		return procutil.ScannedProcess{PID: pid, KernelName: "node"}, nil
	}
	target, proc := openAgentShell(t, manager, starter)
	manager.SessionRunEnded(t.Context(), "workspace-a", "profile-a", "session-child", "run-a", 1)
	proc.setForeground(42)
	emitPrompt(t, target, proc, "Listening on port 3000", "Listening on port 3000")
	target.mu.Lock()
	target.outputAt = manager.now().Add(-time.Minute)
	target.mu.Unlock()
	items := manager.watchTerminals(t.Context(), nil)
	if allocations := testing.AllocsPerRun(100, func() {
		items = manager.watchTerminals(t.Context(), items)
	}); allocations != 0 {
		t.Fatalf("allocations per unchanged tick = %v, want 0", allocations)
	}
}

func waitForInputRequests(
	t *testing.T,
	manager *Service,
	workspaceID string,
	scope store.ReadScope,
	want int,
) []PendingInputRequest {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		items, err := manager.InputRequests(t.Context(), workspaceID, scope, "")
		if err != nil {
			t.Fatalf("InputRequests() error = %v", err)
		}
		if len(items) == want {
			return items
		}
		select {
		case <-deadline.C:
			t.Fatalf("InputRequests() count = %d, want %d", len(items), want)
			return nil
		case <-ticker.C:
		}
	}
}

func waitForTailContent(t *testing.T, handle Handle, want string) *ReadResult {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		result, err := handle.Screen(t.Context(), ReadOptions{View: "tail"})
		if err != nil {
			t.Fatalf("Screen(tail) error = %v", err)
		}
		if strings.Contains(result.Content, want) {
			return result
		}
		select {
		case <-deadline.C:
			t.Fatalf("terminal tail = %q, want content %q", result.Content, want)
			return nil
		case <-ticker.C:
		}
	}
}

func receiveTerminalEvent(t *testing.T, events <-chan Event) Event {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for terminal event")
		return Event{}
	}
}

type missingRootResolver struct{}

func (missingRootResolver) Resolve(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
}

func waitForInput(t *testing.T, proc *fakeProc, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for proc.inputString() != want {
		if time.Now().After(deadline) {
			t.Fatalf("input = %q, want %q", proc.inputString(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type terminalLeaseStub struct {
	started  bool
	finishes int
	manager  *Service
	binding  credential.Binding
	once     string
	receipt  credential.Receipt
}

func (l *terminalLeaseStub) ResolveUse(
	ctx context.Context,
	c credential.Caller,
	d credential.Destination,
	_ []credential.FieldBinding,
) (credential.Use, []credential.Field, credential.Prompt, error) {
	var prompt credential.Prompt
	var err error
	if d.TerminalID != "" {
		prompt, err = l.manager.CredentialPrompt(ctx, c, d.TerminalID)
	}
	return credential.Use{
		SessionID: c.SessionID,
		Terminal:  d.TerminalID,
		Input:     prompt.InputRequestID,
	}, nil, prompt, err
}
func (l *terminalLeaseStub) Lease(_ context.Context, use credential.Use) (credential.Lease, error) {
	if l.once != "" && l.once != use.Input {
		return nil, credential.ErrUseMismatch
	}
	return l, nil
}
func (l *terminalLeaseStub) Values() []credential.BoundSecret {
	code := "714803"
	if l.started {
		code = "129406"
	}
	return []credential.BoundSecret{{Binding: l.binding, Value: credential.NewSecret(code)}}
}
func (l *terminalLeaseStub) MarkStdinIncomplete(context.Context, string) error {
	l.receipt.ErrorCode = "credential_stdin_incomplete"
	return nil
}
func (l *terminalLeaseStub) Start(context.Context) error {
	l.started = true
	return nil
}
func (l *terminalLeaseStub) Finish(_ context.Context, r credential.Receipt) error {
	l.finishes++
	l.receipt = r
	return nil
}

// IT-008. The second prompt has a new identity even in the same foreground process.
func TestCredentialPromptIdentity(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX termios")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	bus := NewNotifier(nil)
	prompts := make(chan InputRequestID, 4)
	bus.Observe(func(_ context.Context, e Event) {
		if e.Kind == EventKindInputRequested && e.Detail != nil && e.Detail.Redacted {
			prompts <- e.Detail.RequestID
		}
	})
	next := func() InputRequestID {
		select {
		case id := <-prompts:
			return id
		case <-ctx.Done():
			t.Fatal("no hidden prompt")
			return ""
		}
	}
	l := &terminalLeaseStub{binding: credential.Binding{Prompt: true}}
	m, _, _ := newTestManager(
		t,
		DefaultSettings(),
		WithPTY(terminalpty.New()),
		WithCredentialLeaser(l),
		WithNotifier(bus),
	)
	l.manager = m
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	actor := testAgentActor()
	result, err := m.Exec(
		ctx,
		ExecRequest{
			WS:       "workspace-a",
			Actor:    actor,
			Approval: "approved_once",
			Visible:  true,
			YieldMs:  250,
			Command:  "/bin/sh",
			Args: []string{
				"-c",
				"stty -echo; printf 'Password: '; IFS= read -r a; test -n \"$a\" || exit 1; printf '\\nPassword: '; IFS= read -r b; stty echo; test \"$a\" = \"$b\"",
			},
		},
	)
	if err != nil || result.TerminalID == nil {
		t.Fatalf("start PTY: %v", err)
	}
	h, err := m.Handle(ctx, "workspace-a", actor.ProfileID, *result.TerminalID)
	if err != nil {
		t.Fatal(err)
	}
	ref := credential.Ref("op://test/login/password")
	answer := InputAnswer{Credential: &ref}
	first := next()
	peer := actor
	peer.SessionID = "other"
	if _, err := h.AnswerInput(ctx, peer, first, answer); !errors.Is(err, credential.ErrPromptMissing) {
		t.Fatal("peer saw a prompt")
	}
	l.once = string(first)
	if out, err := h.AnswerInput(
		ctx,
		actor,
		first,
		answer,
	); err != nil || !out.Redacted || out.DeliveredBytes != 0 ||
		out.Length != 0 {
		t.Fatalf("first delivery: %v", err)
	}
	second := next()
	if _, err := h.AnswerInput(ctx, actor, second, answer); !errors.Is(err, credential.ErrUseMismatch) {
		t.Fatal("reused a prompt approval")
	}
	l.once = ""
	if _, err := h.AnswerInput(ctx, actor, "", answer); err != nil || l.receipt.Outcome != credential.Delivered {
		t.Fatalf("session delivery: %v", err)
	}
	exited, err := h.Wait(ctx, WaitCondition{Until: "exit"})
	if err != nil || exited.ExitCode == nil || *exited.ExitCode != 0 {
		t.Fatal("the PTY did not receive both answers")
	}
}

type blockedCredentialPipe struct {
	*fakeProc
	unblock func()
}

func (p *blockedCredentialPipe) CloseInput() error { p.unblock(); return nil }

func TestCredentialProcessDelivery(t *testing.T) {
	t.Parallel()
	t.Run("Should restrict operator credentials to the original command scope", func(t *testing.T) {
		t.Parallel()
		row := pendingTerminal(time.Now())
		row.SessionID, row.OwnerKind, row.OwnerRef = "session-a", sessionOwnerKind, "session-a"
		row.Relaunch = nil
		m, starter, root := newTestManager(t, DefaultSettings(), WithRelaunchPolicy(
			func(context.Context, RunRef, string) (RelaunchAuthority, error) {
				return RelaunchAuthority{Agent: "agent-a", Allowed: true}, nil
			}))
		row.Cwd = root
		req := ExecRequest{
			WS:      row.WorkspaceID,
			Cwd:     root,
			Command: "serve",
			Actor: Actor{
				Kind:      ActorKindHuman,
				ID:        OperatorActorID,
				ProfileID: row.ProfileID,
				SessionID: row.SessionID,
			},
			Credentials: []credential.FieldBinding{{Ref: "op://test/login/password", Env: "KEY"}},
		}
		if _, err := m.Exec(
			t.Context(),
			req,
		); !errors.Is(err, credential.ErrSessionRequired) ||
			starter.starts.Load() != 0 {
			t.Fatalf("direct operator exec = %v", err)
		}
		req.previous = &row
		req.Actor.SessionID = ""
		for _, change := range []func(*ExecRequest){
			func(r *ExecRequest) { r.WS = "other" },
			func(r *ExecRequest) { r.Actor.ProfileID = "other" },
			func(r *ExecRequest) { r.Actor.ID = "device" },
			func(r *ExecRequest) { r.Worktree = "other" },
			func(r *ExecRequest) { r.previous.SessionID = "other" },
		} {
			altered, previous := req, row
			altered.previous = &previous
			change(&altered)
			if _, err := m.commandOwner(t.Context(), altered); !errors.Is(err, credential.ErrOwnerUnavailable) {
				t.Fatalf("changed owner scope = %v", err)
			}
		}
		req.Credentials[0].Env, req.Credentials[0].Stdin = "", true
		if _, err := m.commandOwner(t.Context(), req); !errors.Is(err, credential.ErrBindingInvalid) {
			t.Fatalf("operator stdin = %v", err)
		}
	})
	// An idle credential drain is complete even when another phase has used the caller budget.
	t.Run("Should complete an idle credential drain with an expired context", func(t *testing.T) {
		t.Parallel()
		m, _, _ := newTestManager(t, DefaultSettings())
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := m.WaitCredentialDeliveries(ctx); err != nil {
			t.Fatalf("idle credential drain: %v", err)
		}
	})
	t.Run("Should wait for a refreshed lease before shutdown and refuse additional deliveries", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			l := &terminalLeaseStub{binding: credential.Binding{Env: "KEY"}}
			m, _, root := newTestManager(t, DefaultSettings(), WithCredentialLeaser(l))
			spec := ProcSpec{Argv: []string{"sh"}, Cwd: root, Env: map[string]string{}}
			req := ExecRequest{
				Actor:       testAgentActor(),
				WS:          "workspace-a",
				Credentials: []credential.FieldBinding{{Ref: "op://test/login/password", Env: "KEY"}},
			}
			d, err := m.prepareCredentials(t.Context(), req, "term-1", &spec)
			if err != nil {
				t.Fatal(err)
			}
			defer d.filter.close()
			stopped := make(chan error, 1)
			go func() { stopped <- m.Shutdown(t.Context()) }()
			synctest.Wait()
			if len(stopped) != 0 {
				t.Error("drain returned before Finish")
			}
			if spec.Env["KEY"] != "129406" || d.filter.field(spec.Env["KEY"]) != "[REDACTED]" {
				t.Error("delivery or filter used a stale value")
			}
			if second, err := m.prepareCredentials(t.Context(), req, "term-2", &spec); err == nil {
				second.finish(t.Context(), m, "")
				second.filter.close()
				t.Error("admitted a lease during shutdown")
			}
			d.finish(t.Context(), m, "")
			if err := <-stopped; err != nil || l.finishes != 1 || l.receipt.Outcome != credential.NotStarted {
				t.Fatalf("shutdown did not join exactly one receipt: %v", err)
			}
		})
	})
	for _, tc := range []struct {
		name     string
		shutdown bool
	}{
		{name: "Should close blocked stdin after thirty seconds"},
		{name: "Should close blocked stdin during shutdown", shutdown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				l := &terminalLeaseStub{}
				m, _, _ := newTestManager(t, DefaultSettings(), WithCredentialLeaser(l))
				started, release := make(chan struct{}), make(chan struct{})
				p := &blockedCredentialPipe{
					fakeProc: newFakeProc(1002),
					unblock:  sync.OnceFunc(func() { close(release) }),
				}
				p.blockWrites(started, release, io.ErrClosedPipe)
				item := &session{
					ctx:     t.Context(),
					manager: m,
					proc:    p,
					stdin: &credentialDelivery{
						lease:     l,
						lifecycle: m.credentialCtx,
						input:     l.Values()[0].Value,
						receipt:   credential.Receipt{Outcome: credential.Delivered},
					},
				}
				m.mu.Lock()
				m.retainCredentialUseLocked()
				m.mu.Unlock()
				item.stdin.finish(t.Context(), m, "")
				// Read the receipt before the writer starts. The writer changes it after the timeout.
				if l.receipt.Outcome != credential.Delivered || l.receipt.ErrorCode != "" {
					t.Fatal("blocked stdin deferred the delivery receipt")
				}
				done := item.startCredentialInput()
				<-started
				if tc.shutdown {
					start := time.Now()
					if err := m.Shutdown(t.Context()); err != nil {
						t.Fatal(err)
					}
					if time.Since(start) != 0 {
						t.Fatal("shutdown waited for the stdin delivery timeout")
					}
				} else {
					time.Sleep(30*time.Second - time.Millisecond)
					select {
					case <-done:
						t.Fatal("early stdin close")
					default:
					}
					time.Sleep(time.Millisecond)
				}
				synctest.Wait()
				select {
				case <-done:
				default:
					t.Fatal("stdin writer did not stop")
				}
				if l.finishes != 1 || l.receipt.Outcome != credential.Delivered ||
					l.receipt.ErrorCode != "credential_stdin_incomplete" {
					t.Fatal("missing incomplete stdin receipt")
				}
				if err := p.Close(); err != nil {
					t.Fatal(err)
				}
			})
		})
	}

	t.Run("Should distinguish creation from a preflight failure and an unknown outcome", func(t *testing.T) {
		t.Parallel()
		m, _, _ := newTestManager(t, DefaultSettings())
		_, err := terminalpty.New().Start(t.Context(), ProcSpec{Mode: terminalpty.ModePipe})
		if fact, ok := errors.AsType[*terminalpty.StartError](err); !ok || fact.Started {
			t.Fatal("missing preflight fact")
		}
		for _, tc := range []struct {
			failure error
			want    credential.ReceiptOutcome
		}{
			{err, credential.NotStarted},
			{fmt.Errorf("observe: %w", &terminalpty.StartError{Started: true, Err: io.ErrUnexpectedEOF}), credential.Delivered},
			{io.ErrUnexpectedEOF, credential.Unknown},
		} {
			l := &terminalLeaseStub{}
			d := &credentialDelivery{lease: l, filter: &credentialFilter{}}
			d.startFailure(t.Context(), m, tc.failure)
			if l.receipt.Outcome != tc.want || l.receipt.ErrorCode == "" {
				t.Fatalf("receipt = %q, want %q", l.receipt.Outcome, tc.want)
			}
		}
	})
	t.Run("Should consume the approval if registration fails after creation", func(t *testing.T) {
		t.Parallel()
		l := &terminalLeaseStub{binding: credential.Binding{Env: "KEY"}}
		m, starter, _ := newTestManager(t, DefaultSettings(), WithCredentialLeaser(l))
		failure := errors.New("registration failed")
		m.registerProcess = func(context.Context, toolruntime.RegisterConfig) (processCheckpoint, error) { return nil, failure }
		_, err := m.Exec(
			t.Context(),
			ExecRequest{
				WS:          "workspace-a",
				Actor:       testAgentActor(),
				Approval:    "approved_once",
				Command:     "sh",
				Credentials: []credential.FieldBinding{{Ref: "op://test/login/password", Env: "KEY"}},
			},
		)
		if !errors.Is(err, failure) || l.receipt.Outcome != credential.Delivered ||
			starter.latest().spec.Env["KEY"] != l.Values()[0].Value.Reveal() {
			t.Fatal("incorrect delivery after process creation")
		}
	})
	t.Run("Should refuse reserved names and conflicting destinations", func(t *testing.T) {
		t.Parallel()
		for _, key := range []string{"PATH", "HOME", "SHELL", "BROWSER", "LD_A", "DYLD_A", "COMPOZY_A", "9VAR", "A=B", "EXISTING"} {
			req := ExecRequest{
				Env:         map[string]string{"EXISTING": "plain"},
				Credentials: []credential.FieldBinding{{Env: key, Ref: "op://test/login/password"}},
			}
			if !errors.Is(validateCredentialBindings(req), credential.ErrBindingInvalid) {
				t.Errorf("accepted %q", key)
			}
		}
		req := ExecRequest{
			Env:         map[string]string{"Key": "plain"},
			Credentials: []credential.FieldBinding{{Env: "KEY", Ref: "op://test/login/password"}},
		}
		if (validateCredentialBindings(req) != nil) != (runtime.GOOS == "windows") {
			t.Fatal("incorrect platform comparison")
		}
	})
}

func TestInspectionCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should accept each read shape and reject unknown flags", func(t *testing.T) {
		t.Parallel()
		commands := []string{
			"ls -lah",
			"pwd",
			"cat -n README.md",
			"head -n 20",
			"head --lines=20 file",
			"tail --lines=20 file",
			"rg --max-count=5 needle",
			"git log --max-count=5",
			"git diff --unified=3",
			"tail -10",
			"wc -l",
			"stat README.md",
			"file README.md",
			"which git",
			"tree -L 2",
			"rg -n needle src",
			"rg --glob=*.go -tgo -e -foo src",
			"find . -mtime -7",
			"cut -d: -f1",
			"sort -k2 -t:",
			"git blame -L1,10 main.go",
			"gh pr view https://github.com/team/repo/pull/2 --json=number,title",
			"gh pr view 2 --json title --jq .title",
			"go version",
			"grep -ri needle src",
			"find . -type f -name *.go",
			"jq -r .name package.json",
			"sort -u",
			"uniq -c",
			"cut -d , -f 1",
			"git status --short",
			"git diff --cached",
			"git log --oneline -n 3",
			"git show HEAD",
			"git branch --list",
			"git rev-parse --show-toplevel",
			"git blame README.md",
			"git ls-files --cached",
			"git --version",
			"node --version",
		}
		for _, noun := range []string{"pr", "issue", "run"} {
			for _, verb := range []string{"view", "list", "status"} {
				commands = append(commands, "gh "+noun+" "+verb)
			}
		}
		for _, command := range commands {
			argv := strings.Fields(command)
			if !inspectionShape(argv[0], argv, nil) || inspectionShape(argv[0], append(argv, "--unrecognized"), nil) {
				t.Errorf("unexpected flag policy for %q", command)
			}
		}
	})
	t.Run("Should reject actions and match only one exact project pattern", func(t *testing.T) {
		t.Parallel()
		patterns := [][]string{{"make", "-n", "*"}}
		if !inspectionShape("make", []string{"make", "-n", "docs"}, patterns) {
			t.Fatal("project pattern did not match")
		}
		for _, command := range []string{
			"make docs", "make -n docs extra", "make -n --eval=run", "rg --pre run needle", "rg -g -- --pre run",
			"sort -rt / file", "head --lines=", "tail --lines=abc", "git log --max-count=5x", "git diff --unified=-2",
			"rg --glob", "grep -e", "cut -d", "sort -k", "find . -mtime -7 -delete", "git blame -L", "gh issue list --repo", "go version -m file",
			"find . -delete", "find . -exec run", "find . -- -delete", "jq -f script", "sort -o target", "uniq src dst", "tree -o file",
			"git branch new", "git branch --list -D main", "git diff --output=file", "git -c diff.external=run diff", "gh pr merge", "gh issue view --web", "gh pr view --jq",
		} {
			argv := strings.Fields(command)
			if inspectionShape(argv[0], argv, patterns) {
				t.Errorf("accepted %q", command)
			}
		}
	})
	t.Run("Should accept specific operator commands without expanding their verbs", func(t *testing.T) {
		t.Parallel()
		patterns := [][]string{
			{"git", "stash", "list"}, {"gh", "repo", "view", "*"}, {"git", "*"}, {"gh", "pr", "*"},
		}
		for _, command := range []string{"git stash list", "gh repo view org/project"} {
			argv := strings.Fields(command)
			if inspectionShape(argv[0], argv, nil) || !inspectionShape(argv[0], argv, patterns) {
				t.Errorf("operator pattern did not enable %q", command)
			}
		}
		for _, command := range []string{
			"git push", "git stash drop", "git stash list --bad", "gh pr merge", "gh repo view --web",
		} {
			argv := strings.Fields(command)
			if inspectionShape(argv[0], argv, patterns) {
				t.Errorf("operator pattern enabled %q", command)
			}
		}
	})
	t.Run("Should keep only documented aliases for installed binaries", func(t *testing.T) {
		t.Parallel()
		if !inspectionBinaryName("python3", "python3.13") || !inspectionBinaryName("which", "which.debianutils") ||
			inspectionBinaryName("python3", "python3.sh") ||
			inspectionBinaryName("cat", "sh") {
			t.Fatal("Unexpected binary alias")
		}
	})
	t.Run("Should distinguish literal search patterns from file operands", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		roots := []string{root}
		for _, command := range []string{`grep "foo|bar" src`, `grep 'func \w+' internal`, "git diff HEAD~1"} {
			if ok, reason := ClassifyInspection(command, root, roots, nil); !ok {
				t.Errorf("rejected %q: %s", command, reason)
			}
		}
		request := ExecRequest{Command: "grep", Cwd: root, Args: []string{"-E", "foo|bar", "src"}}
		if got := ClassifyExec(request, roots, nil); got.Reason != ApprovalInspection {
			t.Fatalf("structured search: %+v", got)
		}
		for _, argv := range [][]string{
			{"rg", "--glob=*.go", "-tgo", "-e", "-foo", "src"},
			{"rg", "https://example.com", "src"},
			{"grep", "-e", "-needle", "src"},
			{"find", ".", "-mtime", "-7", "-name", "*.go"},
			{"cut", "-d", " ", "-f1", "file"},
			{"jq", ".. | .foo?", "data.json"},
			{"gh", "pr", "view", "https://github.com/team/repo/pull/2", "--json=number,title"},
		} {
			if !inspectionShape(argv[0], argv, nil) {
				t.Fatalf("unexpected shape: %q", argv)
			}
			operands := inspectionOperands(argv[0], argv)
			if ClassifyArgv(operands, nil).Reason != commandReasonApprovalRequired {
				t.Fatalf("unexpected classification: %q", argv)
			}
			for _, arg := range operands[1:] {
				if !inspectionPath(arg, root, roots) {
					t.Fatalf("unexpected path %q from %q", arg, argv)
				}
			}
		}
		for _, argv := range [][]string{
			{"rg", "--files", "../outside"}, {"rg", "--regexp=foo", "../outside"}, {"grep", "-e", "-foo", "../outside"},
			{"jq", ".. | .foo?", "../outside"}, {"cut", "-d", " ", "-f1", "../outside"}, {"find", "../outside", "-mtime", "-7"},
		} {
			if !slices.Contains(inspectionOperands(argv[0], argv), "../outside") {
				t.Fatalf("lost path for %q", argv)
			}
		}
		for _, argv := range [][]string{
			{"rg", "foo|bar", "src"}, {"rg", `func \w+`, "internal"}, {"rg", "-g", "*.go", "-e", "a|b", "src"},
		} {
			operands := inspectionOperands("rg", argv)
			if !inspectionShape("rg", argv, nil) ||
				ClassifyArgv(operands, nil).Reason != commandReasonApprovalRequired ||
				operands[len(operands)-1] != argv[len(argv)-1] {
				t.Fatalf("search operands: %q became %q", argv, operands)
			}
		}
		for _, command := range []string{
			`grep "foo|bar" ../outside`, `grep -e 'func \w+' .env`, "grep /etc/passwd -e foo",
			"grep needle $(pwd)", "grep needle | bash", "git diff ~/outside",
		} {
			if ok, _ := ClassifyInspection(command, root, roots, nil); ok {
				t.Errorf("accepted %q", command)
			}
		}
	})
	t.Run("Should require a contained read at every stage", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		roots := []string{root}
		for _, command := range []string{"git log | head", "git status && git diff", "git status 2>&1", "ls 2>/dev/null", "cat 'a file' | wc -l", "git --version"} {
			if ok, reason := ClassifyInspection(command, root, roots, nil); !ok {
				t.Errorf("rejected %q: %s", command, reason)
			}
		}
		for _, command := range []string{
			"git status && rm -r build", "git status;", "ls; pwd", "ls > file", "ls 2>file", "ls 2>&2", "ls &", "ls || pwd", "ls |& head",
			"cat $(pwd)", "ls `pwd`", "cat <(ls)", "ls $HOME", "PATH=bin git status", "ls\npwd", "cat *", "ls --bad", "cat .ssh/id_ed25519", "git show HEAD:.env",
			"cat ../file", "cat /etc/passwd", "./git status", "git status | bash", "pwd && (ls)", "cat '.env'", "ls # comment",
		} {
			if ok, reason := ClassifyInspection(command, root, roots, nil); ok || reason == "" {
				t.Errorf("unexpected verdict for %q: %v, %s", command, ok, reason)
			}
		}
		if ok, reason := ClassifyInspection(
			"rm -rf /",
			root,
			roots,
			[][]string{{"rm", "-rf", "*"}},
		); ok ||
			reason != commandReasonIrreversible {
			t.Fatalf("irreversible verdict = %v, %s", ok, reason)
		}
		if ok, _ := ClassifyInspection("ls", t.TempDir(), roots, nil); ok {
			t.Fatal("accepted cwd outside the workspace")
		}
	})
	t.Run("Should inspect siblings only within the active workspace or worktree", func(t *testing.T) {
		t.Parallel()
		project, additional, worktree := t.TempDir(), t.TempDir(), t.TempDir()
		for _, root := range []string{project, worktree} {
			if err := os.MkdirAll(filepath.Join(root, "src", "nested"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		manager, _, _ := newTestManager(t, DefaultSettings(),
			WithWorkspaceResolver(&staticWorkspaceResolver{workspace: workspacepkg.ResolvedWorkspace{
				ID: "workspace-a", RootDir: project, AdditionalDirs: []string{additional},
			}}),
			WithExecutionRootResolver(func(_ context.Context, _ string, actor Actor) (string, error) {
				if actor.SessionID == "bound" {
					return worktree, nil
				}
				return "", nil
			}),
		)
		request := ExecRequest{
			Actor: testAgentActor(), WS: "workspace-a", Command: "cat", Cwd: filepath.Join("src", "nested"),
		}
		for _, tc := range []struct {
			path           string
			project, bound bool
		}{
			{"../sibling", true, true},
			{"../../README.md", true, true},
			{"../../../outside", false, false},
			{"../../.ssh/id_ed25519", false, false},
			{"../link/../outside", false, false},
			{filepath.Join(project, "notes"), true, false},
			{filepath.Join(additional, "notes"), true, false},
			{filepath.Join(worktree, "notes"), false, true},
		} {
			request.Args = []string{tc.path}
			for sessionID, want := range map[string]bool{"project": tc.project, "bound": tc.bound} {
				request.Actor.SessionID = sessionID
				if got := manager.InspectExec(t.Context(), request); got != want {
					t.Errorf("InspectExec(%s, %q) = %v, want %v", sessionID, tc.path, got, want)
				}
			}
		}
		request.Command, request.Args = "rm", []string{"-rf", "/"}
		if manager.InspectExec(t.Context(), request) {
			t.Fatal("inspection accepted an irreversible command")
		}
	})
	t.Run("Should reject symlinks to sensitive files and other roots", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for name, path := range map[string]string{"private": filepath.Join(root, "id_rsa"), "outside": filepath.Join(t.TempDir(), "data")} {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path, filepath.Join(root, name)); err != nil {
				t.Fatal(err)
			}
			if ok, reason := ClassifyInspection(
				"cat "+name,
				root,
				[]string{root},
				nil,
			); ok ||
				reason != "inspection_path" {
				t.Errorf("symlink %s = %v, %s", name, ok, reason)
			}
		}
	})
	t.Run("Should refuse Git programs in local and included config", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		dir := filepath.Join(root, ".git")
		for _, sub := range []string{"objects", "refs"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "config"),
			[]byte("[include]\npath = settings\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		for _, setting := range []string{"[diff]\nexternal", "[core]\nfsmonitor", "[filter \"x\"]\nprocess", "[diff \"x\"]\ncommand", "[diff \"x\"]\ntextconv"} {
			if err := os.WriteFile(filepath.Join(dir, "settings"), []byte(setting+" = run\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if ok, reason := ClassifyInspection(
				"git diff",
				root,
				[]string{root},
				nil,
			); ok ||
				reason != "inspection_git_config" {
				t.Errorf("Git setting %q = %v, %s", setting, ok, reason)
			}
		}
	})
	t.Run("Should pin Git and remove launch overrides", func(t *testing.T) {
		t.Parallel()
		spec := ProcSpec{
			Argv: []string{"git", "status"},
			Cwd:  t.TempDir(),
			Env: map[string]string{
				"PATH":                  ".",
				"GIT_EXTERNAL_DIFF":     "run",
				"GIT_CONFIG_PARAMETERS": "run",
				"RIPGREP_CONFIG_PATH":   "run",
				"GIT_CONFIG_COUNT":      "55",
			},
		}
		ApplyInspectionEnvironment(&spec)
		if !filepath.IsAbs(spec.Argv[0]) || spec.Env["PATH"] != os.Getenv("PATH") ||
			spec.Env["GIT_CONFIG_COUNT"] != "4" ||
			spec.Env["GIT_CONFIG_VALUE_0"] != "false" ||
			spec.Env["GIT_CONFIG_VALUE_1"] != os.DevNull {
			t.Fatal("inspection did not pin Git and its configuration")
		}
		for _, key := range []string{"GIT_EXTERNAL_DIFF", "GIT_CONFIG_PARAMETERS", "RIPGREP_CONFIG_PATH"} {
			if _, present := spec.Env[key]; present {
				t.Errorf("retained %s", key)
			}
		}
	})
}

func TestInspectionExecutable(t *testing.T) {
	t.Run("Should restrict the Linux rust-coreutils directory to known inspection applets", func(t *testing.T) {
		const dir = "/usr/lib/cargo/bin/coreutils"
		for _, name := range []string{"ls", "pwd", "cat", "head", "tail", "wc", "stat", "sort", "uniq", "cut"} {
			if inspectionInstallDir(filepath.Join(dir, name)) != (runtime.GOOS == "linux") {
				t.Errorf("unexpected installation policy for %s on %s", name, runtime.GOOS)
			}
		}
		for _, path := range []string{
			"/usr/lib/cargo/bin/cat", dir + "-local/cat", dir + "/nested/cat",
			dir + "/git", dir + "/coreutils", dir + "/rm", dir + "/env",
		} {
			if inspectionInstallDir(path) {
				t.Errorf("trusted unexpected executable %q", path)
			}
		}
	})
	t.Run("Should reject a workspace executable before reading Git configuration", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "git"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		if ok, reason := ClassifyInspection(
			"git status",
			root,
			[]string{root},
			nil,
		); ok ||
			reason != "inspection_executable" {
			t.Fatalf("workspace git = %v, %s", ok, reason)
		}
	})
}

func TestTerminalRestartRecords(t *testing.T) {
	t.Parallel()
	t.Run("Should read only the saved run after three starts without a process", func(t *testing.T) {
		t.Parallel()
		row := Record{
			ID: "term-012345abcdef", WorkspaceID: "workspace-a", ProfileID: "profile-a", Run: 5,
			State: EndedState, EndReason: DidNotStart, OutputRun: 2, OutputState: "saved", OutputClipped: true,
		}
		db := &relaunchTestStore{
			row:  row,
			tail: OutputTail{Bytes: []byte("last"), Seq: SequenceBlock + 4, Clipped: true},
		}
		m, _, _ := newTestManager(t, DefaultSettings(), WithRecordStore(db))
		h, err := m.Handle(t.Context(), row.WorkspaceID, row.ProfileID, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		info := h.Info()
		if info.Run != 5 || info.Ended == nil || info.Ended.Output != "saved" || !info.Ended.Clipped {
			t.Fatalf("record = %+v, ended = %+v", info, info.Ended)
		}
		for _, run := range []int{0, 2} {
			got, err := h.Screen(t.Context(), ReadOptions{Run: run})
			if err != nil || got.Run != 2 || got.Content != "last" || got.Seq != db.tail.Seq ||
				!got.Truncated || !got.Ended || !got.Untrusted {
				t.Fatalf("read %d = %+v, %v", run, got, err)
			}
		}
		for _, run := range []int{3, 4, 5} {
			got, err := h.Screen(t.Context(), ReadOptions{Run: run})
			if err != nil || got.Run != run || got.Content != "" || got.Seq != 0 || got.Truncated || !got.Ended {
				t.Fatalf("failed run %d = %+v, %v", run, got, err)
			}
		}
		for _, run := range []int{1, 6} {
			if _, err := h.Screen(t.Context(), ReadOptions{Run: run}); !errors.Is(err, ErrNotFound) {
				t.Fatalf("unknown run %d = %v", run, err)
			}
		}
	})
	t.Run("Should refuse unsafe restart requests before approval or storage [UT-060, UT-067]", func(t *testing.T) {
		t.Parallel()
		const secret = "private-terminal-pattern-fixture"
		defer redact.RegisterRequiredSecret(secret)()
		var logs bytes.Buffer
		db := &sequenceStore{}
		manager, starter, _ := newTestManager(
			t,
			DefaultSettings(),
			WithRecordStore(db),
			WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
		)
		for _, tc := range []struct {
			request ExecRequest
			code    ErrorCode
		}{
			{ExecRequest{Args: []string{"--password", secret}}, ErrorCodeRestartableSecret},
			{ExecRequest{Env: map[string]string{"TOKEN": secret}}, ErrorCodeRestartableSecret},
			{ExecRequest{Credentials: []credential.FieldBinding{{Stdin: true}}}, ErrorCodeRestartableStdin},
			{ExecRequest{Ready: &ReadyCheck{Pattern: secret}}, ErrorCodeRestartableSecret},
		} {
			request := tc.request
			request.Restartable, request.Command = true, "serve"
			_, err := manager.Exec(t.Context(), request)
			if failure, ok := errors.AsType[*Error](
				err,
			); !ok || failure.Code != tc.code ||
				strings.Contains(err.Error(), secret) {
				t.Fatalf("unexpected rejection for %s", tc.code)
			}
		}
		if starter.starts.Load() != 0 || db.reserved.ID != "" || strings.Contains(logs.String(), secret) {
			t.Fatal("unsafe request reached storage, log or process")
		}
	})
	t.Run("Should redact the complete ring before clipping and omit a failed filter [UT-010]", func(t *testing.T) {
		t.Parallel()
		filter := func(v string) (string, error) { return redact.String(v), nil }
		value := strings.Repeat("a", savedTailBytes)
		tail, ok := filterOutputTail([]byte("z"+value), filter)
		if !ok || !tail.Clipped || string(tail.Bytes) != value {
			t.Fatalf("saved %d bytes, clipped=%v", len(tail.Bytes), tail.Clipped)
		}
		const secret = "clip-point-private-example"
		defer redact.RegisterRequiredSecret(secret)()
		tail, ok = filterOutputTail([]byte(secret+value[10:]), filter)
		if !ok || bytes.Contains(tail.Bytes, []byte("private-example")) {
			t.Fatal("saved a suffix of a secret")
		}
		tail, ok = filterOutputTail(
			[]byte(secret),
			func(string) (string, error) { return secret, errors.New("filter unavailable") },
		)
		if ok || len(tail.Bytes) != 0 {
			t.Fatal("saved an unfiltered tail")
		}
	})
	t.Run("Should omit launch data when an argument or environment contains a secret [UT-012]", func(t *testing.T) {
		t.Parallel()
		const secret = "terminal-private-fixture"
		var logs bytes.Buffer
		db := &sequenceStore{}
		manager := &Service{logger: slog.New(slog.NewTextHandler(&logs, nil))}
		manager.records = db
		defer redact.RegisterRequiredSecret(secret)()
		for _, tc := range []struct {
			req      launchRequest
			declared map[string]string
		}{
			{launchRequest{Argv: []string{"echo", secret}}, nil},
			{launchRequest{Argv: []string{"echo"}, Env: map[string]string{"KEY": secret}}, nil},
			{launchRequest{Argv: []string{"echo"}}, map[string]string{"SECRET": secret}},
		} {
			info := Info{ID: "term-aaaaaaaaaaaa", Title: secret, Shell: tc.req.Argv[0]}
			r, err := manager.reserveRecord(t.Context(), &info, nil, "", tc.req, ProcSpec{Env: tc.declared})
			if err != nil || r == nil || r.LaunchJSON != "" || r.NotRunnableReason != "secret" ||
				strings.Contains(fmt.Sprint(db.reserved, info, logs.String()), secret) {
				t.Fatal("unsafe launch record")
			}
		}
		r := Record{}
		r.setLaunch(
			launchRequest{
				Argv: []string{"echo"},
				Credentials: []credential.FieldBinding{
					{Ref: credential.Ref("op://vault/item/password"), Env: "API_KEY"},
				},
			},
			nil,
		)
		if !strings.Contains(r.LaunchJSON, "op://vault/item/password") {
			t.Fatal("credential reference missing")
		}
	})
	t.Run("Should reserve a block before output crosses a run boundary [UT-015]", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		manager, _, _ := newTestManager(t, DefaultSettings(), WithLogger(logger))
		info := Info{ID: "term-aaaaaaaaaaaa", Mode: ModePipe, Run: 1}
		item := newSession(
			t.Context(),
			manager,
			nil,
			info,
			&Record{RunRef: info.ref(), State: Live, SeqLimit: SequenceBlock},
			Actor{},
			DefaultSettings(),
			"",
			"",
			80,
			24,
			false,
		)
		t.Cleanup(item.cancel)
		db := &sequenceStore{}
		manager.records = db
		t.Cleanup(func() { manager.records = nil })
		item.ring.next = SequenceBlock - 2
		item.ring.oldest = item.ring.next
		item.acceptOutput([]byte("abc"))
		if data, _ := item.ring.Snapshot(); len(data) != 0 || db.limit != SequenceBlock*2 {
			t.Fatal("output crossed an uncommitted limit")
		}
		db.allow = true
		db.failures = 4
		item.acceptOutput([]byte("abc"))
		data, cursor := item.ring.Snapshot()
		if !strings.Contains(logs.String(), "storage busy") {
			t.Fatal("missing storage error during sequence reservation")
		}
		if string(data) != "abc" || cursor != SequenceBlock+1 {
			t.Fatalf("sequence=%d content=%q", cursor, data)
		}
		info.Mode, info.Run = ModePTY, 2
		record := &Record{RunRef: info.ref(), SeqBase: db.limit, SeqLimit: db.limit + SequenceBlock}
		next := newSession(t.Context(), manager, nil, info, record, Actor{}, DefaultSettings(), "", "", 80, 24, false)
		t.Cleanup(next.cancel)
		t.Cleanup(func() {
			if err := next.vt.Close(); err != nil {
				t.Error(err)
			}
		})
		first, err := next.vt.Screen(t.Context())
		if err != nil || first.Seq != record.SeqBase || first.Busy || first.Ended {
			t.Fatalf("first screen = %+v, error = %v, want base %d", first, err, record.SeqBase)
		}
		output := bytes.Repeat([]byte("x"), 50)
		next.ring.Append(output)
		replay := next.ring.ReplayFrom(cursor)
		if !replay.Truncated || string(replay.Preamble) != resetSequence {
			t.Fatalf("previous cursor did not reset the terminal: %#v", replay)
		}
		if replay.Seq != db.limit+uint64(len(output)) || !bytes.Equal(replay.Bytes()[len(replay.Preamble):], output) {
			t.Fatalf("previous cursor skipped output: %#v", replay)
		}
	})
	t.Run("Should restrict an ended run to the operator and recorded caller [UT-017]", func(t *testing.T) {
		t.Parallel()
		local := testAgentActor()
		remote := Actor{
			Kind:           ActorKindRemoteAgent,
			SenderKey:      "paired",
			ProfileID:      local.ProfileID,
			RemoteVerified: true,
		}
		revoked := remote
		revoked.RemoteVerified = false
		for _, tc := range []struct {
			kind, ref string
			actor     Actor
			want      bool
		}{
			{"session", local.SessionID, local, true}, {"session", "different", local, false},
			{"operator", local.SessionID, local, false}, {"remote", "paired", remote, true},
			{"remote", "paired", revoked, false}, {"remote", "revoked", remote, false}, {"remote", "", remote, false}, {"remote", "paired", local, false},
		} {
			r := Record{
				ProfileID: local.ProfileID,
				OwnerKind: tc.kind,
				OwnerRef:  tc.ref,
				SessionID: tc.ref,
			}
			if got := r.info().CanReadRecord(tc.actor); got != tc.want {
				t.Errorf("owner=%s, caller=%s, got %t", tc.kind, tc.actor.Kind, got)
			}
		}
	})
}

type sequenceStore struct {
	failedStart RunChange
	failures    int
	reserved    Record
	RecordStore
	allow bool
	limit uint64
}

func (*sequenceStore) EndTerminalRuns(context.Context, string, EndReason, time.Time) ([]RunRef, error) {
	return nil, nil
}

func (s *sequenceStore) ReserveTerminalRun(_ context.Context, r Record) error {
	s.reserved = r
	return nil
}

func (s *sequenceStore) AdvanceTerminalRun(_ context.Context, _ RunRef, from, to RunState, c RunChange) (bool, error) {
	s.limit = c.SeqLimit
	if to == EndedState {
		s.failedStart = c
		return true, nil
	}
	if s.failures > 0 {
		s.failures--
		return false, errors.New("storage busy")
	}
	return from == Live && to == Live && s.allow, nil
}

type relaunchTestStore struct {
	RecordStore
	row  Record
	tail OutputTail
}

func (db *relaunchTestStore) ReadTerminalOutput(_ context.Context, ref RunRef) (OutputTail, error) {
	if ref.ID != db.row.ID || ref.WorkspaceID != db.row.WorkspaceID ||
		ref.ProfileID != db.row.ProfileID || ref.Run != db.row.OutputRun {
		return OutputTail{}, ErrNotFound
	}
	return db.tail, nil
}

func (*relaunchTestStore) LoadProcessObservations(context.Context) ([]sessionprocess.Observation, error) {
	return nil, nil
}

func (db *relaunchTestStore) ListEndedTerminalRecords(context.Context, RecordScope) ([]Record, error) {
	return []Record{db.row}, nil
}
func (db *relaunchTestStore) MarkTerminalRestartable(_ context.Context, ref RunRef, on bool) error {
	if db.row.RunRef != ref {
		return ErrNotFound
	}
	db.row.Restartable = on
	if !on {
		db.row.Relaunch = nil
	}
	return nil
}
func (db *relaunchTestStore) UpdateTerminalRelaunch(_ context.Context, ref RunRef, info RelaunchInfo) error {
	if db.row.RunRef != ref {
		return ErrNotFound
	}
	db.row.Relaunch = &info
	return nil
}
func (db *relaunchTestStore) GetTerminalLaunch(context.Context, RunRef) (string, error) {
	return db.row.LaunchJSON, nil
}
func (db *relaunchTestStore) EndTerminalRuns(context.Context, string, EndReason, time.Time) ([]RunRef, error) {
	return nil, nil
}

func pendingTerminal(now time.Time) Record {
	return Record{
		ID: "term-012345abcdef", ProfileID: "profile-a", WorkspaceID: "workspace-a", Run: 1,
		PID:         1234,
		OwnerKind:   "operator",
		State:       EndedState,
		Restartable: true,
		Relaunch:    &RelaunchInfo{State: RelaunchPending},
		Window:      &RelaunchWindow{LostAt: now},
		LaunchJSON:  `{"argv":["serve"]}`,
		SeqLimit:    SequenceBlock,
	}
}

type failedStartPTY struct{ started bool }

func (p failedStartPTY) Start(context.Context, ProcSpec) (Proc, error) {
	return nil, &terminalpty.StartError{Started: p.started, Err: io.ErrUnexpectedEOF}
}

func TestTerminalAutomaticRestart(t *testing.T) {
	t.Parallel()
	// Only an error before creation permits a retry without a stored identity.
	for _, tc := range []struct {
		name                                 string
		visible, started, register, activate bool
	}{
		{name: "Should stop a pipe retry after process creation", started: true},
		{name: "Should retry a pipe failure before process creation"},
		{name: "Should stop a PTY retry after process creation", visible: true, started: true},
		{name: "Should retry a PTY failure before process creation", visible: true},
		{name: "Should stop a retry after process registration fails", register: true, started: true},
		{name: "Should roll back a retry when the identity write fails", activate: true, started: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			changes := &sequenceStore{}
			db := &relaunchTestStore{RecordStore: changes, row: pendingTerminal(time.Now())}
			m, starter, root := newTestManager(t, DefaultSettings(), WithRecordStore(db))
			m.scan = func(context.Context) (procutil.ProcessSnapshot, error) {
				return procutil.ProcessSnapshot{Supported: true, Complete: true}, nil
			}
			switch {
			case tc.register:
				m.registerProcess = func(context.Context, toolruntime.RegisterConfig) (processCheckpoint, error) {
					return nil, io.ErrUnexpectedEOF
				}
			case tc.activate:
				changes.failures = 1
			default:
				m.pty = failedStartPTY{started: tc.started}
			}
			db.row.Cwd = root
			req := ExecRequest{
				WS: db.row.WorkspaceID, Cwd: root, Command: "serve", Visible: tc.visible,
				Capabilities: Capabilities{Interactive: true}, Restartable: true, automatic: true, previous: &db.row,
				Actor: Actor{Kind: ActorKindHuman, ID: OperatorActorID, ProfileID: db.row.ProfileID, relaunch: true},
			}
			run, err := m.startExec(t.Context(), req, DefaultSettings(), []string{req.Command}, nil)
			if err == nil || run != nil {
				t.Fatalf("unexpected automatic start: %v", err)
			}
			if changes.failedStart.Reason != DidNotStart || changes.failedStart.ProcessStarted != tc.started {
				t.Fatalf("failed start = %+v, error = %v", changes.failedStart, err)
			}
			if tc.register || tc.activate {
				proc := starter.latest()
				if proc == nil {
					t.Fatal("the launcher did not create the process")
				}
				select {
				case <-proc.done:
				default:
					t.Fatal("unpublished process still runs")
				}
			}
		})
	}
	t.Run("Should warn about a failed start and an unsaved tail without command text", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		m, _, _ := newTestManager(t, DefaultSettings(), WithRecordStore(&sequenceStore{}),
			WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
		row := pendingTerminal(time.Now())
		row.Run++
		row.State = Live
		row.Command = "private-command"
		row.Relaunch.State = RelaunchStarting
		m.failRecord(t.Context(), &row, true)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		m.saveRestartTail(ctx, &session{record: &row}, row.RunRef)
		output := logs.String()
		if !strings.Contains(output, "reason=exited_before_ready") ||
			!strings.Contains(output, "reason=capture_timeout") ||
			strings.Contains(output, row.Command) ||
			strings.Contains(output, row.LaunchJSON) {
			t.Fatalf("restart warnings = %q", output)
		}
	})
	t.Run("Should reserve Run again for commands outside automatic recovery [UT-063]", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		db := &relaunchTestStore{row: pendingTerminal(now)}
		m, starter, _ := newTestManager(t, DefaultSettings(), WithRecordStore(db))
		actor := Actor{Kind: ActorKindHuman, ProfileID: db.row.ProfileID}
		for _, state := range []string{RelaunchPending, RelaunchStarting} {
			db.row.Relaunch = &RelaunchInfo{State: state}
			info := db.row.info()
			if info.Ended.CanRunAgain || info.Ended.NotRunnableReason != "relaunch_active" {
				t.Fatalf("%s: %+v", state, info.Ended)
			}
			_, err := m.Relaunch(t.Context(), db.row.RunRef, actor)
			failure, ok := errors.AsType[*Error](err)
			if !ok || failure.Code != ErrorCodeRunAgainUnavailable || failure.Reason != info.Ended.NotRunnableReason {
				t.Fatalf("manual start during %s: %v", state, err)
			}
		}
		if starter.starts.Load() != 0 {
			t.Fatal("manual request started a second process")
		}
		db.row.Relaunch = &RelaunchInfo{State: RelaunchStopped, Reason: "attempt_limit"}
		if !db.row.info().Ended.CanRunAgain {
			t.Fatal("attempt limit prevented a manual start")
		}
		db.row.Relaunch = nil
		if !db.row.info().Ended.CanRunAgain {
			t.Fatal("a command without a restart decision lost Run again")
		}
	})
	t.Run("Should refuse an unsafe switch and stale or agent requests [UT-060, UT-062]", func(t *testing.T) {
		t.Parallel()
		db := &relaunchTestStore{row: pendingTerminal(time.Now())}
		m, starter, _ := newTestManager(t, DefaultSettings(), WithRecordStore(db))
		ref := db.row.RunRef
		actor := Actor{Kind: ActorKindHuman, ProfileID: ref.ProfileID}
		if _, err := m.SetRestartable(
			t.Context(),
			ref,
			actor,
			false,
		); err != nil || db.row.pending() ||
			db.row.Restartable {
			t.Fatalf("disable = %v", err)
		}
		db.row.NotRunnableReason = "secret"
		if _, err := m.SetRestartable(t.Context(), ref, actor, true); err == nil {
			t.Fatal("marked an unsafe command")
		}
		db.row.NotRunnableReason = ""
		agent := Actor{Kind: ActorKindAgent, ProfileID: ref.ProfileID}
		if _, err := m.SetRestartable(t.Context(), ref, agent, true); !errors.Is(err, ErrPolicyDenied) {
			t.Fatalf("agent switch = %v", err)
		}
		ref.Run++
		if _, err := m.SetRestartable(t.Context(), ref, actor, true); err == nil {
			t.Fatal("accepted stale run")
		}
		m.resumeCommands(t.Context(), RelaunchBoot{})
		if db.row.Restartable || starter.starts.Load() != 0 {
			t.Fatal("operator opt-out was lost")
		}
	})
	t.Run(
		"Should count an automatic start if the operator disables future starts during readiness [UT-062]",
		func(t *testing.T) {
			t.Parallel()
			previous := pendingTerminal(time.Now())
			db := &relaunchTestStore{row: previous}
			m, _, _ := newTestManager(t, DefaultSettings(), WithRecordStore(db))
			db.row.Run++
			db.row.State = Live
			db.row.Window = &RelaunchWindow{Attempts: 1}
			db.row.Relaunch = &RelaunchInfo{State: RelaunchStarting}
			actor := Actor{Kind: ActorKindHuman, ProfileID: db.row.ProfileID}
			if _, err := m.SetRestartable(t.Context(), db.row.RunRef, actor, false); err != nil {
				t.Fatal(err)
			}
			var got RelaunchInfo
			boot := RelaunchBoot{Report: func(_ context.Context, _ RunRef, _ string, result RelaunchInfo) {
				got = result
			}}
			m.reportRelaunch(t.Context(), previous, boot)
			if got.State != RelaunchUnconfirmed || db.row.Restartable {
				t.Fatalf("automatic run: %+v", got)
			}
			db.row.Window = &RelaunchWindow{}
			m.reportRelaunch(t.Context(), previous, boot)
			if got.State != "" || got.Reason != "disabled" {
				t.Fatalf("manual run: %+v", got)
			}
		},
	)
	t.Run("Should stop blocked commands across boots [UT-061, UT-062]", func(t *testing.T) {
		t.Parallel()
		now := time.Now().UTC()
		for _, tc := range []struct {
			reason string
			boot   RelaunchBoot
			age    time.Duration
		}{
			{"operator_stop", RelaunchBoot{StoppedThrough: now}, 0}, {"crash_loop", RelaunchBoot{Paused: true}, 0},
			{"expired", RelaunchBoot{}, 24*time.Hour + time.Minute}, {"disabled", RelaunchBoot{}, 0}, {"session_unavailable", RelaunchBoot{}, 0},
		} {
			db := &relaunchTestStore{row: pendingTerminal(now.Add(-tc.age))}
			settings := DefaultSettings()
			settings.Relaunch = tc.reason != "disabled"
			if tc.reason == "session_unavailable" {
				db.row.OwnerKind, db.row.SessionID = "session", "archived"
			}
			m, starter, root := newTestManager(
				t,
				settings,
				WithRecordStore(db),
				WithRelaunchPolicy(func(context.Context, RunRef, string) (RelaunchAuthority, error) {
					return RelaunchAuthority{}, ErrSessionScope
				}),
			)
			db.row.Cwd = root
			m.resumeCommands(t.Context(), tc.boot)
			m.resumeCommands(t.Context(), RelaunchBoot{})
			if starter.starts.Load() != 0 || db.row.Relaunch.State != RelaunchStopped ||
				db.row.Relaunch.Reason != tc.reason {
				t.Fatalf("%s: %+v", tc.reason, db.row.Relaunch)
			}
		}
	})
	t.Run("Should reuse only an equal command and policy without a prompt [UT-066]", func(t *testing.T) {
		t.Parallel()
		policy := "ask"
		m, starter, root := newTestManager(
			t,
			DefaultSettings(),
			WithRelaunchPolicy(func(context.Context, RunRef, string) (RelaunchAuthority, error) {
				return RelaunchAuthority{Agent: "worker", Policy: policy}, nil
			}),
		)
		row := pendingTerminal(time.Now())
		row.OwnerKind, row.SessionID = "session", "session"
		req := ExecRequest{
			Actor:       Actor{Kind: ActorKindAgent, SessionID: "session", ProfileID: row.ProfileID, ID: "worker"},
			WS:          row.WorkspaceID,
			Cwd:         root,
			Restartable: true,
			Command:     "serve",
		}
		check := func() error {
			return m.authorizeRelaunch(t.Context(), &req, req.Actor, DefaultSettings(), []string{root})
		}
		if err := check(); err != nil {
			t.Fatal(err)
		}
		row.ApprovedDigest = req.approvedDigest
		req.automatic, req.previous = true, &row
		if err := check(); err != nil || req.Approval != "approved_once" {
			t.Fatalf("same policy = %v", err)
		}
		req.Args = []string{"changed"}
		if err := check(); !errors.Is(err, ErrApprovalRequired) {
			t.Fatalf("changed arguments = %v", err)
		}
		req.Args = nil
		policy = "updated"
		if err := check(); !errors.Is(err, ErrApprovalRequired) || starter.starts.Load() != 0 {
			t.Fatalf("changed policy = %v", err)
		}
	})
	t.Run("Should charge a start once and delay only retries inside the window [UT-063]", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		row := pendingTerminal(now)
		for i, delay := range []time.Duration{5 * time.Second, 30 * time.Second, 0} {
			next := Record{StartedAt: now.Add(time.Duration(i) * time.Minute), EndReason: DidNotStart}
			next.startAttempt(row)
			next.EndedAt = next.StartedAt.Add(time.Second)
			if next.Window.Attempts != i+1 || !next.Window.LostAt.Equal(now) || !next.Window.FirstAttempt.Equal(now) {
				t.Fatalf("attempt %d: %+v", i+1, next.Window)
			}
			if delay > 0 &&
				(next.retryAt().Sub(next.EndedAt) != delay || next.blockedBy(RelaunchBoot{}, next.EndedAt) != "") ||
				delay == 0 && next.blockedBy(RelaunchBoot{}, next.EndedAt) != "attempt_limit" {
				t.Fatalf("unexpected retry at %v", next.retryAt())
			}
			row = next
		}
		next := Record{StartedAt: now.Add(10 * time.Minute)}
		next.startAttempt(row)
		if next.Window.Attempts != 1 || !next.Window.FirstAttempt.Equal(next.StartedAt) ||
			!next.Window.LostAt.Equal(now) {
			t.Fatalf("renewed window: %+v", next.Window)
		}
	})
	t.Run("Should refuse three incomplete scans with or without a port [IT-064]", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("uses a kill-on-close job")
		}
		for _, port := range []int{0, 5173} {
			db := &relaunchTestStore{row: pendingTerminal(time.Now())}
			m, starter, root := newTestManager(t, DefaultSettings(), WithRecordStore(db))
			db.row.Cwd = root
			if port != 0 {
				db.row.Ready = &ReadyCheck{Port: port}
			}
			scans := 0
			m.scan = func(ctx context.Context) (procutil.ProcessSnapshot, error) {
				scans++
				interrupted, cancel := context.WithCancel(ctx)
				cancel()
				return procutil.ScanProcessesForExit(interrupted)
			}
			m.resumeCommands(t.Context(), RelaunchBoot{})
			if scans != 3 || starter.starts.Load() != 0 || db.row.Relaunch.State != RelaunchStopped ||
				db.row.Relaunch.Reason != previousUncertain ||
				db.row.Relaunch.Port != port {
				t.Fatalf("scans=%d starts=%d state=%+v", scans, starter.starts.Load(), db.row.Relaunch)
			}
		}
	})
	t.Run("Should keep a live command when the pattern times out [UT-064]", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			db := &relaunchTestStore{row: pendingTerminal(time.Now())}
			db.row.State = Live
			db.row.Relaunch = &RelaunchInfo{State: RelaunchStarting}
			db.row.Ready = &ReadyCheck{Pattern: "ready"}
			m := &Service{events: NewNotifier(slog.Default()), now: time.Now}
			m.records = db
			item := &session{
				manager: m,
				record:  &db.row,
				done:    make(chan struct{}),
				ring:    NewRing(1024),
				info:    db.row.info(),
			}
			item.info.State = terminalStateRunning
			before := time.Now()
			m.awaitReadiness(t.Context(), item)
			if time.Since(before) != time.Minute || item.Info().State != terminalStateRunning ||
				db.row.Relaunch.State != RelaunchUnconfirmed {
				t.Fatalf("timeout=%v state=%+v", time.Since(before), item.Info())
			}
		})
	})
}
