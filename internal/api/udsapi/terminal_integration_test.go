//go:build integration

package udsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
	"github.com/gorilla/websocket"
)

func TestUDSTerminalWebSocketLifecycle(t *testing.T) {
	t.Run("Should complete a real terminal lifecycle over the Unix socket", func(t *testing.T) {
		t.Parallel()
		runtime := newIntegrationRuntime(t)
		workspaceBody, err := json.Marshal(contract.CreateWorkspaceRequest{RootDir: runtime.workspace})
		if err != nil {
			t.Fatalf("json.Marshal(create workspace) error = %v", err)
		}
		workspaceResponse := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/workspaces",
			workspaceBody,
			nil,
		)
		if workspaceResponse.StatusCode != http.StatusCreated {
			body := readAndCloseHTTPBody(t, workspaceResponse)
			t.Fatalf(
				"create workspace status = %d, want %d; body=%s",
				workspaceResponse.StatusCode,
				http.StatusCreated,
				body,
			)
		}
		var workspacePayload contract.WorkspaceResponse
		decodeHTTPJSON(t, workspaceResponse, &workspacePayload)
		workspaceID := workspacePayload.Workspace.ID
		if workspaceID == "" {
			t.Fatal("created workspace id is empty")
		}

		createResponse := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/workspaces/"+workspaceID+"/terminals",
			[]byte(`{"cols":80,"rows":24}`),
			nil,
		)
		if createResponse.StatusCode != http.StatusCreated {
			body := readAndCloseHTTPBody(t, createResponse)
			t.Fatalf(
				"create terminal status = %d, want %d; body=%s",
				createResponse.StatusCode,
				http.StatusCreated,
				body,
			)
		}
		var created contract.TerminalResponse
		decodeHTTPJSON(t, createResponse, &created)
		if created.Terminal.ID == "" {
			t.Fatal("created terminal id is empty")
		}
		if created.Terminal.WorkspaceID == "" || created.Terminal.ProfileID == "" {
			t.Fatalf(
				"created terminal scope = workspace %q, profile %q",
				created.Terminal.WorkspaceID,
				created.Terminal.ProfileID,
			)
		}
		terminalWorkspaceID := created.Terminal.WorkspaceID
		ticketResponse := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/workspaces/"+terminalWorkspaceID+"/terminals/"+
				string(created.Terminal.ID)+"/attach-ticket?profile=default",
			[]byte(`{"mode":"write"}`),
			nil,
		)
		if ticketResponse.StatusCode != http.StatusCreated {
			body := readAndCloseHTTPBody(t, ticketResponse)
			t.Fatalf("mint terminal ticket status = %d, want 201; body=%s", ticketResponse.StatusCode, body)
		}
		var ticket contract.TerminalAttachTicketResponse
		decodeHTTPJSON(t, ticketResponse, &ticket)
		if ticket.Ticket == "" {
			t.Fatal("terminal attach ticket is empty")
		}

		streamURL := "ws://unix/api/workspaces/" + terminalWorkspaceID + "/terminals/" +
			string(created.Terminal.ID) + "/stream?mode=write&flow=ack&ticket=" + ticket.Ticket
		dialer := websocket.Dialer{
			Subprotocols: []string{terminalwire.Subprotocol},
			NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var netDialer net.Dialer
				return netDialer.DialUnix(ctx, "unix", nil, &net.UnixAddr{Name: runtime.socket, Net: "unix"})
			},
		}
		dialContext, cancelDial := context.WithTimeout(t.Context(), 2*time.Second)
		connection, response, err := dialer.DialContext(dialContext, streamURL, nil)
		cancelDial()
		if err != nil {
			if response != nil && response.Body != nil {
				body := readAndCloseHTTPBody(t, response)
				t.Fatalf("DialContext(terminal stream) error = %v; body=%s", err, body)
			}
			t.Fatalf("DialContext(terminal stream) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := connection.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				t.Errorf("terminal websocket Close() error = %v", closeErr)
			}
		})
		if connection.Subprotocol() != terminalwire.Subprotocol {
			t.Fatalf("terminal subprotocol = %q, want %q", connection.Subprotocol(), terminalwire.Subprotocol)
		}
		if frame := readUDSTerminalServerFrame(t, connection); frame.Op != terminalwire.ServerOpAttached {
			t.Fatalf("first terminal opcode = 0x%02x, want ATTACHED", frame.Op)
		}

		input, err := terminalwire.EncodeClient(terminalwire.Frame{
			Op: terminalwire.ClientOpInput, Payload: []byte("echo uds-wire-ok\n"),
		})
		if err != nil {
			t.Fatalf("terminalwire.EncodeClient(INPUT) error = %v", err)
		}
		if err := connection.WriteMessage(websocket.BinaryMessage, input); err != nil {
			t.Fatalf("WriteMessage(INPUT) error = %v", err)
		}
		foundEcho := false
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			frame := readUDSTerminalServerFrame(t, connection)
			if frame.Op == terminalwire.ServerOpOutput && bytes.Contains(frame.Payload, []byte("uds-wire-ok")) {
				foundEcho = true
				break
			}
		}
		if !foundEcho {
			t.Fatal("terminal stream did not echo input over the Unix socket")
		}

		closeResponse := mustUnixRequest(
			t,
			runtime.client,
			http.MethodDelete,
			"http://unix/api/workspaces/"+terminalWorkspaceID+"/terminals/"+string(
				created.Terminal.ID,
			)+"?profile=default",
			[]byte(`{"signal":"HUP"}`),
			nil,
		)
		if closeResponse.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, closeResponse)
			t.Fatalf("close terminal status = %d, want %d; body=%s", closeResponse.StatusCode, http.StatusOK, body)
		}
		closeHTTPBody(t, closeResponse.Body)
		for {
			if frame := readUDSTerminalServerFrame(t, connection); frame.Op == terminalwire.ServerOpExit {
				break
			}
		}
	})

	t.Run("Should open, run, detach, list, read, and journal a terminal over UDS", func(t *testing.T) {
		t.Parallel()
		runtime := newIntegrationRuntime(t)
		workspaceID := createUDSTerminalWorkspace(t, runtime)
		created := createUDSTerminal(t, runtime, workspaceID, map[string]any{
			"cols": 80, "rows": 24, "title": "e2e-golden",
		})
		conn := dialUDSTerminalWriteStream(t, runtime, created.WorkspaceID, string(created.ID))

		// ATTACHED only confirms the socket. Wait for the shell to execute a
		// probe that the PTY echo cannot match, within the same output deadline.
		outputDeadline := time.Now().Add(5 * time.Second)
		writeUDSTerminalClientFrame(t, conn, terminalwire.Frame{
			Op: terminalwire.ClientOpInput, Payload: []byte("printf 'shell-%s\\n' ready\n"),
		})
		waitForUDSTerminalOutputUntil(t, conn, "shell-ready", outputDeadline)
		writeUDSTerminalClientFrame(t, conn, terminalwire.Frame{
			Op: terminalwire.ClientOpInput, Payload: []byte("printf 'terminal-%s-path\\n' golden\n"),
		})
		waitForUDSTerminalOutputUntil(t, conn, "terminal-golden-path", outputDeadline)
		writeUDSTerminalClientFrame(t, conn, terminalwire.Frame{Op: terminalwire.ClientOpDetach, Payload: []byte("{}")})
		waitForUDSTerminalClosed(t, conn)

		listResp := mustUnixRequest(
			t, runtime.client, http.MethodGet,
			"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals?profile=default",
			nil, nil,
		)
		if listResp.StatusCode != http.StatusOK {
			t.Fatalf("list terminals status = %d; body=%s", listResp.StatusCode, readAndCloseHTTPBody(t, listResp))
		}
		var listed contract.TerminalListResponse
		decodeHTTPJSON(t, listResp, &listed)
		var found *contract.TerminalInfoPayload
		for i := range listed.Terminals {
			if listed.Terminals[i].ID == created.ID {
				found = &listed.Terminals[i]
				break
			}
		}
		if found == nil || found.Title != "e2e-golden" || found.State != "running" || found.Mode != "pty" {
			t.Fatalf("listed terminal = %#v, want running pty e2e-golden", found)
		}

		readResp := mustUnixRequest(
			t, runtime.client, http.MethodGet,
			"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals/"+string(created.ID)+
				"/read?from=1&to=200&profile=default",
			nil, nil,
		)
		if readResp.StatusCode != http.StatusOK {
			t.Fatalf("read terminal status = %d; body=%s", readResp.StatusCode, readAndCloseHTTPBody(t, readResp))
		}
		var readPayload contract.TerminalReadResponse
		decodeHTTPJSON(t, readResp, &readPayload)
		if !strings.Contains(readPayload.Content, "terminal-golden-path") {
			t.Fatalf("read content = %q, want terminal-golden-path", readPayload.Content)
		}

		deadline := time.Now().Add(5 * time.Second)
		var matched *contract.TerminalCommandRowPayload
		for time.Now().Before(deadline) {
			journalResp := mustUnixRequest(
				t, runtime.client, http.MethodGet,
				"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals/journal?since=1h&profile=default",
				nil, nil,
			)
			if journalResp.StatusCode != http.StatusOK {
				t.Fatalf("journal status = %d; body=%s", journalResp.StatusCode, readAndCloseHTTPBody(t, journalResp))
			}
			var journal contract.TerminalJournalResponse
			decodeHTTPJSON(t, journalResp, &journal)
			for i := range journal.Entries {
				if strings.Contains(journal.Entries[i].Command, "terminal-%s-path") {
					matched = &journal.Entries[i]
					break
				}
			}
			if matched != nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if matched == nil {
			t.Fatal("terminal journal did not record terminal-golden-path command")
		}
		if matched.TerminalID == nil || *matched.TerminalID != created.ID ||
			matched.Actor.Kind != "human" || matched.Approval != "human" ||
			matched.DetectedBy != "marker" || matched.ExitCode == nil || *matched.ExitCode != 0 {
			t.Fatalf("journal entry = %#v, want human marker exit 0 on %s", matched, created.ID)
		}
		output := mustUnixRequest(
			t,
			runtime.client,
			http.MethodGet,
			"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals/journal/"+matched.ID+"/output?profile=default",
			nil,
			nil,
		)
		if output.StatusCode != http.StatusOK || output.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("journal output = %d, %s", output.StatusCode, readAndCloseHTTPBody(t, output))
		}
		var preview contract.TerminalJournalOutputResponse
		decodeHTTPJSON(t, output, &preview)
		if preview.CommandID != matched.ID || !preview.Untrusted || strings.ContainsRune(preview.Content, '\x1b') {
			t.Fatalf("unexpected journal output: %#v", preview)
		}
	})

	t.Run(
		"Should share input across two UDS attachments, deliver single SIGQUIT, and reject attach after exit",
		func(t *testing.T) {
			t.Parallel()
			runtime := newIntegrationRuntime(t)
			workspaceID := createUDSTerminalWorkspace(t, runtime)
			shellFixture := filepath.Join(runtime.workspace, ".terminal-uds-sigquit.sh")
			script := strings.Join([]string{
				"#!/bin/sh",
				`trap 'printf "single-sigquit-received\n"' QUIT`,
				`printf "sigquit-trap-ready\n"`,
				"while :; do",
				"  if IFS= read -r line; then",
				`    eval "$line"`,
				"  fi",
				"done",
				"",
			}, "\n")
			if err := os.WriteFile(shellFixture, []byte(script), 0o700); err != nil {
				t.Fatalf("WriteFile(shellFixture) error = %v", err)
			}

			created := createUDSTerminal(t, runtime, workspaceID, map[string]any{
				"cols": 80, "rows": 24, "shell": shellFixture, "title": "attach-modes",
			})
			first := dialUDSTerminalWriteStream(t, runtime, created.WorkspaceID, string(created.ID))
			waitForUDSTerminalOutput(t, first, "sigquit-trap-ready")
			writeUDSTerminalClientFrame(t, first, terminalwire.Frame{
				Op: terminalwire.ClientOpInput, Payload: []byte("printf 'first-%s-writer\\n' cli\n"),
			})
			waitForUDSTerminalOutput(t, first, "first-cli-writer")

			second := dialUDSTerminalWriteStream(t, runtime, created.WorkspaceID, string(created.ID))
			writeUDSTerminalClientFrame(t, second, terminalwire.Frame{
				Op: terminalwire.ClientOpInput, Payload: []byte("printf 'second-%s-writer\\n' cli\n"),
			})
			waitForUDSTerminalOutput(t, second, "second-cli-writer")

			// Single Ctrl-\ (0x1c) is forwarded as PTY input and triggers SIGQUIT in the shell.
			writeUDSTerminalClientFrame(t, second, terminalwire.Frame{
				Op: terminalwire.ClientOpInput, Payload: []byte{0x1c},
			})
			waitForUDSTerminalOutput(t, second, "single-sigquit-received")
			// Synchronize with a follow-up command before reading the screen so any duplicate
			// SIGQUIT trap delivery is flushed and visible in the count assertion.
			writeUDSTerminalClientFrame(t, second, terminalwire.Frame{
				Op: terminalwire.ClientOpInput, Payload: []byte("printf 'after-%s-sync\\n' sigquit\n"),
			})
			waitForUDSTerminalOutput(t, second, "after-sigquit-sync")

			writeUDSTerminalClientFrame(
				t,
				second,
				terminalwire.Frame{Op: terminalwire.ClientOpDetach, Payload: []byte("{}")},
			)
			waitForUDSTerminalClosed(t, second)
			writeUDSTerminalClientFrame(
				t,
				first,
				terminalwire.Frame{Op: terminalwire.ClientOpDetach, Payload: []byte("{}")},
			)
			waitForUDSTerminalClosed(t, first)

			screenResp := mustUnixRequest(
				t, runtime.client, http.MethodGet,
				"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals/"+string(created.ID)+
					"/read?view=screen&include_modes=true&profile=default",
				nil, nil,
			)
			if screenResp.StatusCode != http.StatusOK {
				t.Fatalf("screen read status = %d; body=%s", screenResp.StatusCode, readAndCloseHTTPBody(t, screenResp))
			}
			var screen contract.TerminalReadResponse
			decodeHTTPJSON(t, screenResp, &screen)
			if !strings.HasPrefix(screen.ModePreamble, "\x1bc") || !screen.Untrusted {
				t.Fatalf("opt-in screen did not separate replay modes from untrusted text: %#v", screen)
			}
			if !strings.Contains(screen.Content, "first-cli-writer") ||
				!strings.Contains(screen.Content, "second-cli-writer") ||
				!strings.Contains(screen.Content, "after-sigquit-sync") {
				t.Fatalf("shared screen = %q, want both writer outputs and post-sigquit sync", screen.Content)
			}
			if got := strings.Count(screen.Content, "single-sigquit-received"); got != 1 {
				t.Fatalf("single-sigquit-received count = %d, want 1; screen=%q", got, screen.Content)
			}

			closeResp := mustUnixRequest(
				t, runtime.client, http.MethodDelete,
				"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals/"+string(created.ID)+"?profile=default",
				[]byte(`{"signal":"HUP"}`), nil,
			)
			if closeResp.StatusCode != http.StatusOK {
				t.Fatalf("close status = %d; body=%s", closeResp.StatusCode, readAndCloseHTTPBody(t, closeResp))
			}
			closeHTTPBody(t, closeResp.Body)

			reattachResp := mustUnixRequest(
				t, runtime.client, http.MethodPost,
				"http://unix/api/workspaces/"+created.WorkspaceID+"/terminals/"+string(created.ID)+
					"/attach-ticket?profile=default",
				[]byte(`{"mode":"write"}`), nil,
			)
			if reattachResp.StatusCode != http.StatusConflict {
				t.Fatalf(
					"reattach status = %d, want 409; body=%s",
					reattachResp.StatusCode,
					readAndCloseHTTPBody(t, reattachResp),
				)
			}
			var errBody contract.TerminalErrorResponse
			decodeHTTPJSON(t, reattachResp, &errBody)
			if errBody.Error.Code != "terminal_exited" {
				t.Fatalf("reattach code = %q, want terminal_exited", errBody.Error.Code)
			}
		},
	)

	t.Run(
		"Should return structured errors for invalid cwd, missing terminal, recording conflicts, and dead signals",
		func(t *testing.T) {
			t.Parallel()
			runtime := newIntegrationRuntime(t)
			workspaceID := createUDSTerminalWorkspace(t, runtime)

			// Empty collections on a fresh workspace.
			listResp := mustUnixRequest(t, runtime.client, http.MethodGet,
				"http://unix/api/workspaces/"+workspaceID+"/terminals?profile=default", nil, nil)
			if listResp.StatusCode != http.StatusOK {
				t.Fatalf("empty list status = %d; body=%s", listResp.StatusCode, readAndCloseHTTPBody(t, listResp))
			}
			var emptyList contract.TerminalListResponse
			decodeHTTPJSON(t, listResp, &emptyList)
			if len(emptyList.Terminals) != 0 {
				t.Fatalf("empty terminals = %#v, want empty", emptyList.Terminals)
			}
			journalResp := mustUnixRequest(t, runtime.client, http.MethodGet,
				"http://unix/api/workspaces/"+workspaceID+"/terminals/journal?profile=default", nil, nil)
			if journalResp.StatusCode != http.StatusOK {
				t.Fatalf(
					"empty journal status = %d; body=%s",
					journalResp.StatusCode,
					readAndCloseHTTPBody(t, journalResp),
				)
			}
			var emptyJournal contract.TerminalJournalResponse
			decodeHTTPJSON(t, journalResp, &emptyJournal)
			if len(emptyJournal.Entries) != 0 || emptyJournal.Next != nil {
				t.Fatalf("empty journal = %#v, want empty/nil next", emptyJournal)
			}
			inputsResp := mustUnixRequest(t, runtime.client, http.MethodGet,
				"http://unix/api/workspaces/"+workspaceID+"/terminals/input-requests?profile=default", nil, nil)
			if inputsResp.StatusCode != http.StatusOK {
				t.Fatalf(
					"empty input-requests status = %d; body=%s",
					inputsResp.StatusCode,
					readAndCloseHTTPBody(t, inputsResp),
				)
			}
			var emptyInputs struct {
				Pending  []any `json:"pending"`
				Resolved []any `json:"resolved"`
			}
			decodeHTTPJSON(t, inputsResp, &emptyInputs)
			if len(emptyInputs.Pending) != 0 || len(emptyInputs.Resolved) != 0 {
				t.Fatalf("empty input requests = %#v, want empty", emptyInputs)
			}

			// Structured error codes for invalid_cwd (422) and terminal_not_found (404).
			invalidCwdResp := mustUnixRequest(t, runtime.client, http.MethodPost,
				"http://unix/api/workspaces/"+workspaceID+"/terminals?profile=default",
				[]byte(`{"cols":80,"rows":24,"cwd":"services/gone"}`), nil)
			if invalidCwdResp.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf(
					"invalid cwd status = %d, want 422; body=%s",
					invalidCwdResp.StatusCode,
					readAndCloseHTTPBody(t, invalidCwdResp),
				)
			}
			var invalidCwdErr contract.TerminalErrorResponse
			decodeHTTPJSON(t, invalidCwdResp, &invalidCwdErr)
			if invalidCwdErr.Error.Code != "invalid_cwd" {
				t.Fatalf("invalid cwd code = %q, want invalid_cwd", invalidCwdErr.Error.Code)
			}

			missingResp := mustUnixRequest(t, runtime.client, http.MethodGet,
				"http://unix/api/workspaces/"+workspaceID+"/terminals/term-doesnotexist?profile=default", nil, nil)
			if missingResp.StatusCode != http.StatusNotFound {
				t.Fatalf(
					"missing terminal status = %d, want 404; body=%s",
					missingResp.StatusCode,
					readAndCloseHTTPBody(t, missingResp),
				)
			}
			var missingErr contract.TerminalErrorResponse
			decodeHTTPJSON(t, missingResp, &missingErr)
			if missingErr.Error.Code != "terminal_not_found" {
				t.Fatalf("missing terminal code = %q, want terminal_not_found", missingErr.Error.Code)
			}

			// Recording start/duplicate/stop/idle conflicts + idempotent DELETE + dead signal conflict.
			shellFixture := filepath.Join(runtime.workspace, ".terminal-uds-flags.sh")
			if err := os.WriteFile(
				shellFixture,
				[]byte("#!/bin/sh\nprintf 'quote-one\\nquote-two\\n'\nexec /bin/sh\n"),
				0o700,
			); err != nil {
				t.Fatalf("WriteFile(flags fixture) error = %v", err)
			}
			created := createUDSTerminal(t, runtime, workspaceID, map[string]any{
				"cols": 80, "rows": 24, "shell": shellFixture, "title": "flag-matrix",
			})
			termBase := "http://unix/api/workspaces/" + created.WorkspaceID + "/terminals/" + string(created.ID)

			recStart := mustUnixRequest(
				t,
				runtime.client,
				http.MethodPost,
				termBase+"/recording?profile=default",
				[]byte(`{"action":"start"}`),
				nil,
			)
			if recStart.StatusCode != http.StatusOK {
				t.Fatalf("record start status = %d; body=%s", recStart.StatusCode, readAndCloseHTTPBody(t, recStart))
			}
			closeHTTPBody(t, recStart.Body)

			activityResp := mustUnixRequest(
				t,
				runtime.client,
				http.MethodGet,
				termBase+"/activity?profile=default",
				nil,
				nil,
			)
			var snapshot contract.TerminalActivityResponse
			decodeHTTPJSON(t, activityResp, &snapshot)
			if activityResp.StatusCode != http.StatusOK || activityResp.Header.Get("Cache-Control") != "no-store" ||
				snapshot.Activity.State != "busy" || !slices.Contains(snapshot.Activity.Reasons, "recording") {
				t.Fatalf("recording activity = %d, %+v", activityResp.StatusCode, snapshot)
			}
			conditional, err := json.Marshal(contract.TerminalCloseRequest{
				Signal: "HUP", IfIdleRevision: contract.TerminalIdleRevision(snapshot.Activity.Revision),
			})
			if err != nil {
				t.Fatal(err)
			}
			refused := mustUnixRequest(
				t,
				runtime.client,
				http.MethodDelete,
				termBase+"?profile=default",
				conditional,
				nil,
			)
			var refusal contract.TerminalErrorResponse
			decodeHTTPJSON(t, refused, &refusal)
			if refused.StatusCode != http.StatusConflict || refusal.Error.Code != "terminal_activity_changed" {
				t.Fatalf("conditional termination during recording = %d, %+v", refused.StatusCode, refusal)
			}

			recTwice := mustUnixRequest(
				t,
				runtime.client,
				http.MethodPost,
				termBase+"/recording?profile=default",
				[]byte(`{"action":"start"}`),
				nil,
			)
			if recTwice.StatusCode != http.StatusConflict {
				t.Fatalf("record start twice status = %d, want 409", recTwice.StatusCode)
			}
			var recTwiceErr contract.TerminalErrorResponse
			decodeHTTPJSON(t, recTwice, &recTwiceErr)
			if recTwiceErr.Error.Code != "recording_already_started" {
				t.Fatalf("record start twice code = %q, want recording_already_started", recTwiceErr.Error.Code)
			}

			recStop := mustUnixRequest(
				t,
				runtime.client,
				http.MethodPost,
				termBase+"/recording?profile=default",
				[]byte(`{"action":"stop"}`),
				nil,
			)
			if recStop.StatusCode != http.StatusOK {
				t.Fatalf("record stop status = %d; body=%s", recStop.StatusCode, readAndCloseHTTPBody(t, recStop))
			}
			closeHTTPBody(t, recStop.Body)

			recStopIdle := mustUnixRequest(
				t,
				runtime.client,
				http.MethodPost,
				termBase+"/recording?profile=default",
				[]byte(`{"action":"stop"}`),
				nil,
			)
			if recStopIdle.StatusCode != http.StatusConflict {
				t.Fatalf("record stop idle status = %d, want 409", recStopIdle.StatusCode)
			}
			var recIdleErr contract.TerminalErrorResponse
			decodeHTTPJSON(t, recStopIdle, &recIdleErr)
			if recIdleErr.Error.Code != "recording_not_active" {
				t.Fatalf("record stop idle code = %q, want recording_not_active", recIdleErr.Error.Code)
			}

			killOne := mustUnixRequest(
				t,
				runtime.client,
				http.MethodDelete,
				termBase+"?profile=default",
				[]byte(`{"signal":"HUP"}`),
				nil,
			)
			if killOne.StatusCode != http.StatusOK {
				t.Fatalf("first kill status = %d; body=%s", killOne.StatusCode, readAndCloseHTTPBody(t, killOne))
			}
			closeHTTPBody(t, killOne.Body)

			killTwo := mustUnixRequest(
				t,
				runtime.client,
				http.MethodDelete,
				termBase+"?profile=default",
				[]byte(`{"signal":"HUP"}`),
				nil,
			)
			if killTwo.StatusCode != http.StatusOK {
				t.Fatalf(
					"idempotent second kill status = %d; body=%s",
					killTwo.StatusCode,
					readAndCloseHTTPBody(t, killTwo),
				)
			}
			var killPayload struct {
				Exit struct {
					Cause string `json:"cause"`
				} `json:"exit"`
			}
			decodeHTTPJSON(t, killTwo, &killPayload)
			if killPayload.Exit.Cause != "exited" && killPayload.Exit.Cause != "signaled" {
				t.Fatalf("idempotent kill cause = %q, want exited or signaled", killPayload.Exit.Cause)
			}

			signalDead := mustUnixRequest(
				t,
				runtime.client,
				http.MethodPost,
				termBase+"/signal?profile=default",
				[]byte(`{"signal":"INT"}`),
				nil,
			)
			if signalDead.StatusCode != http.StatusConflict {
				t.Fatalf(
					"signal dead status = %d, want 409; body=%s",
					signalDead.StatusCode,
					readAndCloseHTTPBody(t, signalDead),
				)
			}
			var signalErr contract.TerminalErrorResponse
			decodeHTTPJSON(t, signalDead, &signalErr)
			if signalErr.Error.Code != "terminal_exited" {
				t.Fatalf("signal dead code = %q, want terminal_exited", signalErr.Error.Code)
			}
		},
	)
}

