package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestAppendProfiledSkillResources(t *testing.T) {
	t.Parallel()
	t.Run("Should publish profile agents and workspace overrides without a skill registry", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(home.ProfilesDir, "marketing", "agents", "triage", "AGENT.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		personal, err := compozyconfig.CreateAgentDefFile(path, compozyconfig.AgentDefinitionDraft{
			Name: "triage", Kind: "always_on", Provider: "codex", Prompt: "Personal profile agent",
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		local := personal
		local.SourcePath = filepath.Join(t.TempDir(), ".compozy", "agents", "triage", "AGENT.md")
		local.Prompt = "Workspace profile agent"
		profile := profilepkg.WithCounts{ID: "pf-marketing", Name: "marketing", State: profilepkg.StateActive}
		workspace := workspacepkg.ResolvedWorkspace{
			ID: "ws-marketing", ProfileID: profile.ID, ProfileName: profile.Name,
			WorkspaceID: "runtime-workspace-key", Agents: []compozyconfig.AgentDef{local},
		}
		desired := agentSkillDeclarations{}
		if err := appendProfiledAgentSkillResources(t.Context(), &desired, home,
			skillProfileCatalogStub{profiles: []profilepkg.WithCounts{profile}},
			&skillProfileWorkspaceResolver{resolved: workspace}, []workspacepkg.ResolvedWorkspace{workspace}, nil,
		); err != nil {
			t.Fatal(err)
		}
		records := make([]resources.Record[compozyconfig.AgentDef], 0, len(desired.agents))
		for _, declaration := range desired.agents {
			records = append(records, resources.Record[compozyconfig.AgentDef]{
				ID: declaration.sourceKey, Scope: declaration.scope, Spec: declaration.spec,
			})
		}
		catalog := newResourceCatalog(cloneAgentDef)
		catalog.Replace(1, records)
		dependency := agentCatalogDependency(catalog)
		for _, tc := range []struct {
			workspace      workspacepkg.ResolvedWorkspace
			prompt, origin string
		}{
			{workspace, local.Prompt, "workspace-ws-marketing"},
			{workspacepkg.ResolvedWorkspace{ProfileID: profile.ID, ProfileName: profile.Name}, personal.Prompt, "user"},
		} {
			entries, err := dependency.ListAgentsForWorkspace(t.Context(), &tc.workspace)
			if err != nil || len(entries) != 1 || entries[0].Def.Prompt != tc.prompt ||
				entries[0].MemoryOrigin != tc.origin {
				t.Fatalf("profile agents: entries=%+v error=%v", entries, err)
			}
		}
	})
	t.Run("Should publish profiled skills under their owning scopes", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), ".compozy"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		profileRoot := filepath.Join(homePaths.ProfilesDir, "marketing")
		writeDaemonSkill(t, filepath.Join(profileRoot, ".agents", "skills"), "profile-agent", "Profile agents source")
		writeDaemonSkill(t, filepath.Join(profileRoot, "skills"), "profile-compozy", "Profile compozy source")

		workspaceRoot := t.TempDir()
		writeDaemonSkill(
			t,
			filepath.Join(
				workspaceRoot,
				compozyconfig.DirName,
				compozyconfig.ProfilesDirName,
				"marketing",
				".agents",
				"skills",
			),
			"workspace-profile-agent",
			"Workspace profile agents source",
		)
		writeDaemonSkill(
			t,
			filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ProfilesDirName, "marketing", "skills"),
			"workspace-profile-compozy",
			"Workspace profile compozy source",
		)

		profile := profilepkg.WithCounts{
			ID: "profile-marketing", Name: "marketing", State: profilepkg.StateActive}
		resolved := workspacepkg.ResolvedWorkspace{
			ID: "workspace-marketing", RootDir: workspaceRoot,
			WorkspaceID: "workspace-marketing", ProfileID: profile.ID, ProfileName: profile.Name,
			ProfileRoot: profileRoot, Config: compozyconfig.DefaultWithHome(homePaths),
		}
		registry := skillspkg.NewRegistry(skillspkg.RegistryConfig{})
		desired := agentSkillDeclarations{}
		if err := appendProfiledAgentSkillResources(
			t.Context(),
			&desired,
			homePaths,
			skillProfileCatalogStub{profiles: []profilepkg.WithCounts{profile}},
			&skillProfileWorkspaceResolver{resolved: resolved},
			[]workspacepkg.ResolvedWorkspace{{
				ID: resolved.ID, RootDir: workspaceRoot,
				WorkspaceID: resolved.WorkspaceID,
			}},
			registry,
		); err != nil {
			t.Fatalf("appendProfiledAgentSkillResources() error = %v", err)
		}

		scopesByName := make(map[string]resources.ResourceScope)
		originsByName := make(map[string]string)
		for _, declaration := range desired.skills {
			scopesByName[declaration.spec.Name] = declaration.scope
			originsByName[declaration.spec.Name] = declaration.spec.Origin
		}
		for _, name := range []string{"profile-agent", "profile-compozy"} {
			if scope := scopesByName[name]; scope.Kind != resources.ResourceScopeKindProfile || scope.ID != profile.ID {
				t.Fatalf("%s scope = %#v, want profile owner", name, scope)
			}
		}
		for _, name := range []string{"workspace-profile-agent", "workspace-profile-compozy"} {
			if scope := scopesByName[name]; scope.Kind != resources.ResourceScopeKindWorkspaceProfile ||
				scope.ID != "workspace-marketing@pf:marketing" {
				t.Fatalf("%s scope = %#v, want workspace-profile owner", name, scope)
			}
		}
		if originsByName["profile-agent"] != "agents" || originsByName["workspace-profile-agent"] != "agents" {
			t.Fatalf("agents origins = %#v, want agents", originsByName)
		}
		if originsByName["profile-compozy"] != "" || originsByName["workspace-profile-compozy"] != "" {
			t.Fatalf("compozy origins = %#v, want empty", originsByName)
		}
	})
}

type skillProfileCatalogStub struct {
	profiles []profilepkg.WithCounts
}

func (s skillProfileCatalogStub) List(context.Context) ([]profilepkg.WithCounts, error) {
	return append([]profilepkg.WithCounts(nil), s.profiles...), nil
}

type skillProfileWorkspaceResolver struct {
	resolved workspacepkg.ResolvedWorkspace
}

func (s *skillProfileWorkspaceResolver) Resolve(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
	return s.resolved, nil
}

func (s *skillProfileWorkspaceResolver) ResolveOrRegister(
	context.Context,
	string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.resolved, nil
}

func (s *skillProfileWorkspaceResolver) ResolveForProfile(
	context.Context,
	string,
	string,
) (workspacepkg.ResolvedWorkspace, error) {
	return s.resolved, nil
}

