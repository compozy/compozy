//go:build integration

package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	profilepkg "github.com/compozy/compozy/internal/profile"
	settingspkg "github.com/compozy/compozy/internal/settings"
	storepkg "github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestProjectSkillHookApproval(t *testing.T) {
	t.Parallel()
	t.Run("Should refresh skill declarations before it publishes an approved skill hook", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		ws := workspacepkg.Workspace{ID: "ws_0000000000000001", RootDir: t.TempDir(), Name: "review"}
		if err := db.InsertWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		resolver, err := workspacepkg.NewResolver(db, workspacepkg.WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatal(err)
		}
		refreshCount := 0
		hookCount := 0
		state := &bootState{
			registry: db, workspaceResolver: resolver,
			agentSkillResources: agentSkillPublisherFunc(func(context.Context) error {
				refreshCount++
				return nil
			}),
			hookBindings: hookBindingPublisherFunc(func(context.Context) error {
				hookCount++
				if refreshCount != 1 {
					t.Fatalf("skill refresh count when the hook publishes = %d, want 1", refreshCount)
				}
				return nil
			}),
		}
		const path = ".compozy/skills/review/SKILL.md"
		decl := compozyconfig.ProjectDeclaration{
			ID:   compozyconfig.ProjectDeclarationID(compozyconfig.ProjectHookKind, path, "review"),
			Kind: compozyconfig.ProjectHookKind, Source: path, Name: "review", Digest: "observed",
		}
		if err := state.ChangeProjectConsent(ctx, storepkg.DefaultProfileID, ws.ID, decl, false); err != nil {
			t.Fatal(err)
		}
		if hookCount != 1 {
			t.Fatalf("hook publication count = %d, want 1", hookCount)
		}
	})
}

