//go:build integration && !windows

package components_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/components"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

type renderFixture struct {
	registry  *extensionpkg.Registry
	extension *extensionpkg.Manager
	service   *components.Service
	hosted    *mcp.HostedService
	db        *sessiondb.SessionDB
	owner     store.SessionDBOwner
	counter   string
	bindID    string
	peer      mcp.PeerInfo
	turn      atomic.Value
}

func newRenderFixture(t *testing.T) *renderFixture {
	t.Helper()
	ctx := t.Context()
	paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := compozyconfig.EnsureHomeLayout(paths); err != nil {
		t.Fatal(err)
	}
	index, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "compozy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := index.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	f := &renderFixture{
		registry: extensionpkg.NewRegistry(index.DB(), extensionpkg.WithRegistryReadDB(index.ReadDB())),
		owner:    store.SessionDBOwner{SessionID: fixtureSession, WorkspaceID: "ws-fixture"},
		counter:  filepath.Join(t.TempDir(), "render.log"),
	}
	f.turn.Store("")
	f.install(t, "0.1.0")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	f.extension = extensionpkg.NewManager(f.registry, extensionpkg.WithHomePaths(paths), extensionpkg.WithLogger(logger))
	if err := f.extension.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.extension.Stop(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})

	f.db, err = sessiondb.OpenSessionDB(ctx, f.owner, filepath.Join(t.TempDir(), store.SessionDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	f.service = components.NewService(ctx, "dl_fixture", f, func() components.Renderer { return f.extension }, logger)
	t.Cleanup(func() {
		if err := f.service.Shutdown(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})

	provider, err := extensionpkg.NewExtensionToolProvider(f.registry, func() extensionpkg.ExtensionToolRuntime { return f.extension })
	if err != nil {
		t.Fatal(err)
	}
	registry, err := tools.NewRegistry(tools.WithProviders(provider), tools.WithPolicyInputs(tools.PolicyInputs{
		SystemPermissionMode: tools.PermissionModeApproveAll, ExternalDefault: tools.ExternalDefaultEnabled,
	}, tools.ToolsetCatalog{}))
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f.hosted, err = mcp.NewHostedService(&mcp.HostedConfig{
		Enabled: true, ExpectedBinary: executable, ComponentRenderer: f.service, Logger: logger,
		Registry:     func() tools.Registry { return remoteResultRegistry{registry} },
		ActiveTurnID: func(context.Context, string, string, int64) string { return f.turn.Load().(string) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.peer = mcp.PeerInfo{PID: os.Getpid(), UID: os.Getuid(), GID: os.Getgid(), ExecutablePath: executable, Supported: true}
	launch, err := f.hosted.Launch(ctx, mcp.HostedLaunchRequest{
		SessionID: fixtureSession, WorkspaceID: f.owner.WorkspaceID, ProfileID: store.DefaultProfileID, AgentName: "coder",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hosted.ArmLaunch(ctx, fixtureSession); err != nil {
		t.Fatal(err)
	}
	bind, err := f.hosted.Bind(ctx, mcp.HostedBindRequest{SessionID: fixtureSession, Nonce: launch.Args[len(launch.Args)-1]}, f.peer)
	if err != nil {
		t.Fatal(err)
	}
	f.bindID = bind.BindID
	t.Cleanup(func() { f.hosted.ReleaseBind(f.bindID) })
	return f
}

func (f *renderFixture) install(t *testing.T, version string) {
	t.Helper()
	src, err := os.ReadFile("testdata/render-fixture.ts")
	if err != nil {
		t.Fatal(err)
	}
	sdk, err := filepath.Abs("../../sdk/typescript/src")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src = []byte(strings.NewReplacer(
		"__SDK_ROOT__", filepath.ToSlash(sdk), "__FIXTURE_VERSION__", version, "__COUNTER_PATH__", f.counter,
	).Replace(string(src)))
	if err := os.WriteFile(filepath.Join(dir, "index.ts"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{
		"build":"bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
		"start":"node dist/index.cjs"
	}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := extensionpkg.BuildBundle(t.Context(), extensionpkg.BuildRequest{SourceDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.registry.Install(result.Manifest, result.GenerationDir, result.GenerationHash,
		extensionpkg.WithInstallReplaceExisting()); err != nil {
		t.Fatal(err)
	}
}

func (f *renderFixture) ClaimComponent(
	ctx context.Context, id string, record store.ComponentRecord,
) (store.ComponentRecord, bool, error) {
	if id != f.owner.SessionID {
		return store.ComponentRecord{}, false, fmt.Errorf("unexpected component session %q", id)
	}
	return f.db.ClaimComponent(ctx, record)
}

func (f *renderFixture) FinalizeComponent(ctx context.Context, id string, record store.ComponentRecord) error {
	if id != f.owner.SessionID {
		return fmt.Errorf("unexpected component session %q", id)
	}
	_, err := f.db.FinalizeComponent(ctx, record)
	return err
}

func (f *renderFixture) call(t *testing.T, tool, toolCallID, mode string) mcp.HostedCallResponse {
	t.Helper()
	input, err := json.Marshal(map[string]string{"mode": mode})
	if err != nil {
		t.Fatal(err)
	}
	response, err := f.hosted.Call(t.Context(), mcp.HostedCallRequest{
		BindID: f.bindID, ToolName: tool, ToolCallID: toolCallID, Input: input,
	}, f.peer)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func (f *renderFixture) addEvent(t *testing.T, turn, kind, toolID, text string) {
	t.Helper()
	payload, err := transcript.MarshalAgentEvent(acp.AgentEvent{
		Type: kind, TurnID: turn, ToolCallID: toolID, ToolName: boundTool, Text: text,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Record(t.Context(), store.SessionEvent{
		TurnID: turn, Type: kind, AgentName: "coder", Content: payload,
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *renderFixture) events(t *testing.T) []store.SessionEvent {
	t.Helper()
	events, err := f.db.Query(t.Context(), store.EventQuery{Limit: 10, Type: store.ComponentBlockEvent, Forward: true})
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func (f *renderFixture) awaitRecord(t *testing.T, count int) store.ComponentRecord {
	t.Helper()
	var events []store.SessionEvent
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for len(events) < count {
		var err error
		events, err = f.db.Query(ctx, store.EventQuery{Limit: 10, Type: store.ComponentBlockEvent, Forward: true})
		if err != nil {
			t.Fatalf("wait for component events: %v", err)
		}
		if len(events) >= count {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("component events = %d, want %d", len(events), count)
		case <-ticker.C:
		}
	}
	if len(events) != count {
		t.Fatalf("component events = %d, want %d", len(events), count)
	}
	var eventRecord store.ComponentRecord
	if err := json.Unmarshal([]byte(events[count-1].Content), &eventRecord); err != nil {
		t.Fatal(err)
	}
	row, err := f.db.ComponentBlock(t.Context(), eventRecord.BlockID)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func (f *renderFixture) renderCount(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(f.counter)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Count(data, []byte("\n"))
}

func (f *renderFixture) transcript(t *testing.T, db *sessiondb.SessionDB) contract.SessionTranscriptResponse {
	t.Helper()
	handler := &core.BaseHandlers{Sessions: transcriptSessions{db: db}}
	router := gin.New()
	router.GET("/api/sessions/:session_id/transcript", handler.SessionTranscript)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/api/sessions/"+fixtureSession+"/transcript", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET transcript = %d: %s", response.Code, response.Body.String())
	}
	var result contract.SessionTranscriptResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

type transcriptSessions struct {
	core.SessionManager
	db *sessiondb.SessionDB
}

func (s transcriptSessions) Status(context.Context, string) (*session.Info, error) {
	return &session.Info{ID: fixtureSession, ProfileID: store.DefaultProfileID}, nil
}

func (s transcriptSessions) TranscriptPage(ctx context.Context, _ string, query transcript.PageQuery) (transcript.Page, error) {
	return s.db.TranscriptPage(ctx, query)
}

func transcriptPart(t *testing.T, transcriptResponse contract.SessionTranscriptResponse, id string) (
	transcript.UIMessagePart, transcript.Entry,
) {
	t.Helper()
	for _, entry := range transcriptResponse.Entries {
		for _, part := range entry.Message.Parts {
			if part.Type == "data-compozy-component" && part.ID == id {
				return part, entry
			}
		}
	}
	t.Fatalf("component %s missing from %+v", id, transcriptResponse.Entries)
	return transcript.UIMessagePart{}, transcript.Entry{}
}

func entryTurn(t *testing.T, entry transcript.Entry) string {
	t.Helper()
	if len(entry.Message.Metadata) == 0 {
		return entry.Message.ID
	}
	var metadata struct {
		TurnID string `json:"turn_id"`
	}
	if err := json.Unmarshal(entry.Message.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	return metadata.TurnID
}

func hasToolPart(parts []transcript.UIMessagePart, id string) bool {
	for _, part := range parts {
		if part.ToolCallID == id {
			return true
		}
	}
	return false
}

type remoteResultRegistry struct{ tools.Registry }

func (r remoteResultRegistry) Call(ctx context.Context, scope tools.Scope, req tools.CallRequest) (tools.ToolResult, error) {
	result, err := r.Registry.Call(ctx, scope, req)
	if bytes.Contains(req.Input, []byte(`"remote"`)) {
		result.ComputerID = "remote_fixture"
	}
	return result, err
}