func TestResourceAgentCatalogListsGetsAndResolvesByScope(t *testing.T) {
	t.Parallel()
	t.Run("Should clone only the visible winners and isolate nested MCP arguments", func(t *testing.T) {
		t.Parallel()
		clones := 0
		catalog := newResourceCatalog(func(agent compozyconfig.AgentDef) compozyconfig.AgentDef {
			clones++
			return cloneAgentDef(agent)
		})
		records := daemonBenchmarkAgentRecords(2, "ws-public")
		// Put the higher source key first so encounter order cannot select the winner.
		override := records[0]
		override.ID, override.Source.ID, override.Spec.Prompt = "winning-id", "z-source", "higher key"
		catalog.Replace(1, append([]resources.Record[compozyconfig.AgentDef]{override}, records...))
		dependency := agentCatalogDependency(catalog)
		clones = 0
		entries, err := dependency.ListAgents(t.Context())
		if err != nil || clones != 2 || len(entries) != 2 || entries[0].Def.Prompt != "higher key" {
			t.Fatalf("global entries = %+v, clones = %d, error = %v", entries, clones, err)
		}
		entries[0].Def.MCPServers[0].Args[1] = "changed"
		clones = 0
		got, err := dependency.GetAgent(t.Context(), "agent-000")
		if err != nil || clones != 1 || got.Def.Prompt != "higher key" || got.Def.MCPServers[0].Args[1] != "global" {
			t.Fatalf("agent = %+v, clones = %d, error = %v", got, clones, err)
		}
		clones = 0
		scoped, err := dependency.ListAgentsForWorkspace(t.Context(), &workspacepkg.ResolvedWorkspace{ID: "ws-public"})
		if err != nil || clones != 2 || len(scoped) != 2 || scoped[0].Def.Prompt != "workspace prompt 0" {
			t.Fatalf("workspace entries = %+v, clones = %d, error = %v", scoped, clones, err)
		}
	})
	t.Run("Should list, get, and resolve agents by scope", func(t *testing.T) {
		t.Parallel()

		catalog := newResourceCatalog(cloneAgentDef)
		catalog.Replace(5, []resources.Record[compozyconfig.AgentDef]{
			{
				ID:    "global:alpha",
				Owner: resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "test-extension"},
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Spec:  compozyconfig.AgentDef{Name: "alpha", Prompt: "global alpha"},
			},
			{
				ID:    "global:onboarding",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Spec:  compozyconfig.AgentDef{Name: "onboarding", Prompt: "global onboarding"},
			},
			{
				ID:    "global:coder",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Spec:  compozyconfig.AgentDef{Name: "coder", Prompt: "global coder"},
			},
			{
				ID:    "workspace:coder",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"},
				Spec: compozyconfig.AgentDef{
					Name: "coder", Prompt: "workspace coder", Tools: []string{"compozy__lookup"},
				},
			},
			{
				ID:    "workspace:onboarding",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"},
				Spec:  compozyconfig.AgentDef{Name: "onboarding", Prompt: "workspace onboarding"},
			},
			{
				ID:    "profile:coder",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: store.DefaultProfileID},
				Spec:  compozyconfig.AgentDef{Name: "coder", Prompt: "default-profile coder"},
			},
			{
				ID:    "profile:reviewer",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: store.DefaultProfileID},
				Spec:  compozyconfig.AgentDef{Name: "reviewer", Prompt: "default-profile reviewer"},
			},
			{
				ID: "workspace-profile:coder",
				Scope: resources.ResourceScope{
					Kind: resources.ResourceScopeKindWorkspaceProfile, ID: "ws-1@pf:default",
				},
				Spec: compozyconfig.AgentDef{
					Name: "coder", Prompt: "workspace-profile coder", Tools: []string{"compozy__lookup"},
				},
			},
		})

		dependency := agentCatalogDependency(catalog)
		listed, err := dependency.ListAgents(t.Context())
		if err != nil {
			t.Fatalf("ListAgents() error = %v", err)
		}
		if got, want := len(listed), 4; got != want {
			t.Fatalf("len(ListAgents()) = %d, want %d", got, want)
		}
		if listed[0].Def.Name != "alpha" || listed[1].Def.Name != "coder" ||
			listed[2].Def.Name != "onboarding" || listed[3].Def.Name != "reviewer" {
			t.Fatalf("ListAgents() = %#v, want default-profile agents sorted by name", listed)
		}
		if listed[0].Origin != contract.AgentOriginGlobal || listed[0].WorkspaceID != "" {
			t.Fatalf("ListAgents()[0] origin = %#v", listed[0])
		}

		got, err := dependency.GetAgent(t.Context(), "alpha")
		if err != nil {
			t.Fatalf("GetAgent(alpha) error = %v", err)
		}
		if got.Def.Prompt != "global alpha" {
			t.Fatalf("GetAgent(alpha).Def.Prompt = %q, want global alpha", got.Def.Prompt)
		}
		if _, err := dependency.GetAgent(t.Context(), "missing"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("GetAgent(missing) error = %v, want os.ErrNotExist", err)
		}
		onboardingEntry, err := dependency.GetAgent(t.Context(), "onboarding")
		if err != nil || onboardingEntry.Def.Prompt != "global onboarding" {
			t.Fatalf("GetAgent(onboarding) = %#v, %v", onboardingEntry, err)
		}
		reviewerEntry, err := dependency.GetAgent(t.Context(), "reviewer")
		if err != nil || reviewerEntry.Def.Prompt != "default-profile reviewer" {
			t.Fatalf("GetAgent(reviewer) = %#v, %v", reviewerEntry, err)
		}

		resolved := &workspacepkg.ResolvedWorkspace{
			ID:        "ws-1",
			ProfileID: store.DefaultProfileID, ProfileName: "default",
		}
		workspaceEntries, err := dependency.ListAgentsForWorkspace(t.Context(), resolved)
		if err != nil {
			t.Fatalf("ListAgentsForWorkspace() error = %v", err)
		}
		if len(workspaceEntries) != 4 || workspaceEntries[1].Origin != contract.AgentOriginWorkspace ||
			workspaceEntries[1].WorkspaceID != "ws-1" {
			t.Fatalf("workspace entries = %#v", workspaceEntries)
		}
		if !workspaceEntries[0].PackageOwned || workspaceEntries[1].PackageOwned {
			t.Fatalf("workspace entries lost package ownership: %#v", workspaceEntries)
		}
		coder, err := dependency.ResolveAgent("coder", resolved)
		if err != nil {
			t.Fatalf("ResolveAgent(coder) error = %v", err)
		}
		if coder.Prompt != "workspace-profile coder" || len(coder.Tools) != 1 || coder.Tools[0] != "compozy__lookup" {
			t.Fatalf("ResolveAgent(coder) = %#v, want workspace-profile override", coder)
		}
		onboarding, err := dependency.ResolveAgent("onboarding", resolved)
		if err != nil {
			t.Fatalf("ResolveAgent(onboarding) error = %v", err)
		}
		if onboarding.Prompt != "workspace onboarding" {
			t.Fatalf("ResolveAgent(onboarding).Prompt = %q, want workspace onboarding", onboarding.Prompt)
		}
	})
}

func TestAgentSkillSourceSyncerSerializesConvergence(t *testing.T) {
	t.Parallel()
	t.Run("Should serialize concurrent Sync calls into ordered convergence passes", func(t *testing.T) {
		t.Parallel()

		entered := make(chan int, 2)
		release := make(chan struct{})
		wantErr := errors.New("stop after provider")
		var calls atomic.Int32
		rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
			skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
		syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
			raw: rawStore, agentStore: agentStore, agentCodec: agentCodec,
			soulStore: soulStore, soulCodec: soulCodec,
			heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
			skillStore: skillStore, skillCodec: skillCodec,
			mcpStore: mcpStore, mcpCodec: mcpCodec,
			actor: agentSkillSyncActor(), logger: discardLogger(),
			providers: []agentSkillDeclarationProvider{func(context.Context) (agentSkillDeclarations, error) {
				call := int(calls.Add(1))
				entered <- call
				<-release
				return agentSkillDeclarations{}, wantErr
			}},
		})
		firstDone := make(chan error, 1)
		go func() {
			firstDone <- syncer.Sync(t.Context())
		}()
		if call := <-entered; call != 1 {
			t.Fatalf("first provider call = %d, want 1", call)
		}
		secondDone := make(chan error, 1)
		go func() {
			secondDone <- syncer.Sync(t.Context())
		}()
		select {
		case call := <-entered:
			t.Fatalf("provider call %d entered before the first convergence pass released", call)
		case <-time.After(25 * time.Millisecond):
		}
		close(release)
		if err := <-firstDone; !errors.Is(err, wantErr) {
			t.Fatalf("first Sync() error = %v, want %v", err, wantErr)
		}
		if call := <-entered; call != 2 {
			t.Fatalf("second provider call = %d, want 2", call)
		}
		if err := <-secondDone; !errors.Is(err, wantErr) {
			t.Fatalf("second Sync() error = %v, want %v", err, wantErr)
		}
	})
}

func TestManagedResourceSyncerOrdersMutations(t *testing.T) {
	t.Run("Should put desired and delete stale resources in lexical ID order", func(t *testing.T) {
		t.Parallel()

		codec, err := compozyconfig.NewAgentResourceCodec()
		if err != nil {
			t.Fatalf("compozyconfig.NewAgentResourceCodec() error = %v", err)
		}
		scope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
		actor := agentSkillSyncActor()
		store := &recordingManagedAgentStore{records: []resources.Record[compozyconfig.AgentDef]{
			{ID: "stale-z", Version: 2, Scope: scope, Source: actor.Source},
			{ID: "stale-a", Version: 3, Scope: scope, Source: actor.Source},
		}}
		desired := make(map[string]managedResourceValue[compozyconfig.AgentDef])
		for _, id := range []string{"desired-z", "desired-a"} {
			spec := compozyconfig.AgentDef{Name: id, Provider: "codex", Prompt: "Test deterministic sync."}
			encoded, encodeErr := codec.Encode(spec)
			if encodeErr != nil {
				t.Fatalf("codec.Encode(%q) error = %v", id, encodeErr)
			}
			desired[id] = managedResourceValue[compozyconfig.AgentDef]{
				id: id, scope: scope, spec: spec, encoded: encoded,
			}
		}

		changed, err := syncManagedResources(
			t.Context(),
			actor,
			store,
			codec,
			desired,
			"test agent",
		)
		if err != nil {
			t.Fatalf("syncManagedResources() error = %v", err)
		}
		if !changed {
			t.Fatal("syncManagedResources() changed = false, want true")
		}
		want := []string{"put:desired-a", "put:desired-z", "delete:stale-a", "delete:stale-z"}
		if len(store.operations) != len(want) {
			t.Fatalf("operations = %#v, want %#v", store.operations, want)
		}
		for idx := range want {
			if store.operations[idx] != want[idx] {
				t.Fatalf("operations = %#v, want %#v", store.operations, want)
			}
		}
	})
}

