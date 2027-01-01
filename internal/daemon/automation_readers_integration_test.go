//go:build integration

package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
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
}
