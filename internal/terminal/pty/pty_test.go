//go:build darwin || linux

package pty

// Suite: Unix terminal substrate.
// Invariant: PTY reads are independently pollable/closable, process groups are isolated, and exits are reported honestly.
// Boundary IN: process specs and terminal control. Boundary OUT: OS PTY, process group, and merged pipe output.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sys/unix"
)

// TestUnixPTYHardening exercises live terminal lifetime and launch inheritance.
func TestUnixPTYHardening(t *testing.T) {
	// Invariant: each Linux terminal mode applies priority before the payload can fork.
	// Owner/canonical suite: Unix terminal substrate, using real PTY and pipe processes.
	for _, mode := range []Mode{ModePTY, ModePipe} {
		t.Run("Should inherit priority at startup in "+string(mode)+" mode", func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS != "linux" {
				t.Skip("before-exec priority is Linux-specific")
			}
			proc := startTestProc(t, ProcSpec{
				Argv: []string{"sh", "-c", `ps -o ni= -p $$; sh -c 'ps -o ni= -p $$'; read hold`},
				Mode: mode, Niceness: 19, Cols: 80, Rows: 24,
			})
			defer stopTestProc(t, proc)
			result := make(chan error, 1)
			go func() {
				reader := bufio.NewReader(proc.Reader())
				for range 2 {
					line, err := reader.ReadString('\n')
					if err != nil {
						result <- err
						return
					}
					got, err := strconv.Atoi(strings.TrimSpace(line))
					if err != nil || got != 19 {
						result <- fmt.Errorf("startup niceness = %q, error = %v, want 19", line, err)
						return
					}
				}
				result <- nil
			}()
			select {
			case err := <-result:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("terminal did not report startup priority")
			}
		})
	}

	t.Run("Should keep a started interactive process alive after startup context cancellation", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		proc, err := New().Start(ctx, ProcSpec{
			Argv: []string{"sh", "-c", "sleep 300"}, Cwd: t.TempDir(),
			Mode: ModePTY, Cols: 80, Rows: 24,
		})
		if err != nil {
			cancel()
			t.Fatalf("Start() error = %v", err)
		}
		defer stopTestProc(t, proc)

		cancel()
		waitCtx, stopWaiting := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer stopWaiting()
		if exit, waitErr := proc.Wait(waitCtx); !errors.Is(waitErr, context.DeadlineExceeded) {
			t.Fatalf("Wait() = %#v error=%v, want live process after startup context cancellation", exit, waitErr)
		}
	})

	t.Run("Should ignore zombies and reject reused shell identities", func(t *testing.T) {
		t.Parallel()
		started := time.Unix(10, 0)
		proc := &unixProc{
			command:   &exec.Cmd{Process: &os.Process{Pid: 20}},
			startedAt: started, kernelToken: "root",
		}
		root := procutil.ScannedProcess{PID: 20, PGID: 20, StartedAt: started, KernelToken: "root"}
		rows := []procutil.ScannedProcess{
			root, {PID: 21, PPID: 20, Zombie: true}, {PID: 22, PPID: 1},
		}
		if got := proc.classifyProcesses(rows, 20); got != (ProcessActivity{Verified: true}) {
			t.Errorf("idle shell = %+v", got)
		}
		rows = append(rows, procutil.ScannedProcess{PID: 34, PGID: 34, PPID: 20, KernelName: "vim"})
		if got := proc.classifyProcesses(rows, 34); !got.Verified || !got.Foreground || got.ForegroundName != "vim" {
			t.Errorf("foreground process = %+v", got)
		}
		rows[3].PPID = 1
		if got := proc.classifyProcesses(rows, 34); got.ForegroundName != "" {
			t.Errorf("unrelated process supplied a terminal label: %+v", got)
		}
		rows[0].StartedAt = started.Add(time.Second)
		if got := proc.classifyProcesses(rows, 20); got.Verified {
			t.Errorf("reused PID = %+v", got)
		}
		rows[0] = root
		rows[0].KernelToken = "other"
		if got := proc.classifyProcesses(rows, 20); got.Verified {
			t.Errorf("reused identity = %+v", got)
		}
	})

	t.Run("Should detect a live background child in the shell group", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/sh", "-c", "sleep 30 & echo child-ready; wait"},
			Mode: ModePTY, Cols: 80, Rows: 24,
		})
		defer stopTestProc(t, proc)
		if err := proc.(*unixProc).reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := readUntilContaining(bufio.NewReader(proc.Reader()), "child-ready"); err != nil {
			t.Fatal(err)
		}
		got := proc.(*unixProc).ProcessActivity(t.Context())
		if !got.Verified || !got.Subprocess {
			t.Fatalf("activity = %+v, want a verified child", got)
		}
	})

	t.Run("Should inspect queued input on the slave without consuming it", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/sh", "-c", "stty -icanon echo min 1 time 0 && echo editor-ready && exec sleep 30"},
			Mode: ModePTY, Cols: 80, Rows: 24,
		})
		defer stopTestProc(t, proc)
		shell := proc.(*unixProc)
		if err := shell.reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(proc.Reader())
		if _, err := readUntilContaining(reader, "editor-ready"); err != nil {
			t.Fatal(err)
		}
		if !shell.PromptInputDrained(t.Context()) {
			t.Fatal("empty line editor reported queued input")
		}
		if _, err := proc.Write([]byte("second-command\n")); err != nil {
			t.Fatal(err)
		}
		// The echo establishes that the line discipline received the write.
		if _, err := readUntilContaining(reader, "second-command"); err != nil {
			t.Fatal(err)
		}
		if shell.PromptInputDrained(t.Context()) {
			t.Fatal("inspection missed queued input")
		}
		if shell.PromptInputDrained(t.Context()) {
			t.Fatal("inspection consumed queued input")
		}
	})

	t.Run("Should leave a shell alive if its hangup handler starts new work", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/sh", "-c", "trap 'sleep 30 & wait' HUP; echo trap-ready; read answer"},
			Mode: ModePTY, Cols: 80, Rows: 24,
		})
		defer stopTestProc(t, proc)
		shell := proc.(*unixProc)
		if err := shell.reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := readUntilContaining(bufio.NewReader(proc.Reader()), "trap-ready"); err != nil {
			t.Fatal(err)
		}
		admitted := false
		closed, err := shell.HangupIfIdle(t.Context(), func(send func() error) (bool, error) {
			admitted = true
			return true, send()
		})
		if err != nil || !admitted || closed {
			t.Fatalf("idle hangup = %v, admitted = %v, error = %v", closed, admitted, err)
		}
		if got := shell.ProcessActivity(t.Context()); !got.Verified || !got.Subprocess {
			t.Fatalf("hangup handler lost its child: %+v", got)
		}
	})

	t.Run("Should distinguish visible shell editing from hidden input [UT-092]", func(t *testing.T) {
		proc := startTestProc(
			t,
			ProcSpec{Argv: []string{"/bin/sh", "-c", "sleep 300"}, Mode: ModePTY, Cols: 80, Rows: 24},
		)
		defer stopTestProc(t, proc)
		unixProcess := proc.(*unixProc)

		inputVisible, err := unixProcess.InputVisible()
		if err != nil {
			t.Fatalf("InputVisible() error = %v", err)
		}
		if !inputVisible {
			t.Fatal("InputVisible() = false with terminal echo enabled")
		}

		prior, err := unixProcess.readTermios()
		if err != nil {
			t.Fatalf("readTermios() error = %v", err)
		}
		hidden := *prior
		hidden.Lflag &^= unix.ECHO
		if err := unixProcess.writeTermios(&hidden, "disable"); err != nil {
			t.Fatalf("writeTermios(hidden) error = %v", err)
		}
		inputVisible, err = unixProcess.InputVisible()
		if err != nil {
			t.Fatalf("InputVisible() with hidden canonical input error = %v", err)
		}
		if inputVisible {
			t.Fatal("InputVisible() = true with canonical echo disabled")
		}

		lineEditor := hidden
		lineEditor.Lflag &^= unix.ICANON
		if err := unixProcess.writeTermios(&lineEditor, "enter line editor mode"); err != nil {
			t.Fatalf("writeTermios(line editor) error = %v", err)
		}
		inputVisible, err = unixProcess.InputVisible()
		if err != nil {
			t.Fatalf("InputVisible() in line editor mode error = %v", err)
		}
		if !inputVisible {
			t.Fatal("InputVisible() = false for foreground shell line editing")
		}
		if err := unixProcess.restoreTermios(prior); err != nil {
			t.Fatalf("restoreTermios() error = %v", err)
		}
	})

	t.Run("Should keep nested raw shell editing visible", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{
				"/bin/bash",
				"--noprofile",
				"--norc",
				"-c",
				"set -m; PS1='nested-ready> ' bash --noprofile --norc -i; exit $?",
			},
			Env:  map[string]string{"PS1": "nested-ready> ", "TERM": "xterm"},
			Mode: ModePTY,
			Cols: 80,
			Rows: 24,
		})
		defer stopTestProc(t, proc)
		unixProcess := proc.(*unixProc)
		if err := unixProcess.reader.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(unixProcess.reader)
		if prompt, err := reader.ReadString('>'); err != nil || !strings.Contains(prompt, "nested-ready>") {
			t.Fatalf("nested prompt = %q, error = %v", prompt, err)
		}
		var group int
		if err := unixProcess.controlTerminal(func(fd int) error {
			var err error
			group, err = unix.IoctlGetInt(fd, unix.TIOCGPGRP)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if group == unixProcess.ProcessGroupID() {
			t.Fatal("nested shell did not acquire a separate foreground process group")
		}
		if state, err := unixProcess.TerminalState(); err != nil || !state.LineModeKnown || !state.Foreground ||
			state.ForegroundGroup != group {
			t.Fatalf("TerminalState() = %+v, %v, want foreground group %d", state, err, group)
		}
		visible, err := unixProcess.InputVisible()
		if err != nil || !visible {
			t.Fatalf("nested raw shell visible = %t, error = %v", visible, err)
		}
	})

	t.Run("Should interrupt the foreground program and keep the interactive shell", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/bash", "--noprofile", "--norc", "-i"},
			Env:  map[string]string{"PS1": "shell-ready> ", "TERM": "xterm"},
			Mode: ModePTY, Cols: 80, Rows: 24,
		})
		defer stopTestProc(t, proc)
		unixProcess := proc.(*unixProc)
		if err := unixProcess.reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(unixProcess.reader)
		waitForeground := func(want bool) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for {
				state, err := unixProcess.TerminalState()
				if err != nil {
					t.Fatalf("TerminalState() error = %v", err)
				}
				if state.Foreground == want {
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("TerminalState() = %+v, want foreground %t", state, want)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		// The shell computes each marker, so the echo of the typed line cannot match it.
		run := func(line, marker string) {
			t.Helper()
			for {
				output, err := reader.ReadString('>')
				if err != nil {
					t.Fatalf("output = %q, error = %v, want a prompt", output, err)
				}
				if strings.Contains(output, "shell-ready>") {
					break
				}
			}
			if _, err := proc.Write([]byte(line + "\n")); err != nil {
				t.Fatalf("Write(%q) error = %v", line, err)
			}
			if got, err := readUntilContaining(reader, marker); err != nil {
				t.Fatalf("output = %q, error = %v, want %q", got, err, marker)
			}
		}
		run("sh -c 'echo run-$((40+2)); exec sleep 300'", "run-42")
		waitForeground(true)
		if err := proc.Kill(SignalINT); err != nil {
			t.Fatalf("Kill(INT) error = %v", err)
		}
		waitForeground(false)
		run("echo alive-$((40+3))", "alive-43")
	})

	t.Run("Should keep the hardened reader pollable before terminal control [UT-002]", func(t *testing.T) {
		proc := startTestProc(t, ProcSpec{Argv: []string{"sh", "-c", "sleep 300"}, Mode: ModePTY, Cols: 80, Rows: 24})
		defer stopTestProc(t, proc)
		reader := proc.(*unixProc).reader
		if err := reader.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
			t.Fatalf("SetReadDeadline(fresh hardened reader) error = %v", err)
		}
		buffer := make([]byte, 1)
		if _, err := reader.Read(buffer); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("Read(fresh hardened reader) error = %v, want deadline exceeded", err)
		}
		if err := reader.SetReadDeadline(time.Time{}); err != nil {
			t.Fatalf("clear read deadline error = %v", err)
		}
	})

	t.Run("Should unblock a parked read within 200ms while the child is alive [UT-001][UT-002]", func(t *testing.T) {
		proc := startTestProc(t, ProcSpec{Argv: []string{"sh", "-c", "sleep 300"}, Mode: ModePTY, Cols: 80, Rows: 24})
		readDone := make(chan error, 1)
		go func() {
			buffer := make([]byte, 1)
			_, err := proc.Reader().Read(buffer)
			readDone <- err
		}()
		select {
		case err := <-readDone:
			t.Fatalf("live-child read returned before close: %v", err)
		case <-time.After(30 * time.Millisecond):
		}
		started := time.Now()
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		select {
		case <-readDone:
			if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
				t.Fatalf("read unblock took %s, want <= 200ms", elapsed)
			}
		case <-time.After(200 * time.Millisecond):
			t.Fatal("Close() did not unblock live-child read")
		}
		stopTestProc(t, proc)
	})

	t.Run("Should interrupt a blocked write before closing PTY ownership", func(t *testing.T) {
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"sh", "-c", "sleep 300"}, Mode: ModePTY, Cols: 80, Rows: 24,
		})
		var attempted atomic.Int64
		var completed atomic.Int64
		writeDone := make(chan error, 1)
		go func() {
			payload := bytes.Repeat([]byte("x"), 64<<10)
			for {
				attempted.Add(1)
				if _, err := proc.Write(payload); err != nil {
					writeDone <- err
					return
				}
				completed.Add(1)
			}
		}()
		deadline := time.NewTimer(time.Second)
		defer deadline.Stop()
		for completed.Load() == 0 {
			select {
			case err := <-writeDone:
				t.Fatalf("PTY writer stopped before reaching backpressure: %v", err)
			case <-deadline.C:
				t.Fatal("PTY writer made no initial progress")
			default:
				runtime.Gosched()
			}
		}
		for attempted.Load() == completed.Load() {
			select {
			case err := <-writeDone:
				t.Fatalf("PTY writer stopped before an active write was observed: %v", err)
			case <-deadline.C:
				t.Fatal("PTY writer never exposed an active write")
			default:
				runtime.Gosched()
			}
		}
		closeDone := make(chan error, 1)
		go func() { closeDone <- proc.Close() }()
		select {
		case err := <-closeDone:
			if err != nil {
				t.Fatalf("Close() error = %v", err)
			}
		case <-time.After(200 * time.Millisecond):
			t.Fatal("Close() did not interrupt the blocked PTY write")
		}
		select {
		case err := <-writeDone:
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				t.Fatalf("blocked PTY writer returned a readiness error: %v", err)
			}
		case <-time.After(200 * time.Millisecond):
			t.Fatal("blocked PTY writer retained device ownership after Close()")
		}
		stopTestProc(t, proc)
	})

	for _, tc := range []struct {
		name      string
		mode      string
		canonical bool
	}{
		{name: "Should refuse visible redacted input and deliver only after the program hides input", mode: "-echo icanon", canonical: true},
		{name: "Should deliver explicitly redacted input to a raw no echo reader", mode: "-echo -icanon"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			proc := startTestProc(t, ProcSpec{
				Argv: []string{
					"sh",
					"-c",
					"printf 'visible-ready\\n'; IFS= read -r proceed; stty " + tc.mode + "; printf 'hidden-ready\\n'; " +
						"IFS= read -r secret; printf 'redacted-accepted\\n'",
				},
				Mode: ModePTY,
				Cols: 80,
				Rows: 24,
			})
			defer stopTestProc(t, proc)
			unixProcess := proc.(*unixProc)
			reader := bufio.NewReader(unixProcess.reader)
			if line, err := readUntilContaining(reader, "visible-ready"); err != nil {
				t.Fatalf("read readiness = %q error=%v", line, err)
			}
			secret := []byte("secret-value\n")
			result, err := unixProcess.WriteRedacted(secret)
			if !errors.Is(err, ErrInputVisible) || result.BytesDelivered != 0 {
				t.Fatalf(
					"WriteRedacted(visible) = %#v error=%v, want zero bytes and ErrInputVisible",
					result, err,
				)
			}
			if _, err := unixProcess.Write([]byte("continue\n")); err != nil {
				t.Fatal(err)
			}
			if line, err := readUntilContaining(reader, "hidden-ready"); err != nil {
				t.Fatalf("read hidden readiness = %q error=%v", line, err)
			}
			result, err = unixProcess.WriteRedacted(secret)
			if err != nil || result.BytesDelivered != len(secret) {
				t.Fatalf("WriteRedacted(hidden) = %#v error=%v, want %d bytes", result, err, len(secret))
			}
			state, err := unixProcess.readTermios()
			if err != nil {
				t.Fatal(err)
			}
			if state.Lflag&unix.ECHO != 0 || (state.Lflag&unix.ICANON != 0) != tc.canonical {
				t.Fatal("redacted write changed the program-owned terminal mode")
			}
			line, err := readUntilContaining(reader, "redacted-accepted")
			if err != nil {
				t.Fatalf("read redacted completion = %q error=%v", line, err)
			}
			if bytes.Contains([]byte(line), secret) {
				t.Fatalf("redacted output = %q", line)
			}
		})
	}

	t.Run("Should isolate the child process group and controlling terminal [UT-003]", func(t *testing.T) {
		proc := startTestProc(t, ProcSpec{Argv: []string{"sh", "-c", "sleep 300"}, Mode: ModePTY, Cols: 80, Rows: 24})
		defer stopTestProc(t, proc)
		unixProcess, ok := proc.(*unixProc)
		if !ok {
			t.Fatalf("proc type = %T, want *unixProc", proc)
		}
		foregroundGroup := 0
		var ioctlErr error
		if err := unixProcess.device.Control(func(fd uintptr) {
			foregroundGroup, ioctlErr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP)
		}); err != nil {
			t.Fatalf("SyscallConn.Control() error = %v", err)
		}
		if ioctlErr != nil {
			t.Fatalf("TIOCGPGRP error = %v", ioctlErr)
		}
		if foregroundGroup != unixProcess.PID() || foregroundGroup == syscall.Getpgrp() {
			t.Fatalf(
				"foreground pgid=%d child pid=%d daemon pgid=%d",
				foregroundGroup,
				unixProcess.PID(),
				syscall.Getpgrp(),
			)
		}
	})

	t.Run("Should propagate resize through the controlled master [UT-004]", func(t *testing.T) {
		executable, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable() error = %v", err)
		}
		proc := startTestProc(t, ProcSpec{
			Argv: []string{executable, "-test.run=TestPTYWinsizeHelperProcess"},
			Env:  map[string]string{"GO_WANT_PTY_WINSIZE_HELPER": "1"}, Mode: ModePTY, Cols: 80, Rows: 24,
		})
		unixProcess := proc.(*unixProc)
		if err := unixProcess.reader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("SetReadDeadline() error = %v", err)
		}
		reader := bufio.NewReader(unixProcess.reader)
		if line, err := readUntilContaining(reader, "ready"); err != nil {
			t.Fatalf("read readiness = %q error=%v", line, err)
		}
		if err := proc.Resize(140, 40); err != nil {
			t.Fatalf("Resize() error = %v", err)
		}
		line, err := readUntilContaining(reader, "40 140")
		if err != nil {
			t.Fatalf("read SIGWINCH size = %q error=%v", line, err)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil || exit.Code == nil || *exit.Code != 0 {
			t.Fatalf("Wait() = %#v error=%v", exit, err)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})

	t.Run("Should preserve read deadlines after a controlled resize [UT-009]", func(t *testing.T) {
		proc := startTestProc(t, ProcSpec{Argv: []string{"sh", "-c", "sleep 300"}, Mode: ModePTY, Cols: 80, Rows: 24})
		defer stopTestProc(t, proc)
		unixProcess := proc.(*unixProc)
		if err := proc.Resize(140, 40); err != nil {
			t.Fatalf("Resize() error = %v", err)
		}
		width, height, err := unixProcess.device.Size()
		if err != nil {
			t.Fatalf("Size() error = %v", err)
		}
		if width != 140 || height != 40 {
			t.Fatalf("size = %dx%d, want 140x40", width, height)
		}
		if err := unixProcess.reader.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
			t.Fatalf("SetReadDeadline() error = %v", err)
		}
		buffer := make([]byte, 1)
		_, err = unixProcess.reader.Read(buffer)
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("Read() error = %v, want deadline exceeded", err)
		}
	})

	t.Run("Should kill an ignored-HUP process group after the grace period [UT-006][UT-007]", func(t *testing.T) {
		proc := startTestProc(t, ProcSpec{
			Argv: []string{
				"sh",
				"-c",
				`trap "" HUP TERM; echo ready; sleep 300 & wait`,
			},
			Mode: ModePTY,
			Cols: 80,
			Rows: 24,
		})
		unixProcess := proc.(*unixProc)
		if err := unixProcess.reader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("SetReadDeadline() error = %v", err)
		}
		line, err := bufio.NewReader(unixProcess.reader).ReadString('\n')
		if err != nil || !strings.Contains(line, "ready") {
			t.Fatalf("read readiness = %q error=%v", line, err)
		}
		if err := unixProcess.reader.SetReadDeadline(time.Time{}); err != nil {
			t.Fatalf("clear read deadline error = %v", err)
		}
		started := time.Now()
		if err := proc.Kill(SignalHUP); err != nil {
			t.Fatalf("Kill(HUP) error = %v", err)
		}
		if elapsed := time.Since(started); elapsed > processGroupGrace+500*time.Millisecond {
			t.Fatalf("kill escalation took %s", elapsed)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil {
			t.Fatalf("Wait() error = %v", err)
		}
		if exit.Cause != "signaled" || exit.Signal == nil || *exit.Signal != string(SignalKILL) {
			t.Fatalf("exit = %#v, want SIGKILL", exit)
		}
		if err := unix.Kill(-unixProcess.ProcessGroupID(), 0); !errors.Is(err, unix.ESRCH) {
			t.Fatalf("process group %d still exists: %v", unixProcess.ProcessGroupID(), err)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
}

type stubbornGroup struct{ Proc }

func (stubbornGroup) hangup(grace func() time.Duration) error {
	time.Sleep(grace())
	return nil
}

func TestPipeRunnerContract(t *testing.T) {
	t.Parallel()

	t.Run("Should start grace only after the last signal", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			batch := NewHangupBatch(2)
			results := make(chan error, 2)
			signal := func() {
				kill, finish := batch.Member()
				defer finish()
				results <- kill(stubbornGroup{})
			}
			go signal()
			synctest.Wait()
			time.Sleep(2 * processGroupGrace)
			last := time.Now()
			go signal()
			for range 2 {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
				if elapsed := time.Since(last); elapsed != processGroupGrace {
					t.Fatalf("grace after last signal = %s", elapsed)
				}
			}
		})
	})

	t.Run("Should pass declared secrets and sockets while removing inherited optional targets", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/sh", "-c", `printf '%s|%s|%s' "$GH_TOKEN" "$SSH_AUTH_SOCK" "${HOME-unset}"`},
			Env: map[string]string{
				"GH_TOKEN":      "disposable-declared-secret",
				"SSH_AUTH_SOCK": "/tmp/disposable.sock",
			},
			UnsetEnv: []string{"HOME"},
			Mode:     ModePipe,
		})
		defer stopTestProc(t, proc)
		output, err := io.ReadAll(proc.Reader())
		if err != nil {
			t.Fatal(err)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil || exit.Code == nil || *exit.Code != 0 {
			t.Fatalf("Wait() = %#v, %v", exit, err)
		}
		if string(output) != "disposable-declared-secret|/tmp/disposable.sock|unset" {
			t.Fatalf("declared process environment = %q", output)
		}
	})

	t.Run("Should merge output scrub host terminal identity and pin TERM [UT-008]", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{
				"sh",
				"-c",
				`printf 'a\n'; printf 'b\n' >&2; printf '%s|%s|%s\n' "$TERM" "$COLORTERM" "${KITTY_WINDOW_ID-unset}"`,
			},
			Env:  map[string]string{"KITTY_WINDOW_ID": "secret", "TERM_PROGRAM": "host"},
			Mode: ModePipe,
		})
		output, readErr := io.ReadAll(proc.Reader())
		if readErr != nil {
			t.Fatalf("ReadAll() error = %v", readErr)
		}
		exit, waitErr := proc.Wait(t.Context())
		if waitErr != nil || exit.Code == nil || *exit.Code != 0 {
			t.Fatalf("Wait() = %#v error=%v", exit, waitErr)
		}
		got := string(output)
		if !strings.Contains(got, "a\nb\n") || !strings.Contains(got, "xterm-256color|truecolor|unset") {
			t.Fatalf("pipe output = %q", got)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})

	t.Run("Should report cleanup of a background process after the command exits", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(
			t,
			ProcSpec{Argv: []string{"sh", "-c", "sleep 300 </dev/null >/dev/null 2>&1 & exit 0"}, Mode: ModePipe},
		)
		exit, err := proc.Wait(t.Context())
		if err != nil || !exit.BackgroundProcessesStopped || exit.BackgroundCleanupFailed || exit.Code == nil ||
			*exit.Code != 0 {
			t.Fatalf("exit=%+v err=%v", exit, err)
		}
		if err := proc.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should retain a failed group cleanup separately from a successful command", func(t *testing.T) {
		t.Parallel()
		proc := &pipeProc{waiter: newProcessWaiter()}
		cleanupErr := errors.New("process group survived")
		proc.waiter.start(func() waitResult {
			proc.recordCommandExit(&exec.Cmd{}, Exit{Cause: exitCauseExited, Code: new(0)}, true, cleanupErr)
			err := pipeCommandError("command", nil, cleanupErr)
			return waitResult{exit: proc.pipeExit(err), err: err}
		})
		for range 2 {
			exit, err := proc.Wait(t.Context())
			if !errors.Is(err, cleanupErr) || !exit.BackgroundCleanupFailed || exit.BackgroundProcessesStopped ||
				exit.Code == nil || *exit.Code != 0 || exit.Cause != exitCauseExited {
				t.Fatalf("Wait() = %+v, error = %v", exit, err)
			}
		}
	})

	t.Run("Should report normal signal and unknown exit causes honestly [UT-010]", func(t *testing.T) {
		t.Parallel()
		normal := startTestProc(t, ProcSpec{Argv: []string{"sh", "-c", "exit 7"}, Mode: ModePipe})
		exit, err := normal.Wait(t.Context())
		if err != nil || exit.Cause != "exited" || exit.Code == nil || *exit.Code != 7 ||
			exit.BackgroundProcessesStopped || exit.BackgroundCleanupFailed {
			t.Fatalf("normal exit = %#v error=%v", exit, err)
		}
		if closeErr := normal.Close(); closeErr != nil {
			t.Fatalf("Close(normal) error = %v", closeErr)
		}

		signaled := startTestProc(t, ProcSpec{Argv: []string{"sh", "-c", "sleep 300"}, Mode: ModePipe})
		if err := signaled.Kill(SignalKILL); err != nil {
			t.Fatalf("Kill(KILL) error = %v", err)
		}
		exit, err = signaled.Wait(t.Context())
		if err != nil || exit.Cause != "signaled" || exit.Signal == nil || *exit.Signal != string(SignalKILL) ||
			exit.Code != nil {
			t.Fatalf("signaled exit = %#v error=%v", exit, err)
		}
		if closeErr := signaled.Close(); closeErr != nil {
			t.Fatalf("Close(signaled) error = %v", closeErr)
		}

		if unknown := classifyExit(
			errors.New("lost wait status"),
			nil,
		); unknown.Cause != "unknown" ||
			unknown.Code != nil {
			t.Fatalf("unknown exit = %#v", unknown)
		}
	})

	t.Run("Should let a closed command run its TERM trap", func(t *testing.T) {
		t.Parallel()
		marker := filepath.Join(t.TempDir(), "cleaned")
		proc := startTestProc(t, ProcSpec{
			Argv: []string{
				"sh", "-c", `trap 'echo done > "$1"; exit 0' TERM; echo ready; sleep 300 & while :; do wait; done`,
				"sh", marker,
			},
			Mode: ModePipe,
		})
		if line, err := readUntilContaining(bufio.NewReader(proc.Reader()), "ready"); err != nil {
			t.Fatalf("read readiness = %q error=%v", line, err)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil || exit.Cause != "exited" || exit.Code == nil || *exit.Code != 0 {
			t.Fatalf("Wait() = %#v error=%v, want the exit of the trap", exit, err)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("the closed command did not run its trap: %v", err)
		}
	})

	t.Run("Should report a killed and closed command by its signal only", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{Argv: []string{"sleep", "300"}, Mode: ModePipe})
		if err := errors.Join(proc.Kill(SignalKILL), proc.Close()); err != nil {
			t.Fatalf("Kill(KILL) and Close() error = %v", err)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil || exit.Cause != "signaled" || exit.Signal == nil || *exit.Signal != string(SignalKILL) {
			t.Fatalf("Wait() = %#v error=%v, want SIGKILL without an error", exit, err)
		}
	})

	t.Run("Should escalate stubborn pipe and PTY groups in one grace period", func(t *testing.T) {
		t.Parallel()
		var procs []Proc
		for _, mode := range []Mode{ModePipe, ModePTY, ModePipe, ModePTY} {
			proc := startTestProc(
				t,
				ProcSpec{
					Argv: []string{"sh", "-c", `trap "" HUP TERM; sleep 300 & echo ready; wait`},
					Mode: mode,
					Cols: 80,
					Rows: 24,
				},
			)
			t.Cleanup(func() { stopTestProc(t, proc) })
			if _, err := readUntilContaining(bufio.NewReader(proc.Reader()), "ready"); err != nil {
				t.Fatal(err)
			}
			procs = append(procs, proc)
		}
		batch := NewHangupBatch(len(procs))
		results := make(chan error, len(procs))
		started := time.Now()
		for _, proc := range procs {
			go func() {
				kill, finish := batch.Member()
				defer finish()
				results <- kill(proc)
			}()
		}
		for range procs {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			t.Fatalf("shutdown took %s", elapsed)
		}
		for _, proc := range procs {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			members, complete, err := procutil.ScanProcessGroup(ctx, proc.ProcessGroupID())
			for err == nil && !complete && ctx.Err() == nil {
				time.Sleep(10 * time.Millisecond)
				members, complete, err = procutil.ScanProcessGroup(ctx, proc.ProcessGroupID())
			}
			cancel()
			if err != nil || !complete {
				t.Fatalf("group scan complete=%t error=%v", complete, err)
			}
			for i := range members {
				if !members[i].Zombie {
					t.Fatalf("group member %d survived shutdown", members[i].PID)
				}
			}
			exit, err := proc.Wait(t.Context())
			if err != nil || exit.Signal == nil || *exit.Signal != string(SignalKILL) {
				t.Fatalf("exit=%v error=%v", exit, err)
			}
		}
	})
	t.Run("Should escalate an ignored pipe HUP to a process-group kill [UT-007]", func(t *testing.T) {
		t.Parallel()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"sh", "-c", `trap "" HUP TERM; echo ready; sleep 300 & wait`}, Mode: ModePipe,
		})
		reader := bufio.NewReader(proc.Reader())
		if line, err := readUntilContaining(reader, "ready"); err != nil {
			t.Fatalf("read readiness = %q error=%v", line, err)
		}
		started := time.Now()
		if err := proc.Kill(SignalHUP); err != nil {
			t.Fatalf("Kill(HUP) error = %v", err)
		}
		if elapsed := time.Since(started); elapsed > processGroupGrace+500*time.Millisecond {
			t.Fatalf("pipe escalation took %s", elapsed)
		}
		exit, err := proc.Wait(t.Context())
		if err != nil || exit.Cause != "signaled" || exit.Signal == nil || *exit.Signal != string(SignalKILL) {
			t.Fatalf("Wait() = %#v error=%v, want SIGKILL", exit, err)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
}