func createUDSTerminalWorkspace(t *testing.T, runtime integrationRuntime) string {
	t.Helper()
	body, err := json.Marshal(contract.CreateWorkspaceRequest{RootDir: runtime.workspace})
	if err != nil {
		t.Fatalf("json.Marshal(create workspace) error = %v", err)
	}
	resp := mustUnixRequest(t, runtime.client, http.MethodPost, "http://unix/api/workspaces", body, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create workspace status = %d; body=%s", resp.StatusCode, readAndCloseHTTPBody(t, resp))
	}
	var payload contract.WorkspaceResponse
	decodeHTTPJSON(t, resp, &payload)
	if payload.Workspace.ID == "" {
		t.Fatal("created workspace id is empty")
	}
	return payload.Workspace.ID
}

func createUDSTerminal(
	t *testing.T,
	runtime integrationRuntime,
	workspaceID string,
	request map[string]any,
) contract.TerminalInfoPayload {
	t.Helper()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("json.Marshal(create terminal) error = %v", err)
	}
	resp := mustUnixRequest(
		t, runtime.client, http.MethodPost,
		"http://unix/api/workspaces/"+workspaceID+"/terminals?profile=default",
		body, nil,
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create terminal status = %d; body=%s", resp.StatusCode, readAndCloseHTTPBody(t, resp))
	}
	var payload contract.TerminalResponse
	decodeHTTPJSON(t, resp, &payload)
	return payload.Terminal
}