type recordingManagedAgentStore struct {
	records    []resources.Record[compozyconfig.AgentDef]
	operations []string
}

func (s *recordingManagedAgentStore) Put(
	_ context.Context,
	_ resources.MutationActor,
	draft resources.Draft[compozyconfig.AgentDef],
) (resources.Record[compozyconfig.AgentDef], error) {
	s.operations = append(s.operations, "put:"+draft.ID)
	return resources.Record[compozyconfig.AgentDef]{ID: draft.ID, Spec: draft.Spec}, nil
}

func (s *recordingManagedAgentStore) Delete(
	_ context.Context,
	_ resources.MutationActor,
	id string,
	_ int64,
) error {
	s.operations = append(s.operations, "delete:"+id)
	return nil
}

func (s *recordingManagedAgentStore) Get(
	_ context.Context,
	_ resources.MutationActor,
	_ string,
) (resources.Record[compozyconfig.AgentDef], error) {
	return resources.Record[compozyconfig.AgentDef]{}, errors.New("recording store: get is not supported")
}

func (s *recordingManagedAgentStore) List(
	_ context.Context,
	_ resources.MutationActor,
	_ resources.ResourceFilter,
) ([]resources.Record[compozyconfig.AgentDef], error) {
	return s.records, nil
}

func TestResourceAgentCatalogFallsBackToResolvedWorkspaceSnapshot(t *testing.T) {
	t.Parallel()

	resolved := &workspacepkg.ResolvedWorkspace{
		Agents: []compozyconfig.AgentDef{
			{
				Name:   "fallback",
				Prompt: "resolved snapshot",
			},
			{
				Name:   "onboarding",
				Prompt: "workspace onboarding",
			},
		},
	}
	got, err := (&resourceAgentCatalog{}).ResolveAgent("fallback", resolved)
	if err != nil {
		t.Fatalf("ResolveAgent(fallback) error = %v", err)
	}
	if got.Prompt != "resolved snapshot" {
		t.Fatalf("ResolveAgent(fallback).Prompt = %q, want resolved snapshot", got.Prompt)
	}
	if _, err := (&resourceAgentCatalog{}).ResolveAgent(
		"missing",
		resolved,
	); !errors.Is(
		err,
		workspacepkg.ErrAgentNotAvailable,
	) {
		t.Fatalf("ResolveAgent(missing) error = %v, want ErrAgentNotAvailable", err)
	}
	onboarding, err := (&resourceAgentCatalog{}).ResolveAgent("onboarding", resolved)
	if err != nil || onboarding.Prompt != "workspace onboarding" {
		t.Fatalf("ResolveAgent(onboarding) = %#v, %v", onboarding, err)
	}
}

func TestResourceAgentCatalogResolveAgentFallsBackWhenCatalogMissesWorkspaceAgent(t *testing.T) {
	t.Parallel()

	catalog := newResourceCatalog(cloneAgentDef)
	catalog.Replace(1, []resources.Record[compozyconfig.AgentDef]{{
		ID:      "global:other",
		Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		Source:  resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "bench"},
		Version: 1,
		Spec: compozyconfig.AgentDef{
			Name:   "other",
			Prompt: "global other",
		},
	}})

	resolved := &workspacepkg.ResolvedWorkspace{
		ID: "ws-fallback",
		Agents: []compozyconfig.AgentDef{{
			Name:   "fallback",
			Prompt: "resolved workspace agent",
		}},
	}

	got, err := agentCatalogDependency(catalog).ResolveAgent("fallback", resolved)
	if err != nil {
		t.Fatalf("ResolveAgent(fallback) error = %v", err)
	}
	if got.Prompt != "resolved workspace agent" {
		t.Fatalf("ResolveAgent(fallback).Prompt = %q, want resolved workspace agent", got.Prompt)
	}
}

func TestResourceAgentCatalogResolveAgentUsesCatalogMatches(t *testing.T) {
	t.Parallel()

	catalog := newResourceCatalog(cloneAgentDef)
	catalog.Replace(3, []resources.Record[compozyconfig.AgentDef]{
		{
			ID:      "global:coder:a",
			Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Source:  resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "alpha"},
			Version: 1,
			Spec: compozyconfig.AgentDef{
				Name:   "coder",
				Prompt: "older global coder",
			},
		},
		{
			ID:      "global:coder:z",
			Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Source:  resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "omega"},
			Version: 1,
			Spec: compozyconfig.AgentDef{
				Name:   "coder",
				Prompt: "latest global coder",
			},
		},
		{
			ID:      "global:other",
			Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Source:  resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "bench"},
			Version: 1,
			Spec: compozyconfig.AgentDef{
				Name:   "other",
				Prompt: "other global agent",
			},
		},
	})

	dependency := agentCatalogDependency(catalog)
	t.Run("Should resolve the latest global catalog match without a workspace", func(t *testing.T) {
		t.Parallel()

		got, err := dependency.ResolveAgent("coder", nil)
		if err != nil {
			t.Fatalf("ResolveAgent(coder) error = %v", err)
		}
		if got.Prompt != "latest global coder" {
			t.Fatalf("ResolveAgent(coder).Prompt = %q, want latest global coder", got.Prompt)
		}
	})

	t.Run("Should return unavailable for a missing agent", func(t *testing.T) {
		t.Parallel()

		if _, err := dependency.ResolveAgent("missing", nil); !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
			t.Fatalf("ResolveAgent(missing) error = %v, want ErrAgentNotAvailable", err)
		}
	})

	t.Run("Should resolve a builtin agent without a workspace", func(t *testing.T) {
		t.Parallel()

		builtin, err := dependency.ResolveAgent(compozyconfig.BuiltinCoordinatorAgentName, nil)
		if err != nil {
			t.Fatalf("ResolveAgent(coordinator builtin) error = %v", err)
		}
		if builtin.Name != compozyconfig.BuiltinCoordinatorAgentName {
			t.Fatalf("ResolveAgent(coordinator builtin).Name = %q, want coordinator", builtin.Name)
		}
	})

	t.Run("Should expose the current catalog revision", func(t *testing.T) {
		t.Parallel()

		if got, want := dependency.AgentCatalogRevision(), int64(3); got != want {
			t.Fatalf("AgentCatalogRevision() = %d, want %d", got, want)
		}
	})
}

func TestResourceAgentCatalogResolveAgentValidation(t *testing.T) {
	t.Parallel()

	if _, err := (&resourceAgentCatalog{}).ResolveAgent(
		"   ",
		&workspacepkg.ResolvedWorkspace{},
	); err == nil || err.Error() != "session: agent name is required" {
		t.Fatalf("ResolveAgent(blank) error = %v, want agent name is required", err)
	}

	if _, err := resolveAgentFromWorkspaceSnapshot(
		"coder",
		nil,
	); err == nil ||
		err.Error() != "session: resolved workspace is required" {
		t.Fatalf("resolveAgentFromWorkspaceSnapshot(nil) error = %v, want resolved workspace is required", err)
	}
}

