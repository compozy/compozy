//go:build integration

package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminaljournal "github.com/compozy/compozy/internal/terminal/journal"
	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func TestTerminalWireShouldCompleteRealLifecycle(t *testing.T) {
	t.Run("Should complete a real terminal lifecycle over HTTP and WebSocket", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := compozyconfig.EnsureHomeLayout(home); err != nil {
			t.Fatal(err)
		}
		database, err := globaldb.OpenGlobalDB(t.Context(), home.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := database.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		resolver, err := workspacepkg.NewResolver(database, workspacepkg.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		registered, err := resolver.Register(
			t.Context(),
			workspacepkg.RegisterOptions{RootDir: root, Name: "terminal-wire"},
		)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := resolver.Resolve(t.Context(), registered.ID)
		if err != nil {
			t.Fatal(err)
		}
		pool, err := workspacedb.NewPool(home.HomeDir, func(context.Context, string) (workspacedb.ResolvedRoot, error) {
			return workspacedb.ResolvedRoot{RootDir: root, WorkspaceID: resolved.WorkspaceID}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := pool.Close(context.Background()); err != nil {
				t.Errorf("Close(workspace pool): %v", err)
			}
		})
		journal, err := terminaljournal.New(
			t.Context(),
			terminaljournal.Options{Databases: pool, HomeDir: home.HomeDir},
		)
		if err != nil {
			t.Fatal(err)
		}
		var clockOffset atomic.Int64
		manager, err := terminalpkg.NewManager(
			terminalpkg.WithClock(func() time.Time { return time.Now().Add(time.Duration(clockOffset.Load())) }),
			terminalpkg.WithJournal(journal),
			terminalpkg.WithWorkspaceResolver(resolver),
		)
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		if err := manager.Start(context.Background()); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := manager.Shutdown(ctx); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		handlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "httpapi", Terminal: manager})
		router := gin.New()
		router.POST("/api/workspaces/:workspace_id/terminals", handlers.CreateTerminal)
		router.POST("/api/workspaces/:workspace_id/terminals/:id/attach-ticket", handlers.MintTerminalAttachTicket)
		router.GET("/api/workspaces/:workspace_id/terminals/:id/stream", handlers.StreamTerminal)
		router.GET("/api/workspaces/:workspace_id/terminals/:id/activity", handlers.GetTerminalActivity)
		router.DELETE("/api/workspaces/:workspace_id/terminals/:id", handlers.DeleteTerminal)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		// The HTTP composition always hands the core the effective bound host; the harness must
		// mirror that, or a same-origin browser request has no target to be compatible with.
		handlers.Config.HTTP.Host = strings.TrimPrefix(server.URL, "http://")

		created := terminalTestJSONRequest(t, server.Client(), http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals", `{"shell":"sh","cols":80,"rows":24}`)
		var createResponse struct {
			Terminal struct {
				ID string `json:"id"`
			} `json:"terminal"`
		}
		if err := json.Unmarshal(created, &createResponse); err != nil {
			t.Fatalf("decode create response: %v; body=%s", err, created)
		}
		if createResponse.Terminal.ID == "" {
			t.Fatalf("create terminal id is empty; body=%s", created)
		}

		terminalURL := server.URL + "/api/workspaces/" + registered.ID + "/terminals/" + createResponse.Terminal.ID
		terminalCheckGuardedClose(t, server.Client(), terminalURL)

		ticketBody := terminalTestJSONRequest(t, server.Client(), http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals/"+createResponse.Terminal.ID+"/attach-ticket",
			`{"mode":"write"}`)
		var ticketResponse struct {
			Ticket string `json:"ticket"`
		}
		if err := json.Unmarshal(ticketBody, &ticketResponse); err != nil {
			t.Fatalf("decode ticket response: %v", err)
		}
		// A separately minted ticket expires according to the service clock before claim.
		expiredBody := terminalTestJSONRequest(
			t,
			server.Client(),
			http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals/"+createResponse.Terminal.ID+"/attach-ticket",
			`{"mode":"write"}`,
		)
		var expiredTicket struct {
			Ticket string `json:"ticket"`
		}
		if err := json.Unmarshal(expiredBody, &expiredTicket); err != nil {
			t.Fatal(err)
		}
		clockOffset.Store(int64(31 * time.Second))
		expiredURL := "ws" + strings.TrimPrefix(
			server.URL,
			"http",
		) + "/api/workspaces/" + registered.ID + "/terminals/" + createResponse.Terminal.ID + "/stream?mode=write&ticket=" + expiredTicket.Ticket
		expiredConn, expiredResponse, expiredErr := (&websocket.Dialer{Subprotocols: []string{terminalwire.Subprotocol}}).Dial(
			expiredURL,
			nil,
		)
		clockOffset.Store(0)
		if expiredErr == nil {
			_ = expiredConn.Close()
			t.Fatal("expired ticket upgraded")
		}
		if expiredResponse == nil {
			t.Fatalf("expired ticket response missing: %v", expiredErr)
		}
		var expiredPayload contract.TerminalErrorResponse
		if err := json.NewDecoder(expiredResponse.Body).Decode(&expiredPayload); err != nil {
			t.Fatal(err)
		}
		_ = expiredResponse.Body.Close()
		if expiredResponse.StatusCode != http.StatusForbidden ||
			expiredPayload.Error.Code != string(terminalpkg.ErrorCodeTicketExpired) {
			t.Fatalf("expired ticket status/code = %d/%s", expiredResponse.StatusCode, expiredPayload.Error.Code)
		}

		// Exercise the same handler over an actual Unix socket, including ticket claim.
		udsHandlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "udsapi", Terminal: manager})
		udsRouter := gin.New()
		udsRouter.GET("/api/workspaces/:workspace_id/terminals/:id/stream", udsHandlers.StreamTerminal)
		// Linux caps a Unix socket path at 108 bytes, and CI's GOTMPDIR makes a nested
		// t.TempDir() too long for it, so the socket gets a short direct path instead.
		socketDir, err := os.MkdirTemp("", "ct")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
		listener, err := net.Listen("unix", filepath.Join(socketDir, "t.sock"))
		if err != nil {
			t.Fatal(err)
		}
		udsServer := httptest.NewUnstartedServer(udsRouter)
		_ = udsServer.Listener.Close()
		udsServer.Listener = listener
		udsServer.Start()
		t.Cleanup(udsServer.Close)
		udsTicketBody := terminalTestJSONRequest(
			t,
			server.Client(),
			http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals/"+createResponse.Terminal.ID+"/attach-ticket",
			`{"mode":"read"}`,
		)
		var udsTicket struct {
			Ticket string `json:"ticket"`
		}
		if err := json.Unmarshal(udsTicketBody, &udsTicket); err != nil {
			t.Fatal(err)
		}
		udsDialer := websocket.Dialer{
			Subprotocols: []string{terminalwire.Subprotocol},
			NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", listener.Addr().String())
			},
		}
		udsURL := "ws://localhost/api/workspaces/" + registered.ID + "/terminals/" + createResponse.Terminal.ID + "/stream?mode=read&ticket=" + udsTicket.Ticket
		udsConn, udsResponse, err := udsDialer.DialContext(t.Context(), udsURL, nil)
		if err != nil {
			t.Fatalf("UDS dial: %v, response: %v", err, udsResponse)
		}
		if udsResponse.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("UDS status = %d", udsResponse.StatusCode)
		}
		if frame := terminalReadServerFrame(t, udsConn); frame.Op != terminalwire.ServerOpAttached {
			t.Fatalf("UDS first opcode = %d", frame.Op)
		}
		if err := udsConn.Close(); err != nil {
			t.Fatal(err)
		}

		wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/workspaces/" + registered.ID + "/terminals/" +
			createResponse.Terminal.ID + "/stream?mode=write&flow=ack&ticket=" + ticketResponse.Ticket
		dialer := websocket.Dialer{Subprotocols: []string{terminalwire.Subprotocol}}
		// gorilla injects an Origin derived from the URL unless the caller supplies the header,
		// so an empty value is what makes this a genuinely native request with no browser metadata.
		headers := http.Header{"Host": []string{"10.0.2.2"}, "Origin": []string{""}}
		// Rejections before claim must leave the same ticket usable by the next request.
		for _, tc := range []struct {
			name      string
			origin    string
			protocols []string
			status    int
		}{
			{"cross origin", "http://attacker.example", []string{terminalwire.Subprotocol}, http.StatusForbidden},
			{"null origin", "null", []string{terminalwire.Subprotocol}, http.StatusForbidden},
			{"missing protocol", "", nil, http.StatusUpgradeRequired},
			{"wrong protocol", "", []string{"compozy.terminal.v1"}, http.StatusUpgradeRequired},
		} {
			t.Run(tc.name, func(t *testing.T) {
				d := websocket.Dialer{Subprotocols: tc.protocols}
				h := http.Header{}
				if tc.origin != "" {
					h.Set("Origin", tc.origin)
				}
				c, resp, dialErr := d.Dial(wsURL, h)
				if dialErr == nil {
					_ = c.Close()
					t.Fatal("unexpected upgrade")
				}
				if resp == nil {
					t.Fatalf("missing response: %v", dialErr)
				}
				defer resp.Body.Close()
				if resp.StatusCode != tc.status {
					t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
				}
			})
		}
		conn, response, err := dialer.Dial(wsURL, headers)
		if err != nil {
			if response != nil && response.Body != nil {
				body, readErr := io.ReadAll(response.Body)
				closeErr := response.Body.Close()
				t.Fatalf("Dial() error = %v, read error = %v, close error = %v, body=%s", err, readErr, closeErr, body)
			}
			t.Fatalf("Dial() error = %v", err)
		}
		t.Cleanup(func() {
			if err := conn.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("websocket Close() error = %v", err)
			}
		})
		if response.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("upgrade status = %d, want 101", response.StatusCode)
		}
		if conn.Subprotocol() != terminalwire.Subprotocol {
			t.Fatalf("negotiated subprotocol = %q, want %q", conn.Subprotocol(), terminalwire.Subprotocol)
		}
		attached := terminalReadServerFrame(t, conn)
		if attached.Op != terminalwire.ServerOpAttached {
			t.Fatalf("first opcode = 0x%02x, want ATTACHED", attached.Op)
		}
		browserTicketBody := terminalTestJSONRequest(
			t, server.Client(), http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals/"+createResponse.Terminal.ID+"/attach-ticket",
			`{"mode":"read"}`,
		)
		var browserTicket struct {
			Ticket string `json:"ticket"`
		}
		if err := json.Unmarshal(browserTicketBody, &browserTicket); err != nil {
			t.Fatalf("decode browser ticket response: %v", err)
		}
		browserURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/workspaces/" + registered.ID +
			"/terminals/" + createResponse.Terminal.ID + "/stream?mode=read&ticket=" + browserTicket.Ticket
		browserConn, browserResponse, err := dialer.Dial(browserURL, http.Header{"Origin": []string{server.URL}})
		if err != nil {
			t.Fatalf("same-origin browser dial: %v, response: %v", err, browserResponse)
		}
		if browserResponse.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("same-origin browser status = %d, want 101", browserResponse.StatusCode)
		}
		if frame := terminalReadServerFrame(t, browserConn); frame.Op != terminalwire.ServerOpAttached {
			t.Fatalf("same-origin browser first opcode = 0x%02x, want ATTACHED", frame.Op)
		}
		if err := browserConn.Close(); err != nil {
			t.Fatalf("close same-origin browser connection: %v", err)
		}
		reused, reusedResponse, reuseErr := dialer.Dial(wsURL, headers)
		if reuseErr == nil {
			closeErr := reused.Close()
			t.Fatalf("reused ticket opened a second stream; close error = %v", closeErr)
		}
		if reusedResponse == nil || reusedResponse.Body == nil {
			t.Fatalf("reused ticket response = %#v, error = %v", reusedResponse, reuseErr)
		}
		reusedBody, readErr := io.ReadAll(reusedResponse.Body)
		closeErr := reusedResponse.Body.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read/close reused ticket response errors = %v / %v", readErr, closeErr)
		}
		var reusedError contract.TerminalErrorResponse
		if err := json.Unmarshal(reusedBody, &reusedError); err != nil {
			t.Fatalf("decode reused ticket response: %v; body=%s", err, reusedBody)
		}
		if reusedResponse.StatusCode != http.StatusForbidden || reusedError.Error.Code != "ticket_invalid" {
			t.Fatalf(
				"reused ticket status/error = %d/%#v, want 403/ticket_invalid",
				reusedResponse.StatusCode,
				reusedError,
			)
		}
		input, err := terminalwire.EncodeClient(
			terminalwire.Frame{Op: terminalwire.ClientOpInput, Payload: []byte("echo wire-ok\n")},
		)
		if err != nil {
			t.Fatalf("EncodeClient(INPUT) error = %v", err)
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, input); err != nil {
			t.Fatalf("WriteMessage(INPUT) error = %v", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		foundEcho := false
		for time.Now().Before(deadline) {
			frame := terminalReadServerFrame(t, conn)
			if frame.Op == terminalwire.ServerOpOutput && bytes.Contains(frame.Payload, []byte("wire-ok")) {
				foundEcho = true
				break
			}
		}
		if !foundEcho {
			t.Fatal("terminal stream did not echo input")
		}
		terminalCheckNestedRawInput(t, conn)
		resize, err := terminalwire.EncodeClient(
			terminalwire.Frame{Op: terminalwire.ClientOpResize, Payload: json.RawMessage(`{"cols":100,"rows":30}`)},
		)
		if err != nil {
			t.Fatalf("EncodeClient(RESIZE) error = %v", err)
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, resize); err != nil {
			t.Fatalf("WriteMessage(RESIZE) error = %v", err)
		}
		for {
			frame := terminalReadServerFrame(t, conn)
			if frame.Op == terminalwire.ServerOpResized {
				break
			}
		}
		terminalTestJSONRequest(t, server.Client(), http.MethodDelete,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals/"+createResponse.Terminal.ID, `{"signal":"HUP"}`)
		for {
			frame := terminalReadServerFrame(t, conn)
			if frame.Op == terminalwire.ServerOpExit {
				break
			}
		}

		secondCreated := terminalTestJSONRequest(t, server.Client(), http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals", `{"shell":"sh","cols":80,"rows":24}`)
		if err := json.Unmarshal(secondCreated, &createResponse); err != nil {
			t.Fatalf("decode second create response: %v", err)
		}
		secondTicket := terminalTestJSONRequest(t, server.Client(), http.MethodPost,
			server.URL+"/api/workspaces/"+registered.ID+"/terminals/"+createResponse.Terminal.ID+"/attach-ticket",
			`{"mode":"read"}`)
		if err := json.Unmarshal(secondTicket, &ticketResponse); err != nil {
			t.Fatalf("decode second ticket response: %v", err)
		}
		secondURL := "ws" + strings.TrimPrefix(
			server.URL,
			"http",
		) + "/api/workspaces/" + registered.ID + "/terminals/" +
			createResponse.Terminal.ID + "/stream?mode=read&flow=drop&ticket=" + ticketResponse.Ticket
		secondConn, secondResponse, err := dialer.Dial(secondURL, headers)
		if err != nil {
			if secondResponse != nil && secondResponse.Body != nil {
				body, readErr := io.ReadAll(secondResponse.Body)
				closeErr := secondResponse.Body.Close()
				t.Fatalf(
					"second Dial() error = %v, read error = %v, close error = %v, body=%s",
					err,
					readErr,
					closeErr,
					body,
				)
			}
			t.Fatalf("second Dial() error = %v", err)
		}
		t.Cleanup(func() {
			if err := secondConn.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("second websocket Close() error = %v", err)
			}
		})
		if frame := terminalReadServerFrame(t, secondConn); frame.Op != terminalwire.ServerOpAttached {
			t.Fatalf("second first opcode = 0x%02x, want ATTACHED", frame.Op)
		}
		shutdownDone := make(chan error, 1)
		go func() {
			shutdownCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			shutdownDone <- handlers.ShutdownTerminalStreams(shutdownCtx)
		}()
		if err := secondConn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatalf("second SetReadDeadline() error = %v", err)
		}
		for {
			messageType, encoded, readErr := secondConn.ReadMessage()
			if readErr != nil {
				err = readErr
				break
			}
			if messageType != websocket.BinaryMessage {
				t.Fatalf("shutdown-drain message type = %d, want binary", messageType)
			}
			if _, decodeErr := terminalwire.DecodeServer(encoded); decodeErr != nil {
				t.Fatalf("DecodeServer(shutdown-drain) error = %v", decodeErr)
			}
		}
		if !websocket.IsCloseError(err, websocket.CloseGoingAway) {
			t.Fatalf("ReadMessage(shutdown) error = %v, want GoingAway", err)
		}
		if closeErr, ok := err.(*websocket.CloseError); !ok || closeErr.Text != "daemon shutdown" {
			t.Fatalf("shutdown close = %#v, want daemon shutdown reason", err)
		}
		if err := <-shutdownDone; err != nil {
			t.Fatalf("ShutdownTerminalStreams() error = %v", err)
		}
	})
}