func dialUDSTerminalWriteStream(
	t *testing.T,
	runtime integrationRuntime,
	workspaceID, terminalID string,
) *websocket.Conn {
	t.Helper()
	ticketResp := mustUnixRequest(
		t, runtime.client, http.MethodPost,
		"http://unix/api/workspaces/"+workspaceID+"/terminals/"+terminalID+"/attach-ticket?profile=default",
		[]byte(`{"mode":"write"}`), nil,
	)
	if ticketResp.StatusCode != http.StatusCreated {
		t.Fatalf("mint ticket status = %d; body=%s", ticketResp.StatusCode, readAndCloseHTTPBody(t, ticketResp))
	}
	var ticket contract.TerminalAttachTicketResponse
	decodeHTTPJSON(t, ticketResp, &ticket)

	streamURL := "ws://unix/api/workspaces/" + workspaceID + "/terminals/" + terminalID +
		"/stream?mode=write&flow=ack&ticket=" + ticket.Ticket
	dialer := websocket.Dialer{
		Subprotocols: []string{terminalwire.Subprotocol},
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var netDialer net.Dialer
			return netDialer.DialUnix(ctx, "unix", nil, &net.UnixAddr{Name: runtime.socket, Net: "unix"})
		},
	}
	dialCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	conn, resp, err := dialer.DialContext(dialCtx, streamURL, nil)
	cancel()
	if err != nil {
		if resp != nil && resp.Body != nil {
			t.Fatalf("DialContext(terminal stream) error = %v; body=%s", err, readAndCloseHTTPBody(t, resp))
		}
		t.Fatalf("DialContext(terminal stream) error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			t.Errorf("terminal websocket Close() error = %v", closeErr)
		}
	})
	if frame := readUDSTerminalServerFrame(t, conn); frame.Op != terminalwire.ServerOpAttached {
		t.Fatalf("first terminal opcode = 0x%02x, want ATTACHED", frame.Op)
	}
	return conn
}