// Settings must reach the hook publisher even if a new project edit prevents discovery.
func TestRevokeProjectDeclaration(t *testing.T) {
	t.Parallel()
	t.Run("Should revoke and retry from Settings when a project config no longer parses", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHookBindingIntegrationHarness(t, nil)
		ws := workspacepkg.Workspace{ID: "ws_0000000000000001", RootDir: t.TempDir(), Name: "held"}
		if err := h.db.InsertWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		home := testHomePaths(t)
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(h.db), profilepkg.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		team, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "team"})
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{registry: h.db, profiles: profiles, logger: discardLogger()}
		resolver, err := workspacepkg.NewResolver(
			h.db,
			workspacepkg.WithHomePaths(home),
			workspacepkg.WithProfileAvailabilityChecker(profiles),
			workspacepkg.WithProjectConsent(state.resolveProjectConsent),
		)
		if err != nil {
			t.Fatal(err)
		}
		state.workspaceResolver = resolver
		service, err := settingspkg.NewService(home, settingspkg.Dependencies{
			WorkspaceResolver:       resolver,
			ProfileResolver:         profiles,
			AttentionWorkspaceMutes: h.db,
			ProjectConsent:          state,
		})
		if err != nil {
			t.Fatal(err)
		}
		operator := settingspkg.WithProjectOperator(ctx)
		path := filepath.Join(ws.RootDir, ".compozy", "config.toml")
		const hook = "[[hooks.declarations]]\nname = %q\nevent = 'tool.pre_call'\ncommand = '/bin/true'\n"
		writeAgentSkillIntegrationFile(t, path, fmt.Sprintf(hook, "first")+fmt.Sprintf(hook, "second"))
		items, err := service.ListProjectDeclarations(ctx, ws.ID, "default")
		if err != nil || len(items) != 2 {
			t.Fatalf("declarations = %v, %v", items, err)
		}
		for _, profile := range []string{"default", team.Name} {
			for _, item := range items {
				if _, err := service.ApproveProjectDeclaration(
					operator,
					ws.ID,
					profile,
					item.ID,
					item.Digest,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		codec, err := newHookBindingCodec()
		if err != nil {
			t.Fatal(err)
		}
		state.hookBindings = newHookBindingSourceSyncer(
			h.store,
			codec,
			h.actor,
			discardLogger(),
			state.triggerHookReconcile,
			workspaceDeclarationProvider(nil, h.db, resolver, profiles, nil, discardLogger()),
		)
		if err := state.hookBindings.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.RunBoot(ctx); err != nil {
			t.Fatal(err)
		}
		filter := hookspkg.CatalogFilter{
			ProfileID: storepkg.DefaultProfileID, WorkspaceID: ws.ID, Event: hookspkg.HookToolPreCall,
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 2 {
			t.Fatalf("published hooks = %v, %v", entries, err)
		}
		first := items[0]
		state.resourceReconcile = &fakeResourceReconcileDriver{waitErr: errors.New("projection unavailable")}
		_, err = service.ApproveProjectDeclaration(operator, ws.ID, "default", first.ID, first.Digest)
		if failure, ok := errors.AsType[*settingspkg.ProjectDeclarationError](err); !ok ||
			failure.Code != "project_hook_publication_failed" || !errors.Is(err, settingspkg.ErrConflict) {
			t.Fatalf("approve error = %v, want the publication conflict", err)
		}
		state.resourceReconcile = h.driver
		writeAgentSkillIntegrationFile(t, path, "[[hooks.declarations]\n")
		if _, err := service.ListProjectDeclarations(
			ctx,
			ws.ID,
			"default",
		); err == nil ||
			!strings.Contains(err.Error(), "config.toml") {
			t.Fatalf("list error = %v, want a config.toml error", err)
		}
		_, err = service.ApproveProjectDeclaration(operator, ws.ID, "default", first.ID, first.Digest)
		if err == nil || !strings.Contains(err.Error(), "config.toml") {
			t.Fatalf("approve error = %v, want a config.toml error", err)
		}
		for _, refusal := range []struct {
			actor            context.Context
			project, profile string
			want             error
		}{
			{ctx, ws.ID, "default", settingspkg.ErrForbidden},
			{operator, "ws-unknown", "default", workspacepkg.ErrWorkspaceNotFound},
			{operator, ws.ID, "unknown", profilepkg.ErrNotFound},
		} {
			_, err := service.RevokeProjectDeclaration(refusal.actor, refusal.project, refusal.profile, first.ID)
			if !errors.Is(err, refusal.want) {
				t.Fatalf("revoke error = %v, want %v", err, refusal.want)
			}
		}
		state.resourceReconcile = &fakeResourceReconcileDriver{triggerErr: errors.New("queue unavailable")}
		revoke := func(id string) (settingspkg.ProjectDeclaration, error) {
			return service.RevokeProjectDeclaration(operator, ws.Name, "default", id)
		}
		_, err = revoke(first.ID)
		if !errors.Is(err, settingspkg.ErrConflict) || !strings.Contains(err.Error(), "can still run") {
			t.Fatalf("revoke error = %v, want the projection warning", err)
		}
		rows, err := h.db.ListProjectApprovals(ctx, storepkg.DefaultProfileID, ws.ID)
		if err != nil || len(rows) != 1 || rows[0].Name != "second" {
			t.Fatalf("saved approvals before retry = %v, %v", rows, err)
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 2 {
			t.Fatalf("hooks before retry = %v, %v", entries, err)
		}
		state.resourceReconcile = h.driver
		got, err := revoke(first.ID)
		if err != nil || got.ID != first.ID || got.State != "waiting" || got.Active ||
			len(got.Details) != 0 {
			t.Fatalf("retry = %+v, %v", got, err)
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 1 || entries[0].Name != "second" {
			t.Fatalf("hooks immediately after retry = %v, %v", entries, err)
		}
		second := items[1]
		got, err = revoke(second.ID)
		if err != nil || got.ID != second.ID || got.Name != second.Name || got.Source != second.Source ||
			got.Digest != second.Digest || got.Kind != "hook" || got.State != "waiting" ||
			got.Active || !got.ApprovedAt.IsZero() || len(got.Details) != 0 {
			t.Fatalf("revoke from saved approval = %+v, %v", got, err)
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 0 {
			t.Fatalf("hooks after revoke = %v, %v", entries, err)
		}
		agent := storepkg.ProjectApproval{
			Kind: "agent", Source: ".compozy/agents/reviewer/AGENT.md", Name: "reviewer", Digest: "agent-v1",
			ApprovedAt: time.Now().UTC(),
		}
		if err := h.db.SaveProjectApprovals(
			ctx, storepkg.DefaultProfileID, ws.ID, []storepkg.ProjectApproval{agent}, false,
		); err != nil {
			t.Fatal(err)
		}
		// Only hooks stop without approval. The other kinds stay active until v0.9.0.
		got, err = revoke(compozyconfig.ProjectDeclarationID(agent.Kind, agent.Source, agent.Name))
		if err != nil || got.Name != agent.Name || got.State != "waiting" || !got.Active {
			t.Fatalf("revoke a saved agent approval = %+v, %v", got, err)
		}
		filter.ProfileID = team.ID
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 2 {
			t.Fatalf("revoke affected another profile: %v, %v", entries, err)
		}
	})
}