// TestResourceAgentCatalogResolvesExtensionOwnedArtifactsAndHeartbeatPolicy verifies extension-agent resources and Heartbeat policy retain their owning Profile context.
func TestResourceAgentCatalogResolvesExtensionOwnedArtifactsAndHeartbeatPolicy(t *testing.T) {
	// Invariant: a published authority cache entry is derived from the exact artifact named by its key.
	// Owner: daemon heartbeat authority; canonical suite: extension-owned heartbeat policies.
	t.Run("Should resolve cached authority from the captured published heartbeat", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		agent := compozyconfig.AgentDef{Name: "fixture", SourcePath: filepath.Join(root, "AGENT.md")}
		owner := resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "fixture-kit"}
		scope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
		agents := newResourceCatalog(cloneAgentDef)
		agents.Replace(1, []resources.Record[compozyconfig.AgentDef]{
			{ID: "agt-fixture", Scope: scope, Owner: owner, Spec: agent},
		})
		policies := newResourceCatalog(cloneHeartbeatResourceSpec)
		publish := func(revision int64, calls int) {
			policies.Replace(revision, []resources.Record[heartbeat.ResourceSpec]{{
				ID: "hbt-fixture", Scope: scope, Owner: owner,
				Spec: heartbeat.ResourceSpec{AgentName: agent.Name, AgentResourceID: "agt-fixture",
					SourcePath: filepath.Join(root, heartbeat.FileName),
					Body:       fmt.Sprintf("---\ncheck_ins:\n  max_tool_calls: %d\n---\nCheck for work.", calls)},
			}})
		}
		publish(1, 2)
		cfg := testConfig(t, testHomePaths(t))
		catalog := agentCatalogDependency(agents, agentSidecarCatalogs{heartbeat: policies})
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{Config: &cfg, AgentResolver: catalog})
		if err != nil {
			t.Fatal(err)
		}
		info := &session.Info{AgentName: agent.Name, ProfileID: store.DefaultProfileID}
		workspace := new(workspacepkg.ResolvedAgentConfig)
		workspace.RootDir = root
		lens := agentCatalogLensForIdentity(info.WorkspaceID, info.ProfileID, workspace.ProfileName)
		stamp := catalog.projectionHeartbeat(agent.Name, lens)
		if stamp == "" {
			t.Fatal("fixture did not publish heartbeat A")
		}
		ctx := &heartbeatLoadContext{Context: t.Context(), onCheck: func() { publish(2, 3) }}
		first, _, _, err := resolver.cachedAuthorityPolicy(ctx, agent, info, workspace, &cfg)
		if got := first.Frontmatter.CheckIns.MaxToolCalls; err != nil || got == nil || *got != 2 {
			t.Fatalf("first heartbeat A returned %+v, %v", first.Frontmatter.CheckIns, err)
		}
		if len(resolver.authorityCache) != 1 {
			t.Fatalf("expected one cached authority for heartbeat A, got %d", len(resolver.authorityCache))
		}
		for key, entry := range resolver.authorityCache {
			got := entry.policy.Frontmatter.CheckIns.MaxToolCalls
			if key.published != stamp || entry.err != nil || got == nil || *got != 2 {
				t.Fatalf("cached authority for heartbeat A = %+v, %v", entry.policy.Frontmatter.CheckIns, entry.err)
			}
		}
		publish(3, 2)
		last, _, _, err := resolver.cachedAuthorityPolicy(t.Context(), agent, info, workspace, &cfg)
		if got := last.Frontmatter.CheckIns.MaxToolCalls; err != nil || got == nil || *got != 2 {
			t.Fatalf("republished heartbeat A returned %+v, %v", last.Frontmatter.CheckIns, err)
		}
	})

	for _, scope := range []resources.ResourceScope{
		{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"},
		{Kind: resources.ResourceScopeKindProfile, ID: "profile-marketing"},
		{Kind: resources.ResourceScopeKindWorkspaceProfile, ID: "ws-1@pf:marketing"},
	} {
		t.Run(
			"Should resolve extension-owned artifacts and heartbeat policy in "+string(scope.Kind),
			func(t *testing.T) {
				t.Parallel()

				owner := resources.ResourceOwner{
					Kind: extensionResourceOwnerKind,
					ID:   "marketing-kit",
				}
				agentCatalog := newResourceCatalog(cloneAgentDef)
				agentCatalog.Replace(1, []resources.Record[compozyconfig.AgentDef]{
					{
						ID:    "agt-global",
						Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
						Spec:  compozyconfig.AgentDef{Name: "marketer", Prompt: "global marketer"},
					},
					{
						ID:    "agt-marketer",
						Scope: scope,
						Owner: owner,
						Spec:  compozyconfig.AgentDef{Name: "marketer", Prompt: "extension marketer"},
					},
				})
				soulCatalog := newResourceCatalog(cloneSoulResourceSpec)
				soulCatalog.Replace(1, []resources.Record[soul.ResourceSpec]{
					{
						ID:    "sol-marketer",
						Scope: scope,
						Owner: owner,
						Spec: soul.ResourceSpec{
							AgentName:       "marketer",
							AgentResourceID: "agt-marketer",
							SourcePath:      ".compozy/extensions/marketing-kit/agents/marketer/SOUL.md",
							Body:            "Lead with campaign context.",
						},
					},
					{
						ID:    "sol-leak",
						Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
						Owner: owner,
						Spec: soul.ResourceSpec{
							AgentName:       "marketer",
							AgentResourceID: "agt-global",
							SourcePath:      ".compozy/extensions/marketing-kit/agents/marketer/SOUL.md",
							Body:            "Do not attach this global sidecar.",
						},
					},
				})
				heartbeatCatalog := newResourceCatalog(cloneHeartbeatResourceSpec)
				heartbeatCatalog.Replace(1, []resources.Record[heartbeat.ResourceSpec]{{
					ID:    "hbt-marketer",
					Scope: scope,
					Owner: owner,
					Spec: heartbeat.ResourceSpec{
						AgentName:       "marketer",
						AgentResourceID: "agt-marketer",
						SourcePath:      ".compozy/extensions/marketing-kit/agents/marketer/HEARTBEAT.md",
						Body:            "---\ncheck_ins:\n  max_tool_calls: 30\n  max_write_calls: 7\n---\nInspect campaign status and use Compozy task APIs.",
					},
				}})

				dependency := agentCatalogDependency(agentCatalog, agentSidecarCatalogs{
					soul:      soulCatalog,
					heartbeat: heartbeatCatalog,
				})
				resolved := &workspacepkg.ResolvedWorkspace{
					ID: "ws-1", RootDir: t.TempDir(),
					ProfileID: "profile-marketing", ProfileName: "marketing",
				}
				artifacts, err := dependency.ResolveAgentArtifacts("marketer", resolved)
				if err != nil {
					t.Fatalf("ResolveAgentArtifacts(marketer) error = %v", err)
				}
				if !artifacts.PackageOwned {
					t.Fatal("artifacts.PackageOwned = false, want true")
				}
				if got, want := artifacts.Agent.Prompt, "extension marketer"; got != want {
					t.Fatalf("artifacts.Agent.Prompt = %q, want %q", got, want)
				}
				if got, want := artifacts.SoulBody, "Lead with campaign context."; got != want {
					t.Fatalf("artifacts.SoulBody = %q, want %q", got, want)
				}
				if got, want := artifacts.HeartbeatBody, "---\ncheck_ins:\n  max_tool_calls: 30\n  max_write_calls: 7\n---\nInspect campaign status and use Compozy task APIs."; got != want {
					t.Fatalf("artifacts.HeartbeatBody = %q, want %q", got, want)
				}

				observed := dependency.projectionHeartbeat("marketer", agentCatalogLensFor(resolved))
				if want := artifacts.HeartbeatSourcePath + "\x00" + artifacts.HeartbeatBody; observed != want {
					t.Fatalf("observed heartbeat does not match the heartbeat resolved for %s", resolved.ProfileName)
				}
				policy, ok, err := dependency.ResolveHeartbeatPolicy(t.Context(), heartbeat.AuthoringTarget{
					CheckInLimits: &heartbeat.CheckInLimits{MaxToolCalls: 50, MaxWriteCalls: 10},
					AgentName:     "marketer",
					WorkspaceID:   "ws-1",
					WorkspaceRoot: resolved.RootDir,
					ProfileID:     resolved.ProfileID,
					ProfileName:   resolved.ProfileName,
				})
				if err != nil {
					t.Fatalf("ResolveHeartbeatPolicy(marketer) error = %v", err)
				}
				if !ok {
					t.Fatal("ResolveHeartbeatPolicy(marketer) ok = false, want true")
				}
				if !policy.Present || !policy.Valid || !policy.Active {
					t.Fatalf(
						"heartbeat policy flags = present:%v valid:%v active:%v, want all true",
						policy.Present,
						policy.Valid,
						policy.Active,
					)
				}
			},
		)
	}
}