func writeUDSTerminalClientFrame(t *testing.T, conn *websocket.Conn, frame terminalwire.Frame) {
	t.Helper()
	encoded, err := terminalwire.EncodeClient(frame)
	if err != nil {
		t.Fatalf("EncodeClient() error = %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, encoded); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}
}

func waitForUDSTerminalClosed(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline(detach close) error = %v", err)
	}
	for {
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
				t.Fatalf("terminal stream did not close after DETACH: %v", err)
			}
			return
		}
		if messageType != websocket.BinaryMessage {
			continue
		}
		frame, decodeErr := terminalwire.DecodeServer(payload)
		if decodeErr != nil {
			t.Fatalf("terminalwire.DecodeServer(detach close) error = %v", decodeErr)
		}
		if frame.Op == terminalwire.ServerOpError {
			t.Fatalf("terminal returned ERROR while closing after DETACH: %s", string(frame.Payload))
		}
	}
}

func waitForUDSTerminalOutput(t *testing.T, conn *websocket.Conn, needle string) {
	t.Helper()
	waitForUDSTerminalOutputUntil(t, conn, needle, time.Now().Add(5*time.Second))
}

func waitForUDSTerminalOutputUntil(t *testing.T, conn *websocket.Conn, needle string, deadline time.Time) {
	t.Helper()
	var buf bytes.Buffer
	for time.Now().Before(deadline) {
		frame := readUDSTerminalServerFrameUntil(t, conn, deadline)
		if frame.Op == terminalwire.ServerOpExit {
			t.Fatalf("terminal exited early before %q; exit=%s output=%q", needle, string(frame.Payload), buf.String())
		}
		if frame.Op == terminalwire.ServerOpError {
			t.Fatalf("terminal error before %q; error=%s output=%q", needle, string(frame.Payload), buf.String())
		}
		if frame.Op == terminalwire.ServerOpOutput {
			buf.Write(frame.Payload)
			if strings.Contains(buf.String(), needle) {
				return
			}
		}
	}
	t.Fatalf("terminal stream did not emit %q; got %q", needle, buf.String())
}

func readUDSTerminalServerFrame(t *testing.T, connection *websocket.Conn) terminalwire.Frame {
	t.Helper()
	return readUDSTerminalServerFrameUntil(t, connection, time.Now().Add(3*time.Second))
}

func readUDSTerminalServerFrameUntil(
	t *testing.T,
	connection *websocket.Conn,
	maxDeadline time.Time,
) terminalwire.Frame {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	if maxDeadline.Before(deadline) {
		deadline = maxDeadline
	}
	if err := connection.SetReadDeadline(deadline); err != nil {
		t.Fatalf("SetReadDeadline(terminal frame) error = %v", err)
	}
	messageType, encoded, err := connection.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage(terminal frame) error = %v", err)
	}
	if messageType != websocket.BinaryMessage {
		t.Fatalf("terminal message type = %d, want binary", messageType)
	}
	frame, err := terminalwire.DecodeServer(encoded)
	if err != nil {
		t.Fatalf("terminalwire.DecodeServer() error = %v", err)
	}
	return frame
}