// A shell without prompt markers cannot authorize a silent close. The same
// terminal must remain attachable after every failed conditional request.
func terminalCheckGuardedClose(t *testing.T, client *http.Client, terminalURL string) {
	t.Helper()
	payload := terminalTestJSONRequest(t, client, http.MethodGet, terminalURL+"/activity", "")
	var observed contract.TerminalActivityResponse
	if err := json.Unmarshal(payload, &observed); err != nil || observed.Activity.Revision == "" ||
		observed.Activity.State == "idle" {
		t.Fatalf("unverified sh activity = %s, %v", payload, err)
	}
	for _, tc := range []struct {
		body   string
		status int
		code   string
	}{
		{fmt.Sprintf(`{"signal":"HUP","if_idle_revision":%q}`, observed.Activity.Revision),
			http.StatusConflict, "terminal_activity_changed"},
		{`{"signal":"HUP","if_idle_revision":null}`, http.StatusBadRequest, "invalid_request"},
		{`{"signal":"HUP","if_idle_revision":""}`, http.StatusBadRequest, "invalid_request"},
		{`{"signal":"HUP","if_idle_revision":"  \t "}`, http.StatusBadRequest, "invalid_request"},
		{`{"signal":"KILL","if_idle_revision":"guard"}`, http.StatusBadRequest, "invalid_request"},
		{`{"signal":"HUP","if_idle_revison":"guard"}`, http.StatusBadRequest, "invalid_request"},
		{`{} {"if_idle_revision":"guard"}`, http.StatusBadRequest, "invalid_request"},
	} {
		request, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			terminalURL,
			strings.NewReader(tc.body),
		)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		var result contract.TerminalErrorResponse
		decodeErr := json.NewDecoder(response.Body).Decode(&result)
		closeErr := response.Body.Close()
		if decodeErr != nil || closeErr != nil || response.StatusCode != tc.status || result.Error.Code != tc.code {
			t.Fatalf(
				"DELETE %s = %d, %+v, decode %v, close %v",
				tc.body,
				response.StatusCode,
				result,
				decodeErr,
				closeErr,
			)
		}
	}
}