func TestShellIntegrationContract(t *testing.T) {
	t.Run("Should leave the shell untouched when integration is disabled [UT-086]", func(t *testing.T) {
		spec := ProcSpec{
			Argv: []string{"/bin/bash"}, Env: map[string]string{"HOME": t.TempDir(), "KEEP": "value"},
			MarkerNonce: "nonce-disabled", ShellIntegration: false,
		}
		setup, err := prepareShellIntegration(spec)
		if err != nil {
			t.Fatalf("prepareShellIntegration() error = %v", err)
		}
		if strings.Join(setup.argv, "\x00") != strings.Join(spec.Argv, "\x00") {
			t.Fatalf("argv = %q, want %q", setup.argv, spec.Argv)
		}
		if setup.env["KEEP"] != "value" || setup.env["ENV"] != "" || setup.env["ZDOTDIR"] != "" {
			t.Fatalf("disabled environment = %#v", setup.env)
		}
		if err := setup.cleanup(); err != nil {
			t.Fatalf("cleanup() error = %v", err)
		}
	})

	t.Run("Should prepare private shims after each user rc without exporting the nonce [UT-087]", func(t *testing.T) {
		tests := []struct {
			name     string
			shell    string
			env      map[string]string
			shimPath func(shellSetup) string
		}{
			{
				name: "bash", shell: "/bin/bash", env: map[string]string{"HOME": t.TempDir()},
				shimPath: func(setup shellSetup) string { return setup.env["ENV"] },
			},
			{
				name: "zsh", shell: "/bin/zsh",
				env:      map[string]string{"HOME": t.TempDir(), "ZDOTDIR": t.TempDir()},
				shimPath: func(setup shellSetup) string { return filepath.Join(setup.env["ZDOTDIR"], ".zshrc") },
			},
			{
				name: "fish", shell: "/opt/homebrew/bin/fish",
				env: map[string]string{
					"HOME":            t.TempDir(),
					"XDG_CONFIG_HOME": t.TempDir(),
					"XDG_DATA_DIRS":   "/prior/share",
				},
				shimPath: func(setup shellSetup) string {
					root, _, _ := strings.Cut(setup.env["XDG_DATA_DIRS"], string(os.PathListSeparator))
					return filepath.Join(root, "fish", "vendor_conf.d", "compozy-terminal.fish")
				},
			},
		}
		for _, test := range tests {
			t.Run("Should inject "+test.name, func(t *testing.T) {
				nonce := "nonce-" + test.name
				setup, err := prepareShellIntegration(ProcSpec{
					Argv: []string{test.shell}, Env: test.env, MarkerNonce: nonce, ShellIntegration: true,
				})
				if err != nil {
					t.Fatalf("prepareShellIntegration(%s) error = %v", test.name, err)
				}
				shimPath := test.shimPath(setup)
				root := shellShimRoot(test.name, setup, shimPath)
				assertPrivatePath(t, root, 0o700)
				assertPrivatePath(t, shimPath, 0o600)
				content, err := os.ReadFile(shimPath)
				if err != nil {
					t.Fatalf("ReadFile(%s) error = %v", shimPath, err)
				}
				if !strings.Contains(string(content), nonce) || !strings.Contains(string(content), "7113;v1") {
					t.Fatalf("%s shim does not contain authenticated marker grammar", test.name)
				}
				for key, value := range setup.env {
					if strings.Contains(value, nonce) {
						t.Fatalf("nonce leaked through environment %s=%q", key, value)
					}
				}
				assertUserRCFirst(t, test.name, setup, string(content), test.env)
				if err := setup.cleanup(); err != nil {
					t.Fatalf("cleanup(%s) error = %v", test.name, err)
				}
				if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("shim root remains after cleanup: %v", err)
				}
			})
		}
	})

	t.Run("Should preserve caller and daemon data dirs for fish vendor markers [UT-120]", func(t *testing.T) {
		tests := []struct {
			name       string
			specDirs   string
			daemonDirs string
			wantBase   string
		}{
			{
				name:       "spec env wins",
				specDirs:   "/prior/a:/prior/b",
				daemonDirs: "/daemon/share",
				wantBase:   "/prior/a:/prior/b",
			},
			{name: "daemon env fallback", specDirs: "", daemonDirs: "/daemon/share", wantBase: "/daemon/share"},
			{name: "xdg spec default", specDirs: "", daemonDirs: "", wantBase: "/usr/local/share:/usr/share"},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Setenv("XDG_DATA_DIRS", test.daemonDirs)
				env := map[string]string{"HOME": t.TempDir()}
				if test.specDirs != "" {
					env["XDG_DATA_DIRS"] = test.specDirs
				}
				setup, err := prepareShellIntegration(ProcSpec{
					Argv: []string{"/usr/bin/fish"}, Env: env, MarkerNonce: "nonce-dirs", ShellIntegration: true,
				})
				if err != nil {
					t.Fatalf("prepareShellIntegration(fish) error = %v", err)
				}
				defer func() {
					if err := setup.cleanup(); err != nil {
						t.Errorf("cleanup() error = %v", err)
					}
				}()
				if key := "XDG_CONFIG_HOME"; setup.env[key] != env[key] {
					t.Fatalf("fish config home overridden: %q", setup.env[key])
				}
				root, rest, found := strings.Cut(setup.env["XDG_DATA_DIRS"], string(os.PathListSeparator))
				if !found || rest != test.wantBase {
					t.Fatalf("data dirs = %q, want shim root + %q", setup.env["XDG_DATA_DIRS"], test.wantBase)
				}
				vendor := filepath.Join(root, "fish", "vendor_conf.d", "compozy-terminal.fish")
				if _, err := os.Stat(vendor); err != nil {
					t.Fatalf("vendor marker missing: %v", err)
				}
			})
		}
	})

	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run("Should report the initial prompt and a changed directory in "+shell, func(t *testing.T) {
			t.Parallel()
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s is unavailable: %v", shell, err)
			}
			home := t.TempDir()
			if err := os.Mkdir(filepath.Join(home, "next"), 0o700); err != nil {
				t.Fatal(err)
			}
			proc := startTestProc(t, ProcSpec{
				Argv: []string{path}, Cwd: home, Env: map[string]string{
					"HOME": home, "ZDOTDIR": home, "XDG_CONFIG_HOME": home, "fish_features": "no-query-term",
				}, MarkerNonce: "first", ShellIntegration: true, Mode: ModePTY, Cols: 80, Rows: 24,
			})
			defer stopTestProc(t, proc)
			if err := proc.(*unixProc).reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(proc.Reader())
			var output strings.Builder
			for {
				chunk, readErr := reader.ReadString('\\')
				output.WriteString(chunk)
				if readErr != nil {
					t.Fatalf("first prompt: %v, output = %q", readErr, output.String())
				}
				if strings.Contains(chunk, "7113;v1;first;P;cwd=") {
					break
				}
			}
			if strings.Contains(output.String(), "7113;v1;first;S;cmd=") {
				t.Fatalf("startup hook emitted a command: %q", output.String())
			}
			if _, err := proc.Write([]byte("cd next\nexit\n")); err != nil {
				t.Fatal(err)
			}
			rest, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			text := string(rest)
			start := strings.Index(text, "7113;v1;first;S;cmd=")
			last := strings.LastIndex(text, "7113;v1;first;P;cwd=")
			if start < 0 || last <= start || !strings.Contains(text[last:], "next\x1b\\") {
				t.Fatalf("missing updated prompt: %q", text)
			}
		})
	}

	t.Run("Should preserve Bash prompt commands and the user debug trap", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		rc := `trap 'if [[ $BASH_COMMAND == false ]]; then printf "user-debug\\n"; fi' DEBUG
if (( BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1) )); then
  PROMPT_COMMAND=('printf "user-status=%s\\n" "$?"' 'echo user-last')
else
  PROMPT_COMMAND='printf "user-status=%s\\n" "$?"; echo user-last'
fi
`
		if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(rc), 0o600); err != nil {
			t.Fatal(err)
		}
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/bash"}, Env: map[string]string{"HOME": home}, MarkerNonce: "hooks",
			ShellIntegration: true, Mode: ModePTY, Cols: 80, Rows: 24,
		})
		defer stopTestProc(t, proc)
		if err := proc.(*unixProc).reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := proc.Write([]byte("false\n\nexit\n")); err != nil {
			t.Fatal(err)
		}
		output, err := io.ReadAll(proc.Reader())
		if err != nil {
			t.Fatal(err)
		}
		for _, needle := range []string{"user-debug", "user-status=1", "user-last", ";F;exit=1", ";P;cwd="} {
			if !bytes.Contains(output, []byte(needle)) {
				t.Errorf("missing %q in %q", needle, output)
			}
		}
		if bytes.Count(output, []byte(";S;cmd=")) != 2 {
			t.Fatalf("unexpected markers for prompt hooks: %q", output)
		}
	})

	t.Run("Should emit one authenticated start marker for one human bash command [UT-088]", func(t *testing.T) {
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("export USER_RC_LOADED=1\n"), 0o600); err != nil {
			t.Fatalf("write user bashrc error = %v", err)
		}
		proc := startTestProc(t, ProcSpec{
			Argv: []string{"/bin/bash"}, Env: map[string]string{"HOME": home}, MarkerNonce: "nonce-human",
			ShellIntegration: true, Mode: ModePTY, Cols: 80, Rows: 24,
		})
		if _, err := proc.Write([]byte("echo compozy-human-command\nexit\n")); err != nil {
			t.Fatalf("Write(command) error = %v", err)
		}
		output, readErr := io.ReadAll(proc.Reader())
		if readErr != nil {
			t.Fatalf("ReadAll() error = %v", readErr)
		}
		exit, waitErr := proc.Wait(t.Context())
		if waitErr != nil || exit.Code == nil || *exit.Code != 0 {
			t.Fatalf("Wait() = %#v error=%v", exit, waitErr)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		marker := ";S;cmd=echo%20compozy-human-command;"
		if count := strings.Count(string(output), marker); count != 1 {
			t.Fatalf("human command marker count = %d, want 1; output=%q", count, output)
		}
		if strings.Contains(string(output), ";S;cmd=__compozy_precmd;") {
			t.Fatalf("prompt lifecycle leaked into command markers: output=%q", output)
		}
		if !strings.Contains(string(output), ";F;exit=0") {
			t.Fatalf("human command did not emit its finish marker: output=%q", output)
		}
	})

	t.Run("Should isolate children launched between zsh startup bridges", func(t *testing.T) {
		t.Parallel()
		zshPath := requireZshPath(t)
		for _, custom := range []bool{false, true} {
			t.Run(fmt.Sprintf("Should preserve early children with custom directory %t", custom), func(t *testing.T) {
				t.Parallel()
				env := zshStartupFixture(t, custom, "")
				child := shellQuote(zshPath) +
					` -i -c 'print -r -- "child|${ZDOTDIR-unset}|${__compozy_nonce-unset}"'` + "\n"
				script := `setopt rcs
source "${ZDOTDIR-$HOME}/.zshenv"
` + child + `source "${ZDOTDIR-$HOME}/.zprofile"
` + child + `source "${ZDOTDIR-$HOME}/.zshrc"
`
				argv := []string{zshPath, "-i", "-f", "-c", script}
				native := runZshStartupCommand(t, argv, env, false)
				integrated := runZshStartupCommand(t, argv, env, true)
				if integrated != native || strings.Count(integrated, "|unset\n") != 2 {
					t.Fatalf("early child environment differs: integrated=%q native=%q", integrated, native)
				}
			})
		}
	})

	t.Run("Should ignore stale bridge state while preserving inherited ZDOTDIR", func(t *testing.T) {
		// not parallel: this case exercises the inherited daemon environment.
		zshPath := requireZshPath(t)
		env := zshStartupFixture(t, false, "")
		t.Setenv("ZDOTDIR", env["HOME"])
		t.Setenv("__compozy_zdotdir_child", "/stale-user-directory")
		t.Setenv("__compozy_zdotdir_child_attributes", "scalar-export")
		t.Setenv("__compozy_zdotdir_child_root", "/stale-shim-directory")
		argv := []string{zshPath, "-i"}
		native := runZshStartup(t, argv, env, false)
		if integrated := runZshStartup(t, argv, env, true); integrated != native {
			t.Fatalf("inherited startup differs: integrated=%q native=%q", integrated, native)
		}
	})

	t.Run("Should preserve noninteractive and empty ZDOTDIR semantics", func(t *testing.T) {
		t.Parallel()
		zshPath := requireZshPath(t)
		for _, empty := range []bool{false, true} {
			t.Run(
				fmt.Sprintf("Should match native noninteractive startup with empty directory %t", empty),
				func(t *testing.T) {
					t.Parallel()
					env := zshStartupFixture(t, true, "env")
					if empty {
						env["ZDOTDIR"] = ""
					}
					argv := []string{zshPath, "-l", "-c", `print -r -- "${ZDOTDIR-unset}|${parameters[ZDOTDIR]-unset}"`}
					native := runZshStartupCommand(t, argv, env, false)
					if integrated := runZshStartupCommand(t, argv, env, true); integrated != native {
						t.Fatalf("noninteractive startup differs: integrated=%q native=%q", integrated, native)
					}
				},
			)
		}
	})

	t.Run("Should preserve native zsh startup and plugin paths with authenticated markers", func(t *testing.T) {
		zshPath := requireZshPath(t)
		for _, test := range []struct {
			name   string
			custom bool
			change string
		}{
			{name: "Should preserve unset ZDOTDIR"},
			{name: "Should preserve custom quoted ZDOTDIR", custom: true},
			{name: "Should follow zshenv redirection", change: "env"},
			{name: "Should follow zprofile redirection", change: "profile"},
			{name: "Should follow zshrc redirection", change: "rc"},
			{name: "Should preserve zshenv unsetting ZDOTDIR", custom: true, change: "unset"},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				for _, login := range []bool{false, true} {
					t.Run(fmt.Sprintf("Should match native startup with login %t", login), func(t *testing.T) {
						t.Parallel()
						env := zshStartupFixture(t, test.custom, test.change)
						argv := []string{zshPath, "-i"}
						if login {
							argv = append(argv, "-l")
						}
						native := runZshStartup(t, argv, env, false)
						integrated := runZshStartup(t, argv, env, true)
						if integrated != native {
							t.Fatalf("startup differs from native zsh: integrated=%q native=%q", integrated, native)
						}
					})
				}
			})
		}
	})

	t.Run("Should emit clean start and finish markers for one human zsh command [UT-123]", func(t *testing.T) {
		zshPath := requireZshPath(t)
		home := t.TempDir()
		proc := startTestProc(t, ProcSpec{
			Argv: []string{zshPath}, Env: map[string]string{"HOME": home}, MarkerNonce: "nonce-zsh",
			ShellIntegration: true, Mode: ModePTY, Cols: 80, Rows: 24,
		})
		if _, err := proc.Write([]byte("echo compozy-zsh-command\nexit\n")); err != nil {
			t.Fatalf("Write(command) error = %v", err)
		}
		output, readErr := io.ReadAll(proc.Reader())
		if readErr != nil {
			t.Fatalf("ReadAll() error = %v", readErr)
		}
		exit, waitErr := proc.Wait(t.Context())
		if waitErr != nil || exit.Code == nil || *exit.Code != 0 {
			t.Fatalf("Wait() = %#v error=%v", exit, waitErr)
		}
		if err := proc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if count := strings.Count(string(output), ";S;cmd=echo%20compozy-zsh-command;"); count != 1 {
			t.Fatalf("zsh command marker count = %d, want 1; output=%q", count, output)
		}
		// The finish marker only exists when the precmd hook survives — zsh's
		// read-only `status` parameter must never be shadowed.
		if !strings.Contains(string(output), ";F;exit=0") {
			t.Fatalf("zsh command did not emit its finish marker: output=%q", output)
		}
		if strings.Contains(string(output), "read-only variable") {
			t.Fatalf("zsh hooks errored on a read-only variable: output=%q", output)
		}
	})
}