func TestResourceAgentCatalogMatchesExtensionSidecarsByOwnerScopeAndAgentID(t *testing.T) {
	t.Run("Should match extension sidecars by owner scope and agent ID", func(t *testing.T) {
		t.Parallel()

		scope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"}
		owner := resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "kit"}
		otherOwner := resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "other-kit"}
		agentCatalog := newResourceCatalog(cloneAgentDef)
		agentCatalog.Replace(1, []resources.Record[compozyconfig.AgentDef]{
			{
				ID: "shared-agent-id", Scope: scope, Owner: owner,
				Spec: compozyconfig.AgentDef{Name: "coder", Prompt: "extension coder"},
			},
			{
				ID: "plain-agent", Scope: scope,
				Spec: compozyconfig.AgentDef{Name: "plain", Prompt: "operator coder"},
			},
		})
		soulCatalog := newResourceCatalog(cloneSoulResourceSpec)
		soulCatalog.Replace(1, []resources.Record[soul.ResourceSpec]{
			{
				ID: "matching-soul", Scope: scope, Owner: owner,
				Spec: soul.ResourceSpec{
					AgentName: "coder", AgentResourceID: "shared-agent-id", Body: "matching extension soul",
				},
			},
			{
				ID: "wrong-owner-soul", Scope: scope, Owner: otherOwner,
				Spec: soul.ResourceSpec{
					AgentName: "coder", AgentResourceID: "shared-agent-id", Body: "must not attach",
				},
			},
			{
				ID:    "wrong-scope-soul",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Owner: owner,
				Spec: soul.ResourceSpec{
					AgentName: "coder", AgentResourceID: "shared-agent-id", Body: "must not attach either",
				},
			},
		})
		heartbeatCatalog := newResourceCatalog(cloneHeartbeatResourceSpec)
		heartbeatCatalog.Replace(1, []resources.Record[heartbeat.ResourceSpec]{
			{
				ID: "wrong-id-heartbeat", Scope: scope, Owner: owner,
				Spec: heartbeat.ResourceSpec{
					AgentName: "coder", AgentResourceID: "another-agent-id", Body: "must not attach",
				},
			},
			{
				ID: "matching-heartbeat", Scope: scope, Owner: owner,
				Spec: heartbeat.ResourceSpec{
					AgentName: "coder", AgentResourceID: "shared-agent-id", Body: "matching heartbeat",
				},
			},
		})

		dependency := agentCatalogDependency(agentCatalog, agentSidecarCatalogs{
			soul: soulCatalog, heartbeat: heartbeatCatalog,
		})
		resolved := &workspacepkg.ResolvedWorkspace{ID: "ws-1"}
		artifacts, err := dependency.ResolveAgentArtifacts("coder", resolved)
		if err != nil {
			t.Fatalf("ResolveAgentArtifacts(coder) error = %v", err)
		}
		if !artifacts.PackageOwned || artifacts.OwnerKind != string(extensionResourceOwnerKind) ||
			artifacts.OwnerID != "kit" {
			t.Fatalf("extension artifacts ownership = %#v, want package-owned extension/kit", artifacts)
		}
		if artifacts.SoulBody != "matching extension soul" || artifacts.HeartbeatBody != "matching heartbeat" {
			t.Fatalf("extension artifacts sidecars = %#v, want exact owner/scope/id matches", artifacts)
		}
		plain, err := dependency.ResolveAgentArtifacts("plain", resolved)
		if err != nil {
			t.Fatalf("ResolveAgentArtifacts(plain) error = %v", err)
		}
		if plain.PackageOwned {
			t.Fatalf("plain artifacts = %#v, want PackageOwned=false", plain)
		}
	})
}

func TestAgentSkillSmallHelpers(t *testing.T) {
	t.Parallel()

	var nilPublisher agentSkillPublisherFunc
	if err := nilPublisher.Sync(t.Context()); err != nil {
		t.Fatalf("nil publisher Sync() error = %v", err)
	}
	called := false
	publisher := agentSkillPublisherFunc(func(context.Context) error {
		called = true
		return nil
	})
	if err := publisher.Sync(t.Context()); err != nil {
		t.Fatalf("publisher Sync() error = %v", err)
	}
	if !called {
		t.Fatal("publisher Sync() did not call function")
	}
	if agentCatalogDependency(nil) != nil {
		t.Fatal("agentCatalogDependency(nil) != nil")
	}
	if newAgentProjector(nil) != nil {
		t.Fatal("newAgentProjector(nil) != nil")
	}
	if newSkillProjector(nil) != nil {
		t.Fatal("newSkillProjector(nil) != nil")
	}

	var nilPlan *skillResourceProjectionPlan
	if nilPlan.Kind() != "" || nilPlan.Revision() != 0 || nilPlan.OperationCount() != 0 {
		t.Fatalf(
			"nil skillResourceProjectionPlan methods = (%q,%d,%d), want zero values",
			nilPlan.Kind(),
			nilPlan.Revision(),
			nilPlan.OperationCount(),
		)
	}
	plan := &skillResourceProjectionPlan{
		revision: 4,
		records: []resources.Record[skillspkg.SkillResourceSpec]{{
			ID: "skill",
		}},
	}
	if plan.Kind() != skillspkg.SkillResourceKind || plan.Revision() != 4 || plan.OperationCount() != 1 {
		t.Fatalf(
			"skillResourceProjectionPlan methods = (%q,%d,%d), want skill,4,1",
			plan.Kind(),
			plan.Revision(),
			plan.OperationCount(),
		)
	}
}

func TestAgentSkillSourceSyncerReplacesCanonicalSnapshot(t *testing.T) {
	t.Parallel()

	rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
		skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
	agentCatalog := newResourceCatalog(cloneAgentDef)
	desired := agentSkillDeclarations{
		agents: []agentPublicationInput{{
			sourceKey: "test/agent/coder",
			scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			spec: compozyconfig.AgentDef{
				Name:       "coder",
				Prompt:     "Use canonical tools.",
				Tools:      []string{"compozy__lookup"},
				SourcePath: "/extensions/spec-cycle/agents/coder/AGENT.md",
			},
		}},
		skills: []skillPublicationInput{{
			sourceKey: "test/skill/review",
			scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			spec: skillspkg.SkillResourceSpec{
				Name:        "review",
				Description: "Review skill",
				Source:      skillspkg.SkillSourceName(skillspkg.SourceUser),
				Enabled:     true,
			},
		}},
		mcpServers: []mcpServerPublicationInput{{
			sourceKey: "test/mcp/review",
			scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			spec: compozyconfig.MCPServer{
				Name:    "review-mcp",
				Command: "review-command",
			},
		}},
	}
	triggered := make(map[resources.ResourceKind]int)
	syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
		raw: rawStore, agentStore: agentStore, agentCodec: agentCodec,
		agentProjector: newAgentProjector(agentCatalog),
		soulStore:      soulStore, soulCodec: soulCodec,
		heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
		skillStore: skillStore, skillCodec: skillCodec,
		mcpStore: mcpStore, mcpCodec: mcpCodec,
		actor: agentSkillSyncActor(), logger: discardLogger(),
		trigger: func(_ context.Context, kind resources.ResourceKind, _ resources.ReconcileReason) error {
			triggered[kind]++
			return nil
		},
		providers: []agentSkillDeclarationProvider{func(context.Context) (agentSkillDeclarations, error) {
			return desired, nil
		}},
	})

	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	t.Run("Should retain authored agent provenance in the projected catalog", func(t *testing.T) {
		// not parallel: the parent mutates this catalog after the assertion.
		projected, err := agentCatalogDependency(agentCatalog).GetAgent(t.Context(), "coder")
		if err != nil {
			t.Fatalf("GetAgent(coder) error = %v", err)
		}
		if projected.Def.SourcePath != "/extensions/spec-cycle/agents/coder/AGENT.md" {
			t.Fatalf("GetAgent(coder).Def.SourcePath = %q, want authored extension path", projected.Def.SourcePath)
		}
	})
	assertAgentSkillStoreCounts(t, agentStore, skillStore, mcpStore, 1, 1, 1)
	if triggered[compozyconfig.AgentResourceKind] != 1 ||
		triggered[skillspkg.SkillResourceKind] != 1 ||
		triggered[compozyconfig.MCPServerResourceKind] != 1 {
		t.Fatalf("triggered = %#v, want one trigger per migrated kind", triggered)
	}

	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatalf("second Sync() error = %v", err)
	}
	if triggered[compozyconfig.AgentResourceKind] != 1 ||
		triggered[skillspkg.SkillResourceKind] != 1 ||
		triggered[compozyconfig.MCPServerResourceKind] != 1 {
		t.Fatalf("triggered after no-op = %#v, want no additional triggers", triggered)
	}

	desired.agents = nil
	desired.mcpServers = nil
	desired.skills[0].spec.Description = "Updated review skill"
	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatalf("third Sync() error = %v", err)
	}
	assertAgentSkillStoreCounts(t, agentStore, skillStore, mcpStore, 0, 1, 0)
	if triggered[compozyconfig.AgentResourceKind] != 2 ||
		triggered[skillspkg.SkillResourceKind] != 2 ||
		triggered[compozyconfig.MCPServerResourceKind] != 2 {
		t.Fatalf("triggered after replacement = %#v, want stale-delete/update triggers", triggered)
	}
}

