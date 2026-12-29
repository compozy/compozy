package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
)

func TestUnixSocketClientActionableDaemonErrors(t *testing.T) {
	t.Parallel()

	t.Run("Should include daemon start guidance when socket is missing", func(t *testing.T) {
		t.Parallel()

		root, err := os.MkdirTemp("/tmp", "compozy-sock-")
		if err != nil {
			t.Fatalf("os.MkdirTemp() error = %v", err)
		}
		t.Cleanup(func() {
			if removeErr := os.RemoveAll(root); removeErr != nil {
				t.Errorf("os.RemoveAll(%q) error = %v", root, removeErr)
			}
		})
		socketPath := filepath.Join(root, "compozy.sock")
		client, err := NewClient(LocalClientTarget(socketPath))
		if err != nil {
			t.Fatalf("NewClient() error = %v", err)
		}

		_, err = client.DaemonStatus(t.Context())
		if err == nil {
			t.Fatal("DaemonStatus() error = nil, want missing daemon socket failure")
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("DaemonStatus() error = %v, want os.ErrNotExist in chain", err)
		}
		assertDaemonUnavailableDiagnostic(t, err, socketPath)
	})

	t.Run("Should include daemon start guidance when socket refuses connection", func(t *testing.T) {
		t.Parallel()

		socketPath := "/tmp/compozy-stale.sock"
		client := &daemonClient{
			target: LocalClientTarget(socketPath),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					return nil, &url.Error{
						Op:  "Get",
						URL: baseURL + "/api/status",
						Err: syscall.ECONNREFUSED,
					}
				}),
			},
		}

		_, err := client.DaemonStatus(t.Context())
		if err == nil {
			t.Fatal("DaemonStatus() error = nil, want stale daemon socket failure")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			t.Fatalf("DaemonStatus() error = %v, want syscall.ECONNREFUSED in chain", err)
		}
		assertDaemonUnavailableDiagnostic(t, err, socketPath)
	})
}

func TestClientTimeoutDiagnostic(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name       string
		method     string
		sendHeader bool
		wantChange bool
	}{
		{name: "Should explain a read without an answer", method: http.MethodGet},
		{name: "Should warn that a change can be complete", method: http.MethodPost, wantChange: true},
		{name: "Should explain a body that stops", method: http.MethodPost, sendHeader: true, wantChange: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					return
				}
				if testCase.sendHeader {
					w.WriteHeader(http.StatusOK)
					if err := http.NewResponseController(w).Flush(); err != nil {
						return
					}
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			client := testDaemonHTTPClient(t, server)
			client.httpClient.Timeout = 50 * time.Millisecond

			var response map[string]any
			err := client.doJSON(t.Context(), testCase.method, "/api/example", nil, struct{}{}, &response)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("doJSON() error = %v, want context.DeadlineExceeded in chain", err)
			}
			structured, ok := errors.AsType[*StructuredError](err)
			if !ok || structured.Item.Code != contract.CodeDaemonRequestTimeout ||
				structured.Item.SuggestedCommand != "compozy status" {
				t.Fatalf("doJSON() error = %#v, want a request timeout with a next command", err)
			}
			for _, want := range []string{"/api/example", "50ms", "client.request_timeout", ClientRequestTimeoutEnv} {
				assertErrorContains(t, err, want)
			}
			if got := strings.Contains(err.Error(), "can still complete the change"); got != testCase.wantChange {
				t.Fatalf("error mentions a complete change = %t, want %t: %v", got, testCase.wantChange, err)
			}
			if got := cliExitCodeForError(err); got != agentidentity.ExitUnavailable {
				t.Fatalf("exit code = %d, want %d", got, agentidentity.ExitUnavailable)
			}
		})
	}

	t.Run("Should explain a hosted catalog read that exceeds the configured limit", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Timeout: 3 * time.Minute},
			streamClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return nil, context.DeadlineExceeded
			})},
		}
		_, err := client.hostedMCPStreamSnapshot(t.Context(), "bind-1")
		structured, ok := errors.AsType[*StructuredError](err)
		if !ok || structured.Item.Code != contract.CodeDaemonRequestTimeout {
			t.Fatalf("hostedMCPStreamSnapshot() error = %#v, want a request timeout", err)
		}
		assertErrorContains(t, err, "3m0s")
		if client.streamClient.Timeout != 0 {
			t.Fatal("the catalog read changed the timeout of the shared stream client")
		}
	})
}

func assertDaemonUnavailableDiagnostic(t *testing.T, err error, socketPath string) {
	t.Helper()

	structured, structuredMatched := errors.AsType[*StructuredError](err)
	if !structuredMatched {
		t.Fatalf("DaemonStatus() error = %T, want *StructuredError", err)
	}
	if structured.Item.Code != contract.CodeDaemonUnavailable {
		t.Fatalf("StructuredError.Code = %q, want %q", structured.Item.Code, contract.CodeDaemonUnavailable)
	}
	if structured.Item.SuggestedCommand != "compozy daemon start" {
		t.Fatalf("StructuredError.SuggestedCommand = %q, want compozy daemon start", structured.Item.SuggestedCommand)
	}
	if structured.Item.Evidence["socket_path"] != socketPath {
		t.Fatalf(
			"StructuredError.Evidence[socket_path] = %#v, want %q",
			structured.Item.Evidence["socket_path"],
			socketPath,
		)
	}
	if got := agentidentity.ExitCodeForError(err); got != agentidentity.ExitUnavailable {
		t.Fatalf("ExitCodeForError() = %d, want %d", got, agentidentity.ExitUnavailable)
	}
}