// requireZshPath fails in Linux CI when zsh is missing so shell-integration
// contracts never silently skip; local machines without zsh still skip.
func requireZshPath(t *testing.T) string {
	t.Helper()
	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		if runtime.GOOS == "linux" && os.Getenv("CI") == "true" {
			t.Fatalf("CI must install zsh for zsh shell integration contracts: %v", err)
		}
		t.Skipf("zsh is not available: %v", err)
	}
	return zshPath
}

func shellShimRoot(shell string, setup shellSetup, shimPath string) string {
	switch shell {
	case "zsh":
		return setup.env["ZDOTDIR"]
	case "fish":
		root, _, _ := strings.Cut(setup.env["XDG_DATA_DIRS"], string(os.PathListSeparator))
		return root
	default:
		return filepath.Dir(shimPath)
	}
}

func assertPrivatePath(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%s) error = %v", path, err)
	}
	if got := info.Mode().Perm(); got != mode {
		t.Fatalf("mode(%s) = %o, want %o", path, got, mode)
	}
}

func assertUserRCFirst(t *testing.T, shell string, setup shellSetup, shim string, env map[string]string) {
	t.Helper()
	switch shell {
	case "bash":
		if source, marker := strings.Index(
			shim,
			"; then . ",
		), strings.Index(
			shim,
			"__compozy_nonce",
		); source < 0 ||
			source > marker {
			t.Fatalf("%s user rc is not sourced before integration: %q", shell, shim)
		}
	case "zsh":
		if source, marker := strings.Index(
			shim,
			"source ",
		), strings.Index(
			shim,
			"__compozy_nonce",
		); source < 0 ||
			source > marker {
			t.Fatalf("%s user rc is not sourced before integration: %q", shell, shim)
		}
		envShim, err := os.ReadFile(filepath.Join(setup.env["ZDOTDIR"], ".zshenv"))
		if err != nil {
			t.Fatalf("ReadFile(zsh .zshenv shim) error = %v", err)
		}
		if !strings.Contains(string(envShim), filepath.Join(env["ZDOTDIR"], ".zshenv")) {
			t.Fatalf("zsh shim does not source the user .zshenv: %q", envShim)
		}
	case "fish":
		if setup.env["XDG_CONFIG_HOME"] != env["XDG_CONFIG_HOME"] {
			t.Fatalf(
				"fish config home overridden: %q, want untouched %q",
				setup.env["XDG_CONFIG_HOME"], env["XDG_CONFIG_HOME"],
			)
		}
		root := shellShimRoot(shell, setup, "")
		if _, err := os.Stat(filepath.Join(root, "fish", "config.fish")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("fish shim writes a config.fish that shadows the user config: %v", err)
		}
		suffix := string(os.PathListSeparator) + env["XDG_DATA_DIRS"]
		if !strings.HasSuffix(setup.env["XDG_DATA_DIRS"], suffix) {
			t.Fatalf("fish data dirs dropped the prior value: %q", setup.env["XDG_DATA_DIRS"])
		}
	}
}