func TestAgentSkillSourceSyncerIsolatesExtensionProjectionFailures(t *testing.T) {
	t.Parallel()

	for _, failure := range []string{"none", "sync", "trigger"} {
		t.Run("Should preserve projection errors with "+failure+" failures", func(t *testing.T) {
			t.Parallel()
			laterErr := errors.New("later failure")

			rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
				skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
			skillDecl := func(name string) skillPublicationInput {
				return skillPublicationInput{
					sourceKey: "test/skill/" + name,
					scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
					spec: skillspkg.SkillResourceSpec{
						Name:        name,
						Description: name + " skill",
						Source:      skillspkg.SkillSourceName(skillspkg.SourceUser),
						Enabled:     true,
					},
				}
			}
			rootErr := errors.New("extension: resolve resource root symlink: missing root")
			var projectionErr error = &extensionProjectionError{failures: []error{rootErr}}
			syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
				raw: rawStore, agentStore: agentStore, agentCodec: agentCodec,
				agentProjector: newAgentProjector(newResourceCatalog(cloneAgentDef)),
				soulStore:      soulStore, soulCodec: soulCodec,
				heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
				skillStore: skillStore, skillCodec: skillCodec,
				mcpStore: mcpStore, mcpCodec: mcpCodec,
				actor: agentSkillSyncActor(), logger: discardLogger(),
				providers: []agentSkillDeclarationProvider{
					func(context.Context) (agentSkillDeclarations, error) {
						return agentSkillDeclarations{skills: []skillPublicationInput{skillDecl("healthy-extension")}},
							projectionErr
					},
					func(context.Context) (agentSkillDeclarations, error) {
						return agentSkillDeclarations{skills: []skillPublicationInput{skillDecl("global")}}, nil
					},
				},
			})

			if failure == "sync" {
				syncer.agentProjector = &retryingAgentProjector{buildErrors: []error{laterErr, nil}}
			}
			if failure == "trigger" {
				syncer.trigger = func(context.Context, resources.ResourceKind, resources.ReconcileReason) error { return laterErr }
			}

			err := syncer.Sync(t.Context())
			if !errors.Is(err, rootErr) || !isExtensionProjectionError(err) {
				t.Fatalf("Sync() error = %v, want isolated extension projection error", err)
			}
			if failure != "none" {
				if !errors.Is(err, laterErr) {
					t.Fatalf("Sync() error = %v, want later failure too", err)
				}
				syncer.trigger = nil
				projectionErr = nil
				if err := syncer.Sync(t.Context()); err != nil {
					t.Fatal(err)
				}
				return
			}

			assertAgentSkillStoreCounts(t, agentStore, skillStore, mcpStore, 0, 2, 0)

			projectionErr = nil
			if err := syncer.Sync(t.Context()); err != nil {
				t.Fatalf("Sync() after recovery error = %v", err)
			}
			assertAgentSkillStoreCounts(t, agentStore, skillStore, mcpStore, 0, 2, 0)
		})
	}
}

// Invariant: one broken source never stops the other sources, and the published records of a project or
// profile that does not load stay. Owner: the agent and skill publisher.
func TestAgentSkillPublisherHoldsBrokenSources(t *testing.T) {
	t.Parallel()

	type fixture struct {
		home     compozyconfig.HomePaths
		projects map[string]*workspacepkg.ResolvedWorkspace
		failures map[string]error
		skills   []skillPublicationInput
		tracker  *heldSourceTracker
		// publish runs one pass and lists the published agents and skills.
		publish func() string
	}
	projectAgent := func(name string, prompt string) []compozyconfig.AgentDef {
		return []compozyconfig.AgentDef{{Name: name, Provider: "codex", Prompt: prompt}}
	}
	writeAgent := func(t *testing.T, root string, name string, prompt string) string {
		t.Helper()
		path := filepath.Join(root, "agents", name, "AGENT.md")
		writeDaemonFile(t, path, "---\nname: "+name+"\nprovider: codex\n---\n"+prompt+"\n")
		return path
	}
	setup := func(t *testing.T) *fixture {
		t.Helper()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		f := &fixture{
			home:     home,
			projects: make(map[string]*workspacepkg.ResolvedWorkspace),
			failures: make(map[string]error),
			tracker:  newHeldSourceTracker(discardLogger(), nil),
		}
		registry := &stubHookWorkspaceRegistry{}
		for _, id := range []string{"ws-a", "ws-b"} {
			root := t.TempDir()
			registry.workspaces = append(registry.workspaces, workspacepkg.Workspace{ID: id, Name: id, RootDir: root})
			f.projects[id] = &workspacepkg.ResolvedWorkspace{
				ID: id, RootDir: root, Agents: projectAgent(id+"-agent", "First."),
			}
		}
		resolver := &stubHookWorkspaceResolver{
			resolveFunc: func(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
				if err := f.failures[id]; err != nil {
					return workspacepkg.ResolvedWorkspace{}, err
				}
				return *f.projects[id], nil
			},
		}
		profiles := skillProfileCatalogStub{profiles: []profilepkg.WithCounts{
			{ID: "pf-marketing", Name: "marketing", State: profilepkg.StateActive},
		}}
		rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
			skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
		syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
			raw: rawStore, agentStore: agentStore, agentCodec: agentCodec,
			agentProjector: newAgentProjector(newResourceCatalog(cloneAgentDef)),
			soulStore:      soulStore, soulCodec: soulCodec,
			heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
			skillStore: skillStore, skillCodec: skillCodec,
			mcpStore: mcpStore, mcpCodec: mcpCodec,
			actor: agentSkillSyncActor(), logger: discardLogger(), held: f.tracker,
			providers: []agentSkillDeclarationProvider{
				daemonAgentSkillDeclarationProvider(home, registry, resolver, nil, profiles, discardLogger()),
				func(context.Context) (agentSkillDeclarations, error) {
					return agentSkillDeclarations{skills: f.skills}, nil
				},
			},
		})
		f.publish = func() string {
			t.Helper()
			if err := syncer.Sync(t.Context()); err != nil {
				t.Fatalf("Sync() error = %v, want the healthy sources to publish", err)
			}
			agents, err := agentStore.List(t.Context(), agentSkillSyncActor(), resources.ResourceFilter{})
			if err != nil {
				t.Fatalf("agentStore.List() error = %v", err)
			}
			published := make([]string, 0, len(agents))
			for idx := range agents {
				published = append(published, agents[idx].Spec.Name+"="+strings.TrimSpace(agents[idx].Spec.Prompt))
			}
			skills, err := skillStore.List(t.Context(), agentSkillSyncActor(), resources.ResourceFilter{})
			if err != nil {
				t.Fatalf("skillStore.List() error = %v", err)
			}
			for idx := range skills {
				published = append(published, "skill:"+skills[idx].Spec.Name)
			}
			slices.Sort(published)
			// A profile also publishes the personal agents, with the same name and prompt.
			return strings.Join(slices.Compact(published), " ")
		}
		return f
	}

	t.Run("Should leave out one broken personal agent and publish the others", func(t *testing.T) {
		t.Parallel()

		f := setup(t)
		brokenPath := writeAgent(t, f.home.HomeDir, "reviewer", "First.")
		writeAgent(t, f.home.HomeDir, "writer", "First.")
		if got, want := f.publish(), "reviewer=First. writer=First. ws-a-agent=First. ws-b-agent=First."; got != want {
			t.Fatalf("published = %q, want %q", got, want)
		}

		writeDaemonFile(t, brokenPath, "---\nname: [reviewer\n---\nFirst.\n")
		writeAgent(t, f.home.HomeDir, "writer", "Second.")
		if got, want := f.publish(), "writer=Second. ws-a-agent=First. ws-b-agent=First."; got != want {
			t.Fatalf("published beside a broken agent = %q, want %q", got, want)
		}
		held := f.tracker.HeldSourceDiagnostics()
		if len(held) != 1 || held[0].Layer != "agent" || held[0].Path != brokenPath {
			t.Fatalf("held sources = %#v, want the broken agent %q", held, brokenPath)
		}

		writeAgent(t, f.home.HomeDir, "reviewer", "Repaired.")
		if got, want := f.publish(), "reviewer=Repaired. writer=Second. ws-a-agent=First. ws-b-agent=First."; got != want {
			t.Fatalf("published after the repair = %q, want %q", got, want)
		}
		if held := f.tracker.HeldSourceDiagnostics(); len(held) != 0 {
			t.Fatalf("held sources = %#v, want none after the repair", held)
		}
	})

	t.Run("Should keep the agents of a project and a profile that do not load", func(t *testing.T) {
		t.Parallel()

		f := setup(t)
		profileRoot := filepath.Join(f.home.ProfilesDir, "marketing")
		writeAgent(t, profileRoot, "triage", "First.")
		if got, want := f.publish(), "triage=First. ws-a-agent=First. ws-b-agent=First."; got != want {
			t.Fatalf("published = %q, want %q", got, want)
		}

		f.failures["ws-a"] = errors.New("config: invalid value")
		f.projects["ws-b"].Agents = projectAgent("ws-b-agent", "Second.")
		configPath := filepath.Join(profileRoot, compozyconfig.ConfigName)
		writeDaemonFile(t, configPath, "[skills\n")
		writeAgent(t, profileRoot, "triage", "Second.")
		if got, want := f.publish(), "triage=First. ws-a-agent=First. ws-b-agent=Second."; got != want {
			t.Fatalf("published beside held sources = %q, want %q", got, want)
		}
		layers := make([]string, 0, 2)
		for _, held := range f.tracker.HeldSourceDiagnostics() {
			layers = append(layers, held.Layer)
		}
		if !slices.Equal(layers, []string{"profile", "project"}) {
			t.Fatalf("held layers = %v, want the profile and the project", layers)
		}

		delete(f.failures, "ws-a")
		f.projects["ws-a"].Agents = nil
		writeDaemonFile(t, configPath, "")
		if got, want := f.publish(), "triage=Second. ws-b-agent=Second."; got != want {
			t.Fatalf("published after the repair = %q, want %q", got, want)
		}
	})

	t.Run("Should leave out one invalid skill and publish the others", func(t *testing.T) {
		t.Parallel()

		f := setup(t)
		for _, item := range []struct{ name, description string }{
			{name: "healthy", description: "Healthy skill"},
			{name: "invalid"},
		} {
			f.skills = append(f.skills, skillPublicationInput{
				sourceKey: "test/skill/" + item.name,
				scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				spec: skillspkg.SkillResourceSpec{
					Name: item.name, Description: item.description,
					Source: skillspkg.SkillSourceName(skillspkg.SourceUser), Enabled: true,
				},
			})
		}
		if got, want := f.publish(), "skill:healthy ws-a-agent=First. ws-b-agent=First."; got != want {
			t.Fatalf("published = %q, want %q", got, want)
		}
		held := f.tracker.HeldSourceDiagnostics()
		if len(held) != 1 || held[0].Layer != "skill" || !strings.Contains(held[0].Message, "invalid") {
			t.Fatalf("held sources = %#v, want the invalid skill", held)
		}
	})
}

