//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspace"
)

type automationIssuePoller struct {
	extensionRuntime
	source.ExtensionPoller
	scope source.CatalogScope
	req   source.Request
	kind  string
}

func (p *automationIssuePoller) PollSource(
	_ context.Context,
	scope source.CatalogScope,
	kind string,
	req source.Request,
) (source.Result, error) {
	p.scope, p.kind, p.req = scope, kind, req
	return source.Result{State: []byte(`{"max_number":22}`), Items: []source.Item{{Key: "a/b#22", Title: "issue"}}}, nil
}

// IT-011. The reader factory binds each template to its project and the active extension.
func TestAutomationReaderScope(t *testing.T) {
	t.Parallel()
	t.Run("Should read the project and resolve the installed GitHub reader after boot", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, home := openDaemonTestGlobalDB(t), testHomePaths(t)
		profiles, err := profile.NewManager(profile.WithStore(db), profile.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		cfg := testConfig(t, home)
		resolver, err := workspace.NewResolver(
			db,
			workspace.WithHomePaths(home),
			workspace.WithProfileAvailabilityChecker(profiles),
			workspace.WithProfileConfigLoader(func(string, string) (config.Config, error) { return cfg, nil }),
		)
		if err != nil {
			t.Fatal(err)
		}
		project, err := resolver.Register(ctx, workspace.RegisterOptions{RootDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project.RootDir, "file.md"), []byte("A"), 0600); err != nil {
			t.Fatal(err)
		}
		state := &bootState{profiles: profiles, workspaceResolver: resolver, cfg: cfg}
		d := &Daemon{now: time.Now}
		read := d.automationSourceReader(state)
		owner := automation.PrecheckOwner{
			ID: "trg_1", Kind: "trigger", WorkspaceID: project.ID, ProfileID: store.DefaultProfileID,
			Precheck: automation.Precheck{Kind: "file", With: []byte(`{"path":"file.md"}`)},
		}
		first, err := read(ctx, owner, nil, false)
		if err != nil || len(first.Items) != 1 || first.Items[0].Title != "file.md" {
			t.Fatalf("baseline=%+v err=%v", first, err)
		}
		unchanged, err := read(ctx, owner, first.State, true)
		if err != nil || len(unchanged.Items) != 0 {
			t.Fatalf("repeat=%+v err=%v", unchanged, err)
		}
		owner.Precheck = automation.Precheck{Kind: "github/issues", With: []byte(`{"repo":"a/b"}`)}
		_, err = read(ctx, owner, nil, false)
		requireReaderCode(t, err, "source_starting")
		poller := new(automationIssuePoller)
		state.setExtensionRuntime(poller)
		d.serving.Store(true)
		const position = `{"max_number":21}`
		result, err := read(ctx, owner, []byte(position), true)
		if err != nil || len(result.Items) != 1 || poller.kind != "forge-github/issues" ||
			poller.scope.WorkspaceID != project.ID || poller.scope.ProfileID != store.DefaultProfileID ||
			!poller.req.DryRun || poller.req.SourceID != owner.ID || string(poller.req.State) != position ||
			poller.req.Workspace.RootDir != project.RootDir || string(poller.req.Params) != string(owner.Precheck.With) {
			t.Fatalf("read=%+v err=%v poller=%+v", result, err, poller)
		}
		state.setExtensionRuntime(nil)
		_, err = read(ctx, owner, result.State, false)
		requireReaderCode(t, err, "source_kind_unavailable")
	})
	t.Run("Should retain the MCP baseline and notify once after three failed results", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		registry := &precheckMCPResults{loopEffectToolsFake: newLoopEffectToolsFake()}
		view := tools.ToolView{Decision: tools.EffectiveToolDecision{Callable: true}}
		view.Descriptor.Backend.Kind, view.Descriptor.Source.Kind = tools.BackendMCP, tools.SourceMCP
		registry.views["mcp__repo__list"] = view
		owner := automation.PrecheckOwner{Kind: "job", ID: "job_mcp", ProfileID: store.DefaultProfileID,
			Precheck: automation.Precheck{Kind: "mcp",
				With: []byte(`{"tool_id":"mcp__repo__list","arguments":{},"read_only":true}`)}}
		reader := source.PrecheckReader{CallMCP: automationMCPReader(registry, owner)}
		now := time.Now().UTC()
		checks := automation.SourceChecks{
			Store:    db,
			Now:      func() time.Time { return now },
			Settings: config.DefaultAutomationPrechecks,
			Slots:    make(chan struct{}, 1),
			Read: func(ctx context.Context, o automation.PrecheckOwner, state jsontext.Value, _ bool) (source.Result, error) {
				return reader.Read(ctx, source.Request{Kind: o.Precheck.Kind, Params: o.Precheck.With, State: state,
					Limits: source.Limits{MaxItems: 20, MaxOutputBytes: 4096, MaxStateBytes: 1024}})
			},
		}
		registry.result = tools.ToolResult{Structured: []byte(`{"n":1}`)}
		first, err := checks.Poll(ctx, owner, "initial")
		if err != nil || first.Result != "baseline" {
			t.Fatalf("baseline=%+v err=%v", first, err)
		}
		before, err := db.AutomationPosition(ctx, owner.Kind, owner.ID)
		if err != nil || before.State == "" {
			t.Fatalf("initial position=%+v err=%v", before, err)
		}
		registry.result.Metadata = map[string]json.RawMessage{"is_error": []byte("true")}
		registry.result.Structured = []byte(`{"n":2}`)
		for i := range 3 {
			now = now.Add(time.Minute)
			if i > 0 {
				registry.result.Structured = nil
				registry.result.Content = []tools.ToolContent{{Type: "text", Text: "read failed"}}
			}
			got, err := checks.Poll(ctx, owner, "failed")
			requireReaderCode(t, err, "source_mcp_failed")
			if got.Result != "check_failed" || got.ChangeCount != 0 || len(got.Items) > 0 {
				t.Fatalf("failed poll returned work: %+v", got)
			}
		}
		after, err := db.AutomationPosition(ctx, owner.Kind, owner.ID)
		if err != nil || after.State != before.State || after.Generation != before.Generation ||
			after.FailureStreak != 3 || after.LastErrorCode != "source_mcp_failed" || after.PendingRunID != "" {
			t.Fatalf("failed position=%+v err=%v", after, err)
		}
		notices, err := db.ListUnreadOperatorNotices(ctx, attention.Scope{
			ProfileID: owner.ProfileID, ActorKind: "operator", ActorID: "operator", Population: "bell",
		})
		if err != nil || len(notices) != 1 || notices[0].Resource != owner.ID ||
			notices[0].Body != "source_mcp_failed" {
			t.Fatalf("notices=%+v err=%v", notices, err)
		}
	})
}

type precheckMCPResults struct {
	*loopEffectToolsFake
	result tools.ToolResult
}

func (r *precheckMCPResults) Call(context.Context, tools.Scope, tools.CallRequest) (tools.ToolResult, error) {
	return r.result, nil
}