func startTestProc(t *testing.T, spec ProcSpec) Proc {
	t.Helper()
	if spec.Cwd == "" {
		spec.Cwd = t.TempDir()
	}
	proc, err := New().Start(t.Context(), spec)
	if err != nil {
		t.Fatalf("Start(%v) error = %v", spec.Argv, err)
	}
	return proc
}

func stopTestProc(t *testing.T, proc Proc) {
	t.Helper()
	waitCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := proc.Wait(waitCtx)
	if errors.Is(err, context.DeadlineExceeded) {
		killErr := proc.Kill(SignalKILL)
		_, waitErr := proc.Wait(context.Background())
		if killErr != nil || waitErr != nil {
			t.Errorf("stop process kill=%v wait=%v", killErr, waitErr)
		}
	} else if err != nil {
		t.Errorf("Wait() cleanup error = %v", err)
	}
	if err := proc.Close(); err != nil {
		t.Errorf("Close() cleanup error = %v", err)
	}
}

func readUntilContaining(reader *bufio.Reader, want string) (string, error) {
	for {
		line, err := reader.ReadString('\n')
		if strings.Contains(line, want) {
			return line, nil
		}
		if err != nil {
			return line, err
		}
	}
}

func TestPTYWinsizeHelperProcess(_ *testing.T) {
	if os.Getenv("GO_WANT_PTY_WINSIZE_HELPER") != "1" {
		return
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGWINCH)
	if _, err := fmt.Println("ready"); err != nil {
		os.Exit(2)
	}
	<-signals
	winsize, err := unix.IoctlGetWinsize(int(os.Stdin.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		os.Exit(3)
	}
	if _, err := fmt.Printf("%d %d\n", winsize.Row, winsize.Col); err != nil {
		os.Exit(4)
	}
	os.Exit(0)
}

func zshStartupFixture(t *testing.T, custom bool, change string) map[string]string {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	config := filepath.Join(root, " config 'quoted' ")
	moved := filepath.Join(root, " moved 'quoted' ")
	for _, dir := range []string{home, config, moved} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, phase := range []string{"zshenv", "zprofile", "zshrc", "zlogin", "zlogout"} {
			script := `print -r -- "` + phase + `|${ZDOTDIR-unset}|${parameters[ZDOTDIR]-unset}" >> "$STARTUP_TRACE"` + "\n"
			if phase == "zshenv" && change == "env" || phase == "zprofile" && change == "profile" ||
				phase == "zshrc" && change == "rc" {
				script += "ZDOTDIR=" + shellQuote(moved) + "\n"
			}
			if phase == "zshenv" && change == "unset" {
				script += "unset ZDOTDIR\n"
			}
			if phase == "zshrc" {
				script += `source "${ZDOTDIR:-$HOME}/.zsh_plugins.txt"` + "\n"
				script += "PROMPT='startup-ready> '\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "."+phase), []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(
			filepath.Join(dir, ".zsh_plugins.txt"),
			[]byte("print -r -- PLUGIN_LOADED >> \"$STARTUP_TRACE\"\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"HOME": home, "STARTUP_TRACE": filepath.Join(root, "trace")}
	if custom {
		env["ZDOTDIR"] = config
	}
	return env
}

func runZshStartup(t *testing.T, argv []string, env map[string]string, integration bool) string {
	t.Helper()
	if err := os.WriteFile(env["STARTUP_TRACE"], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	proc := startTestProc(t, ProcSpec{
		Argv: argv, Env: env, MarkerNonce: "nonce-startup", ShellIntegration: integration,
		Mode: ModePTY, Cols: 80, Rows: 24,
	})
	t.Cleanup(func() { stopTestProc(t, proc) })
	if err := proc.(*unixProc).reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(proc.Reader())
	ready, err := reader.ReadString('>')
	if err != nil || !strings.Contains(ready, "startup-ready>") {
		t.Fatalf("zsh startup readiness = %q, error = %v", ready, err)
	}
	// A child must inherit the user's directory without inheriting the shim or nonce.
	command := shellQuote(argv[0]) + ` -i -c 'print -r -- "child|${__compozy_nonce-unset}" >> "$STARTUP_TRACE"'` + "\n"
	if _, err := proc.Write([]byte(command + "echo startup-done\nexit\n")); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read zsh output = %q, error = %v", output, err)
	}
	waitCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	exit, err := proc.Wait(waitCtx)
	if err != nil || exit.Code == nil || *exit.Code != 0 {
		t.Fatalf("Wait()=%#v error=%v output=%q", exit, err, output)
	}
	if integration && (!bytes.Contains(output, []byte("7113;v1;nonce-startup;S;cmd=echo%20startup-done;")) ||
		!bytes.Contains(output, []byte("7113;v1;nonce-startup;F;exit=0"))) {
		t.Fatalf("authenticated markers missing: %q", output)
	}
	trace, err := os.ReadFile(env["STARTUP_TRACE"])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(trace), "PLUGIN_LOADED\n") != 2 || !strings.Contains(string(trace), "child|unset\n") {
		t.Fatalf("parent/child plugin or nonce isolation failed: trace=%q output=%q", trace, output)
	}
	return string(trace)
}

func runZshStartupCommand(t *testing.T, argv []string, env map[string]string, integration bool) string {
	t.Helper()
	setup, err := prepareShellIntegration(ProcSpec{
		Argv: argv, Env: env, MarkerNonce: "nonce-command", ShellIntegration: integration,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := setup.cleanup(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, setup.argv[0], setup.argv[1:]...)
	cmd.Env = environment(setup.env)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh command failed: %v output=%q", err, output)
	}
	return string(output)
}