func TestAgentSkillSourceSyncerRetriesAgentProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should retry projection after the durable resource write stops changing", func(t *testing.T) {
		t.Parallel()

		rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
			skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
		projectionErr := errors.New("projection unavailable")
		projector := &retryingAgentProjector{buildErrors: []error{projectionErr, nil}}
		syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
			raw: rawStore, agentStore: agentStore, agentCodec: agentCodec, agentProjector: projector,
			soulStore: soulStore, soulCodec: soulCodec,
			heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
			skillStore: skillStore, skillCodec: skillCodec,
			mcpStore: mcpStore, mcpCodec: mcpCodec,
			actor: agentSkillSyncActor(), logger: discardLogger(),
			providers: []agentSkillDeclarationProvider{func(context.Context) (agentSkillDeclarations, error) {
				return agentSkillDeclarations{agents: []agentPublicationInput{{
					sourceKey: "test/agent/coder",
					scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
					spec:      compozyconfig.AgentDef{Name: "coder", Provider: "codex", Prompt: "Code."},
				}}}, nil
			}},
		})

		if err := syncer.Sync(t.Context()); !errors.Is(err, projectionErr) {
			t.Fatalf("first Sync() error = %v, want projection failure", err)
		}
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("second Sync() error = %v", err)
		}
		if projector.buildCalls != 2 || projector.applyCalls != 1 {
			t.Fatalf(
				"projection calls = build:%d apply:%d, want build:2 apply:1",
				projector.buildCalls,
				projector.applyCalls,
			)
		}
	})
}

type retryingAgentProjector struct {
	buildErrors []error
	buildCalls  int
	applyCalls  int
}

func (p *retryingAgentProjector) Kind() resources.ResourceKind {
	return compozyconfig.AgentResourceKind
}

func (p *retryingAgentProjector) DependsOn() []resources.ResourceKind {
	return nil
}

func (p *retryingAgentProjector) Build(
	context.Context,
	[]resources.Record[compozyconfig.AgentDef],
) (resources.ProjectionPlan, error) {
	p.buildCalls++
	if p.buildCalls <= len(p.buildErrors) && p.buildErrors[p.buildCalls-1] != nil {
		return nil, p.buildErrors[p.buildCalls-1]
	}
	return retryAgentProjectionPlan{}, nil
}

func (p *retryingAgentProjector) Apply(context.Context, resources.ProjectionPlan) error {
	p.applyCalls++
	return nil
}

type retryAgentProjectionPlan struct{}

func (retryAgentProjectionPlan) Kind() resources.ResourceKind { return compozyconfig.AgentResourceKind }
func (retryAgentProjectionPlan) Revision() int64              { return 0 }
func (retryAgentProjectionPlan) OperationCount() int          { return 0 }

func TestAgentSkillSourceSyncerSyncSkillsProjectsRegistrySynchronously(t *testing.T) {
	t.Parallel()

	t.Run("Should project synchronized marketplace skills into the registry immediately", func(t *testing.T) {
		t.Parallel()

		rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
			skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
		registry := skillspkg.NewRegistry(skillspkg.RegistryConfig{}, skillspkg.WithLogger(discardLogger()))
		desired := agentSkillDeclarations{
			skills: []skillPublicationInput{{
				sourceKey: "test/skill/review",
				scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				spec: skillspkg.SkillResourceSpec{
					Name:        "review",
					Description: "Review skill",
					Source:      skillspkg.SkillSourceName(skillspkg.SourceMarketplace),
					Enabled:     true,
				},
			}},
		}
		triggered := 0
		syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
			raw: rawStore, agentStore: agentStore, agentCodec: agentCodec,
			soulStore: soulStore, soulCodec: soulCodec,
			heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
			skillStore: skillStore, skillCodec: skillCodec, skillProjector: newSkillProjector(registry),
			mcpStore: mcpStore, mcpCodec: mcpCodec,
			actor: agentSkillSyncActor(), logger: discardLogger(),
			trigger: func(_ context.Context, kind resources.ResourceKind, _ resources.ReconcileReason) error {
				if kind == skillspkg.SkillResourceKind {
					triggered++
				}
				return nil
			},
			providers: []agentSkillDeclarationProvider{func(context.Context) (agentSkillDeclarations, error) {
				return desired, nil
			}},
		})

		if _, ok := registry.Get("review"); ok {
			t.Fatal("registry.Get(review) ok = true before SyncSkills, want false")
		}
		if err := syncer.SyncSkills(t.Context()); err != nil {
			t.Fatalf("SyncSkills() error = %v", err)
		}
		skill, ok := registry.Get("review")
		if !ok {
			t.Fatal("registry.Get(review) ok = false after SyncSkills, want projected skill")
		}
		if skill.Source != skillspkg.SourceMarketplace {
			t.Fatalf("skill.Source = %v, want marketplace", skill.Source)
		}
		if triggered != 1 {
			t.Fatalf("skill trigger count = %d, want 1", triggered)
		}
	})
}

func TestAgentSkillSourceSyncerRepairsLegacyManagedAgentRecordsBeforeDecode(t *testing.T) {
	t.Parallel()

	rawStore, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
		skillStore, skillCodec, mcpStore, mcpCodec := agentSkillSyncStores(t)
	legacyScope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-legacy"}
	if _, err := rawStore.PutRaw(
		t.Context(),
		agentSkillSyncActor(),
		resources.RawDraft{
			Kind:  compozyconfig.AgentResourceKind,
			ID:    "daemon.sync.agent.legacy",
			Scope: legacyScope,
			SpecJSON: []byte(`{
				"Name":"general",
				"Tools":["*"],
				"Prompt":"Legacy managed general agent"
			}`),
		},
	); err != nil {
		t.Fatalf("rawStore.PutRaw(legacy agent) error = %v", err)
	}

	syncer := newAgentSkillSourceSyncer(agentSkillSourceSyncerDeps{
		raw: rawStore, agentStore: agentStore, agentCodec: agentCodec,
		soulStore: soulStore, soulCodec: soulCodec,
		heartbeatStore: heartbeatStore, heartbeatCodec: heartbeatCodec,
		skillStore: skillStore, skillCodec: skillCodec,
		mcpStore: mcpStore, mcpCodec: mcpCodec,
		actor: agentSkillSyncActor(), logger: discardLogger(),
		providers: []agentSkillDeclarationProvider{func(context.Context) (agentSkillDeclarations, error) {
			return agentSkillDeclarations{
				agents: []agentPublicationInput{{
					sourceKey: "daemon/general",
					scope:     legacyScope,
					spec: compozyconfig.AgentDef{
						Name:   "general",
						Prompt: "Canonical managed general agent",
					},
				}},
			}, nil
		}},
	})

	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	assertAgentSkillStoreCounts(t, agentStore, skillStore, mcpStore, 1, 0, 0)

	source := agentSkillSyncActor().Source
	rawAgents, err := rawStore.ListRaw(t.Context(), agentSkillSyncActor(), resources.ResourceFilter{
		Kind:   compozyconfig.AgentResourceKind,
		Source: &source,
	})
	if err != nil {
		t.Fatalf("rawStore.ListRaw() error = %v", err)
	}
	if got, want := len(rawAgents), 1; got != want {
		t.Fatalf("len(rawStore.ListRaw()) = %d, want %d", got, want)
	}
	if got, want := rawAgents[0].ID, "daemon.sync.agent.legacy"; got == want {
		t.Fatalf("rawAgents[0].ID = %q, want legacy record replaced", got)
	}

	agents, err := agentStore.List(
		t.Context(),
		agentSkillSyncActor(),
		resources.ResourceFilter{Source: &source},
	)
	if err != nil {
		t.Fatalf("agentStore.List() error = %v", err)
	}
	if got, want := len(agents), 1; got != want {
		t.Fatalf("len(agentStore.List()) = %d, want %d", got, want)
	}
	if got := agents[0].Spec.Tools; len(got) != 0 {
		t.Fatalf("agents[0].Spec.Tools = %#v, want canonical empty tool set", got)
	}
}

