package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"syscall"
	"time"

	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/fileutil"
	"golang.org/x/sys/execabs"

	apitest "github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// UT-002 and UT-014 exercise mixed inputs at the native tool boundary.
func TestNativeSideAttachments(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a FIFO without waiting for a writer", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("requires a Unix FIFO")
		}
		root := t.TempDir()
		path := filepath.Join(root, "pipe")
		if out, err := execabs.CommandContext(t.Context(), "mkfifo", path).CombinedOutput(); err != nil {
			t.Fatalf("mkfifo: %v %s", err, out)
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := readNativeAttachmentPath(t.Context(), []string{root}, path, 1024)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, fileutil.ErrNotRegular) {
				t.Fatalf("FIFO error = %v", err)
			}
		case <-time.After(2 * time.Second):
			writer, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
			<-done
			t.Fatal("FIFO waited for a writer")
		}
	})
	t.Run("Should capture a workspace file once and retain the source ID in order", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := filepath.Join(root, "question.txt")
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		id := "att_" + strings.Repeat("a", 64)
		manager := &apitest.StubSessionManager{
			SessionOwnerFn: func(context.Context, string) (store.SessionOwner, error) {
				return store.SessionOwner{
					SessionID:   "source",
					WorkspaceID: "ws-side",
					ProfileID:   store.DefaultProfileID,
				}, nil
			},
			OpenSideFn: func(_ context.Context, opts session.OpenSideOpts) (session.DeriveResult, error) {
				if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
					t.Fatal(err)
				}
				if opts.AgentName != "b" || opts.Runtime == nil || opts.Runtime.ReasoningEffort != "high" ||
					len(opts.Attachments) != 2 || opts.Attachments[0].SourceAttachmentID != id ||
					opts.Attachments[1].DisplayName != "question.txt" || string(opts.Attachments[1].Bytes) != "original" {
					t.Fatalf("side inputs = %+v", opts)
				}
				return session.DeriveResult{
					ChildSessionID:  "side",
					SourceSessionID: "source",
					Seed:            session.DeriveSeedReplay,
				}, nil
			},
		}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{
				Config:     compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}),
				Sessions:   manager,
				Workspaces: nativeTestWorkspaceServiceWithRoot(t, root),
			},
			nativeApproveAllPolicyInputs(),
		)
		data, err := json.Marshal(
			map[string]any{
				"session_id":      "source",
				"workspace":       "ws-side",
				"idempotency_key": "file-key",
				"agent_name":      "b",
				"runtime":         map[string]string{"reasoning_effort": "high"},
				"attachments":     []string{id, path},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionSideOpen, Input: data},
		)
		if err != nil {
			t.Fatal(err)
		}
		requireNativeStructuredContains(t, result, []byte(`"side_session_id":"side"`))
	})
}