func terminalTestJSONRequest(t *testing.T, client *http.Client, method, target, body string) []byte {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest(%s) error = %v", method, err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("Do(%s) error = %v", method, err)
	}
	payload, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read/close %s response errors = %v / %v", method, readErr, closeErr)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		t.Fatalf("%s %s status = %d, body=%s", method, target, response.StatusCode, payload)
	}
	return payload
}

func terminalReadServerFrame(t *testing.T, conn *websocket.Conn) terminalwire.Frame {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline() error = %v", err)
	}
	messageType, encoded, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage() error = %v", err)
	}
	if messageType != websocket.BinaryMessage {
		t.Fatalf("message type = %d, want binary", messageType)
	}
	frame, err := terminalwire.DecodeServer(encoded)
	if err != nil {
		t.Fatalf("DecodeServer() error = %v, encoded=%s", err, fmt.Sprintf("%x", encoded))
	}
	return frame
}

func terminalCheckNestedRawInput(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	write := func(input string) {
		t.Helper()
		encoded, err := terminalwire.EncodeClient(
			terminalwire.Frame{Op: terminalwire.ClientOpInput, Payload: []byte(input)},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, encoded); err != nil {
			t.Fatal(err)
		}
	}
	readUntil := func(want string) {
		t.Helper()
		var output strings.Builder
		for !strings.Contains(output.String(), want) {
			frame := terminalReadServerFrame(t, conn)
			if frame.Op == terminalwire.ServerOpRedactedInput {
				t.Fatal("nested raw shell emitted a hidden-input marker")
			}
			if frame.Op == terminalwire.ServerOpOutput {
				output.Write(frame.Payload)
			}
		}
	}
	write("PS1=nested-$((620+8))'> ' bash --noprofile --norc -i\n")
	readUntil("nested-628> ")
	for _, character := range []string{"a", "b", "c"} {
		write(character)
		readUntil(character)
	}
	write("\x15exit\n")
}