func TestAppendAgentAndSkillResourcesPublishesMCPAttachments(t *testing.T) {
	t.Parallel()

	scope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-append"}
	decl := hookspkg.HookDecl{
		Name:    "tool-hook",
		Event:   hookspkg.HookToolPreCall,
		Source:  hookspkg.HookSourceAgentDefinition,
		Mode:    hookspkg.HookModeSync,
		Command: "echo",
		Args:    []string{"ok"},
	}
	desired := agentSkillDeclarations{}
	appendAgentResources(&desired, scope, "append", []compozyconfig.AgentDef{{
		Name:   "coder",
		Prompt: "Prompt",
		MCPServers: []compozyconfig.MCPServer{{
			Name:    "agent-mcp",
			Command: "agent-command",
		}},
		Hooks: []hookspkg.HookDecl{decl},
	}})
	appendSkillResources(&desired, scope, skillPublicationSource{prefix: "append"}, []*skillspkg.Skill{{
		Meta: skillspkg.SkillMeta{
			Name:        "review",
			Description: "Review skill",
		},
		Source:  skillspkg.SourceWorkspace,
		Enabled: true,
		MCPServers: []skillspkg.MCPServerDecl{{
			Name:    "skill-mcp",
			Command: "skill-command",
		}},
		Hooks: []hookspkg.HookDecl{{
			Name:    "skill-hook",
			Event:   hookspkg.HookToolPreCall,
			Source:  hookspkg.HookSourceSkill,
			Mode:    hookspkg.HookModeSync,
			Command: "echo",
		}},
	}})

	if got, want := len(desired.agents), 1; got != want {
		t.Fatalf("len(agents) = %d, want %d", got, want)
	}
	if got, want := len(desired.skills), 1; got != want {
		t.Fatalf("len(skills) = %d, want %d", got, want)
	}
	if got, want := len(desired.mcpServers), 2; got != want {
		t.Fatalf("len(mcpServers) = %d, want %d", got, want)
	}
	if desired.mcpServers[0].spec.Name != "agent-mcp" || desired.mcpServers[1].spec.Name != "skill-mcp" {
		t.Fatalf("mcpServers = %#v, want agent and skill MCP attachments", desired.mcpServers)
	}

	t.Run("Should publish only the winning homonym MCP attachment", func(t *testing.T) {
		t.Parallel()

		winnerDesired := agentSkillDeclarations{}
		appendSkillResources(
			&winnerDesired,
			scope,
			skillPublicationSource{prefix: "append"},
			[]*skillspkg.Skill{
				{
					Meta:    skillspkg.SkillMeta{Name: "review", Description: "First root"},
					RootID:  "first",
					Enabled: true,
					MCPServers: []skillspkg.MCPServerDecl{{
						Name: "first-mcp", Command: "first-command",
					}},
				},
				{
					Meta:    skillspkg.SkillMeta{Name: "review", Description: "Winning root"},
					RootID:  "winner",
					Enabled: true,
					MCPServers: []skillspkg.MCPServerDecl{{
						Name: "winner-mcp", Command: "winner-command",
					}},
				},
			},
		)

		if got, want := len(winnerDesired.skills), 2; got != want {
			t.Fatalf("len(skills) = %d, want %d physical candidates", got, want)
		}
		if got, want := len(winnerDesired.mcpServers), 1; got != want {
			t.Fatalf("len(mcpServers) = %d, want %d winner attachment", got, want)
		}
		if got, want := winnerDesired.mcpServers[0].spec.Name, "winner-mcp"; got != want {
			t.Fatalf("mcpServers[0].spec.Name = %q, want %q", got, want)
		}
	})
}

func TestAgentDefinitionSyncRuntimeWiring(t *testing.T) {
	t.Parallel()

	t.Run("Should inject the boot publisher into both server transports", func(t *testing.T) {
		t.Parallel()

		_, httpDeps, udsDeps := bootModelCatalogTestDaemon(t, nil)
		if httpDeps.AgentDefinitionSync == nil {
			t.Fatal("HTTP RuntimeDeps AgentDefinitionSync = nil, want boot publisher")
		}
		if udsDeps.AgentDefinitionSync == nil {
			t.Fatal("UDS RuntimeDeps AgentDefinitionSync = nil, want boot publisher")
		}
		if httpDeps.AgentDefinitionSync != udsDeps.AgentDefinitionSync {
			t.Fatal("HTTP and UDS received different agent definition sync publishers")
		}
	})
}

func agentSkillSyncStores(
	t *testing.T,
) (
	resources.RawStore,
	resources.Store[compozyconfig.AgentDef],
	resources.KindCodec[compozyconfig.AgentDef],
	resources.Store[soul.ResourceSpec],
	resources.KindCodec[soul.ResourceSpec],
	resources.Store[heartbeat.ResourceSpec],
	resources.KindCodec[heartbeat.ResourceSpec],
	resources.Store[skillspkg.SkillResourceSpec],
	resources.KindCodec[skillspkg.SkillResourceSpec],
	resources.Store[compozyconfig.MCPServer],
	resources.KindCodec[compozyconfig.MCPServer],
) {
	t.Helper()

	db := openDaemonTestGlobalDB(t)
	kernel, err := resources.NewKernel(db.DB())
	if err != nil {
		t.Fatalf("resources.NewKernel() error = %v", err)
	}
	agentCodec, err := compozyconfig.NewAgentResourceCodec()
	if err != nil {
		t.Fatalf("compozyconfig.NewAgentResourceCodec() error = %v", err)
	}
	agentStore, err := resources.NewStore(kernel, agentCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(agent) error = %v", err)
	}
	soulCodec, err := soul.NewResourceCodec()
	if err != nil {
		t.Fatalf("soul.NewResourceCodec() error = %v", err)
	}
	soulStore, err := resources.NewStore(kernel, soulCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(soul) error = %v", err)
	}
	heartbeatCodec, err := heartbeat.NewResourceCodec()
	if err != nil {
		t.Fatalf("heartbeat.NewResourceCodec() error = %v", err)
	}
	heartbeatStore, err := resources.NewStore(kernel, heartbeatCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(heartbeat) error = %v", err)
	}
	skillCodec, err := skillspkg.NewResourceCodec()
	if err != nil {
		t.Fatalf("skillspkg.NewResourceCodec() error = %v", err)
	}
	skillStore, err := resources.NewStore(kernel, skillCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(skill) error = %v", err)
	}
	mcpCodec, err := compozyconfig.NewMCPServerResourceCodec()
	if err != nil {
		t.Fatalf("compozyconfig.NewMCPServerResourceCodec() error = %v", err)
	}
	mcpStore, err := resources.NewStore(kernel, mcpCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(mcp) error = %v", err)
	}
	return kernel, agentStore, agentCodec, soulStore, soulCodec, heartbeatStore, heartbeatCodec,
		skillStore, skillCodec, mcpStore, mcpCodec
}

func assertAgentSkillStoreCounts(
	t *testing.T,
	agentStore resources.Store[compozyconfig.AgentDef],
	skillStore resources.Store[skillspkg.SkillResourceSpec],
	mcpStore resources.Store[compozyconfig.MCPServer],
	wantAgents int,
	wantSkills int,
	wantMCP int,
) {
	t.Helper()

	source := agentSkillSyncActor().Source
	agents, err := agentStore.List(
		t.Context(),
		agentSkillSyncActor(),
		resources.ResourceFilter{Source: &source},
	)
	if err != nil {
		t.Fatalf("agentStore.List() error = %v", err)
	}
	skills, err := skillStore.List(
		t.Context(),
		agentSkillSyncActor(),
		resources.ResourceFilter{Source: &source},
	)
	if err != nil {
		t.Fatalf("skillStore.List() error = %v", err)
	}
	servers, err := mcpStore.List(
		t.Context(),
		agentSkillSyncActor(),
		resources.ResourceFilter{Source: &source},
	)
	if err != nil {
		t.Fatalf("mcpStore.List() error = %v", err)
	}
	if len(agents) != wantAgents || len(skills) != wantSkills || len(servers) != wantMCP {
		t.Fatalf(
			"store counts = agents:%d skills:%d mcp:%d, want agents:%d skills:%d mcp:%d",
			len(agents),
			len(skills),
			len(servers),
			wantAgents,
			wantSkills,
			wantMCP,
		)
	}
}

type heartbeatLoadContext struct {
	context.Context
	onCheck func()
}

func (c *heartbeatLoadContext) Err() error {
	if check := c.onCheck; check != nil {
		c.onCheck = nil
		check()
	}
	return c.Context.Err()
}
