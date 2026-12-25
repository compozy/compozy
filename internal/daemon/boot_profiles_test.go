package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

func TestDaemonProfileEventRecorder(t *testing.T) {
	t.Run("Should reconcile usage asynchronously with bounded resolution and joined shutdown", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		entered := make(chan context.Context, 2)
		cfg := testConfig(t, testHomePaths(t))
		provider := compozyconfig.BuiltinProviders()["openrouter"]
		provider.CredentialSlots[0].SecretRef = "env:USAGE_TEST_KEY"
		cfg.Providers = map[string]compozyconfig.ProviderConfig{"openrouter": provider}
		resolver := &providerUsageResolver{
			cfg:     cfg,
			home:    testHomePaths(t),
			baseEnv: []string{"HOME=" + t.TempDir()},
			collectors: providerusage.Registry{
				"openrouter": providerusage.NewOpenRouterCollector(),
			},
			secrets: usageBlockedSecretResolver{entered: entered},
		}
		runtime := &providerUsageRuntime{
			resolver: resolver,
			ctx:      ctx,
			Manager: providerusage.NewService(
				providerusage.Options{Resolver: resolver, Collectors: resolver.collectors},
			),
		}
		t.Cleanup(func() {
			cancel()
			if err := runtime.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		runtime.startProfileWorker(nil)
		recorder := &daemonProfileEventRecorder{state: &bootState{providerUsage: runtime}}
		recorded := make(chan struct{})
		go func() { recorder.RecordProfileEvent(profile.Event{Name: eventspkg.ProfileCreated}); close(recorded) }()
		var resolution context.Context
		select {
		case resolution = <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("resolution did not start")
		}
		select {
		case <-recorded:
		case <-time.After(time.Second):
			t.Fatal("profile event blocked on credential resolution")
		}
		if _, bounded := resolution.Deadline(); !bounded {
			t.Fatal("resolution context is unbounded")
		}
		for range 10 {
			recorder.RecordProfileEvent(profile.Event{Name: eventspkg.ProfileCreated})
		}
		if err := runtime.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if resolution.Err() == nil {
			t.Fatal("shutdown did not cancel resolution")
		}
	})

	for _, tc := range []struct {
		name     string
		reserved bool
	}{
		{name: "Should start provider usage when a profile is archived"},
		{name: "Should start provider usage when a profile is reserved", reserved: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			database := openDaemonTestGlobalDB(t)
			home := testHomePaths(t)
			manager, err := profile.NewManager(profile.WithStore(database), profile.WithHomePaths(home))
			if err != nil {
				t.Fatalf("profile.NewManager() error = %v", err)
			}
			inactive, err := manager.Create(t.Context(), profile.CreateInput{Name: "open-design"})
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if tc.reserved {
				if err := os.Mkdir(filepath.Join(home.ProfilesDir, "conflicting-name"), 0o700); err != nil {
					t.Fatalf("create conflicting destination: %v", err)
				}
				plan, err := manager.PrepareRename(t.Context(), inactive.Name, "conflicting-name")
				if err != nil {
					t.Fatalf("PrepareRename() error = %v", err)
				}
				if _, err := manager.Rename(t.Context(), inactive.Name, profile.RenameOptions{
					NewName: "conflicting-name", PlanRevision: plan.Revision, Repos: profile.RepoChoice{None: true},
				}); err == nil || !strings.Contains(err.Error(), "rename target") || !strings.Contains(err.Error(), "already exists") {
					t.Fatalf("Rename() error = %v, want the destination conflict", err)
				}
				if _, err := manager.ProfileName(t.Context(), inactive.ID); !errors.Is(err, profile.ErrUnavailable) {
					t.Fatalf("ProfileName() error = %v, want ErrUnavailable", err)
				}
			} else {
				plan, err := manager.PrepareArchive(t.Context(), inactive.Name)
				if err != nil {
					t.Fatalf("PrepareArchive() error = %v", err)
				}
				if _, err := manager.Archive(t.Context(), inactive.Name, plan.Revision); err != nil {
					t.Fatalf("Archive() error = %v", err)
				}
			}
			cfg := testConfig(t, home)
			// Disabled usage still reconciles every profile at boot, without collecting.
			cfg.ProviderUsage.Enabled = false
			state := &bootState{cfg: cfg, profiles: manager}
			cleanup := &bootCleanup{}
			t.Cleanup(func() {
				for _, fn := range cleanup.fns {
					if err := fn(context.Background()); err != nil {
						t.Error(err)
					}
				}
			})
			daemon := &Daemon{homePaths: home, now: time.Now}
			if err := daemon.bootProviderUsage(t.Context(), state, cleanup); err != nil {
				t.Fatalf("bootProviderUsage() error = %v, want the inactive profile skipped", err)
			}
			resolver := state.providerUsage.resolver
			targets, err := resolver.Targets(t.Context(), inactive.ID)
			if err != nil || len(targets) != 0 {
				t.Fatalf("Targets(inactive) = %d targets, %v; want none and no error", len(targets), err)
			}
			targets, err = resolver.Targets(t.Context(), store.DefaultProfileID)
			if err != nil || len(targets) == 0 {
				t.Fatalf("Targets(default) = %d targets, %v; want the active profile resolved", len(targets), err)
			}
		})
	}

	t.Run("Should propagate canceled profile lookups from usage target resolution", func(t *testing.T) {
		t.Parallel()
		database := openDaemonTestGlobalDB(t)
		home := testHomePaths(t)
		manager, err := profile.NewManager(profile.WithStore(database), profile.WithHomePaths(home))
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		resolver := &providerUsageResolver{cfg: testConfig(t, home), profiles: manager}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cancel()
		targets, err := resolver.Targets(ctx, store.DefaultProfileID)
		if len(targets) != 0 || !errors.Is(err, context.Canceled) {
			t.Fatalf("Targets(canceled) = %d targets, %v; want none and context.Canceled", len(targets), err)
		}
	})

	t.Run("Should close ProviderUsage subscriptions after profile deletion", func(t *testing.T) {
		t.Parallel()
		manager := providerusage.NewService(providerusage.Options{Resolver: &providerusage.TargetCatalog{}})

		deleted, unsubscribe := manager.Subscribe("deleted-profile")
		defer unsubscribe()
		runtime := &providerUsageRuntime{Manager: manager, resolver: &providerUsageResolver{}, ctx: t.Context()}
		t.Cleanup(func() {
			if err := runtime.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		runtime.startProfileWorker(nil)
		recorder := &daemonProfileEventRecorder{state: &bootState{providerUsage: runtime}}
		recorder.RecordProfileEvent(profile.Event{Name: eventspkg.ProfileDeleted, ProfileID: "deleted-profile"})
		select {
		case _, ok := <-deleted:
			if ok {
				t.Fatal("deleted profile subscription remains open")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("profile deletion did not reach provider usage")
		}
	})
	t.Parallel()

	t.Run("Should retain an archive event after its subject becomes unavailable", func(t *testing.T) {
		t.Parallel()
		database := openDaemonTestGlobalDB(t)
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		now := time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)
		manager, err := profile.NewManager(
			profile.WithStore(database), profile.WithHomePaths(home),
			profile.WithEventRecorder(&daemonProfileEventRecorder{
				writer: database, now: func() time.Time { return now },
			}),
		)
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		created, err := manager.Create(t.Context(), profile.CreateInput{Name: "delivery-review"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		plan, err := manager.PrepareArchive(t.Context(), created.Name)
		if err != nil {
			t.Fatalf("PrepareArchive() error = %v", err)
		}
		if _, err := manager.Archive(t.Context(), created.Name, plan.Revision); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		entries, err := database.ListEventSummaries(t.Context(), store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.ProfileArchived,
		})
		if err != nil {
			t.Fatalf("ListEventSummaries() error = %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("archive events = %d, want one durable event", len(entries))
		}
		var event profile.Event
		if err := json.Unmarshal(entries[0].ContentValue(), &event); err != nil {
			t.Fatalf("decode archive event: %v", err)
		}
		if event.ProfileID != created.ID || event.ProfileName != created.Name || event.OperationID == "" {
			t.Fatalf("archive event = %#v, want the archived subject and operation", event)
		}
		if err := database.WriteEventSummary(t.Context(), store.EventSummary{
			ProfileID: created.ID, Type: eventspkg.ProfileIdentityUpdated, Timestamp: now,
		}); err == nil || !strings.Contains(err.Error(), "profile_archived") {
			t.Fatalf("ordinary event write error = %v, want profile_archived", err)
		}
		if _, err := manager.UpdateIdentity(t.Context(), created.Name, profile.IdentityPatch{
			Color: new("#b27051"),
		}); err != nil {
			t.Fatalf("UpdateIdentity(archived) error = %v", err)
		}
		entries, err = database.ListEventSummaries(t.Context(), store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.ProfileIdentityUpdated,
		})
		if err != nil {
			t.Fatalf("ListEventSummaries(identity update) error = %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("archived identity events = %d, want one durable event", len(entries))
		}
		if err := json.Unmarshal(entries[0].ContentValue(), &event); err != nil {
			t.Fatalf("decode archived identity event: %v", err)
		}
		if event.ProfileID != created.ID || event.ProfileName != created.Name {
			t.Fatalf("archived identity event = %#v, want the original subject", event)
		}
	})

	t.Run("Should retain a failed lifecycle event while its owner is reserved", func(t *testing.T) {
		t.Parallel()
		database := openDaemonTestGlobalDB(t)
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		now := time.Date(2026, 10, 3, 14, 0, 0, 0, time.UTC)
		manager, err := profile.NewManager(
			profile.WithStore(database), profile.WithHomePaths(home),
			profile.WithClock(func() time.Time { return now }),
			profile.WithEventRecorder(&daemonProfileEventRecorder{
				writer: database, now: func() time.Time { return now },
			}),
		)
		if err != nil {
			t.Fatalf("profile.NewManager() error = %v", err)
		}
		created, err := manager.Create(t.Context(), profile.CreateInput{Name: "recovery-notes"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := os.Mkdir(filepath.Join(home.ProfilesDir, "recovery-guides"), 0o700); err != nil {
			t.Fatalf("create conflicting destination: %v", err)
		}
		plan, err := manager.PrepareRename(t.Context(), created.Name, "recovery-guides")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(t.Context(), created.Name, profile.RenameOptions{
			NewName: "recovery-guides", PlanRevision: plan.Revision, Repos: profile.RepoChoice{None: true},
		}); err == nil {
			t.Fatal("Rename() succeeded despite the conflicting destination")
		}
		ops, err := manager.ListOps(t.Context())
		if err != nil {
			t.Fatalf("ListOps() error = %v", err)
		}
		var failed profile.LifecycleOp
		for _, op := range ops {
			if op.Kind == "rename" {
				failed = op
			}
		}
		if failed.Status != "failed" || failed.Step != "rename_profile" {
			t.Fatalf("rename operation = %#v, want failed filesystem step", failed)
		}
		entries, err := database.ListEventSummaries(t.Context(), store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.ProfileLifecycleOpFailed,
		})
		if err != nil {
			t.Fatalf("ListEventSummaries() error = %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("failure events = %d, want one durable event", len(entries))
		}
		var event profile.Event
		if err := json.Unmarshal(entries[0].ContentValue(), &event); err != nil {
			t.Fatalf("decode failure event: %v", err)
		}
		if event.ProfileID != created.ID || event.ProfileName != failed.Profile ||
			event.OperationID != failed.ID || event.Error != failed.Error {
			t.Fatalf("failure event = %#v, want the reserved owner and failed operation %#v", event, failed)
		}
		if err := database.WriteEventSummary(t.Context(), store.EventSummary{
			ProfileID: created.ID, Type: eventspkg.ProfileIdentityUpdated, Timestamp: now,
		}); err == nil || !strings.Contains(err.Error(), "profile_unavailable") {
			t.Fatalf("ordinary event write error = %v, want profile_unavailable", err)
		}
	})

	for _, testCase := range []struct {
		name      string
		eventName string
	}{
		{name: "Should persist deleted profile events under the permanent operator owner", eventName: eventspkg.ProfileDeleted},
		{name: "Should persist lifecycle recovery events under the permanent operator owner", eventName: eventspkg.ProfileLifecycleOpRecovered},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
			writer := &profileEventSummaryWriterStub{}
			recorder := &daemonProfileEventRecorder{writer: writer, now: func() time.Time { return now }}
			event := profile.Event{
				Name: testCase.eventName, ProfileID: "deleted-profile", ProfileName: "growth", OperationID: "op-delete",
			}

			recorder.RecordProfileEvent(event)

			if writer.summary.ProfileID != store.DefaultProfileID {
				t.Fatalf(
					"stored event owner = %q, want permanent operator profile %q",
					writer.summary.ProfileID,
					store.DefaultProfileID,
				)
			}
			var payload profile.Event
			if err := json.Unmarshal(writer.summary.Content, &payload); err != nil {
				t.Fatalf("decode stored profile event payload error = %v", err)
			}
			if payload.ProfileID != event.ProfileID || payload.ProfileName != event.ProfileName {
				t.Fatalf("stored profile event subject = %#v, want %#v", payload, event)
			}
		})
	}
	t.Run("Should republish profile-owned skills and hooks after the lifecycle event is durable", func(t *testing.T) {
		t.Parallel()

		writer := &profileEventSummaryWriterStub{}
		syncCalls, hookSyncCalls := 0, 0
		state := &bootState{
			agentSkillResources: agentSkillPublisherFunc(func(context.Context) error {
				syncCalls++
				if writer.summary.Type == "" {
					t.Fatal("skill republication ran before the profile event was durable")
				}
				return nil
			}),
			hookBindings: hookBindingPublisherFunc(func(context.Context) error {
				hookSyncCalls++
				if syncCalls == 0 {
					t.Fatal("hook republication ran before the skills that declare hooks")
				}
				return nil
			}),
		}
		recorder := &daemonProfileEventRecorder{writer: writer, state: state}

		recorder.RecordProfileEvent(profile.Event{
			Name: "profile.renamed", ProfileID: "profile-growth", ProfileName: "growth",
			PreviousProfileName: "marketing", OperationID: "op-rename",
		})

		if syncCalls != 1 {
			t.Fatalf("profile skill republication calls = %d, want 1", syncCalls)
		}
		if hookSyncCalls != 1 {
			t.Fatalf("profile hook republication calls = %d, want 1", hookSyncCalls)
		}
	})

	t.Run("Should sweep terminal runtime state when a profile is archived", func(t *testing.T) {
		t.Parallel()
		manager, err := terminalpkg.NewManager(terminalpkg.WithJournal(nativeTerminalJournalStub{}))
		if err != nil {
			t.Fatalf("terminal.NewManager() error = %v", err)
		}
		if err := manager.Start(t.Context()); err != nil {
			t.Fatalf("terminal manager Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Errorf("terminal manager Shutdown() error = %v", err)
			}
		})
		handle, err := manager.OpenPipe(t.Context(), terminalpkg.PipeRequest{
			WS: "workspace-a", Cwd: t.TempDir(), Argv: []string{"sh", "-c", "sleep 300"},
			Actor: terminalpkg.Actor{
				Kind: terminalpkg.ActorKindAgent, ID: "agent", ProfileID: "profile-a",
				SessionID: "session-a", RunID: "run-a", Generation: 1,
			},
		})
		if err != nil {
			t.Fatalf("OpenPipe() error = %v", err)
		}
		recorder := &daemonProfileEventRecorder{
			writer: &profileEventSummaryWriterStub{}, state: &bootState{terminals: manager},
		}
		recorder.RecordProfileEvent(profile.Event{
			Name:        eventspkg.ProfileArchived,
			ProfileID:   "profile-a",
			ProfileName: "marketing",
			OperationID: "op-archive",
		})
		items, err := manager.List(t.Context(), "workspace-a", store.ReadScope{ProfileID: "profile-a"})
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if len(items) != 0 || handle.Info().Exit == nil {
			t.Fatalf("after archive items=%d exit=%#v, want empty and drained", len(items), handle.Info().Exit)
		}
	})
}

type profileEventSummaryWriterStub struct {
	summary store.EventSummary
}

func (s *profileEventSummaryWriterStub) WriteEventSummary(
	_ context.Context,
	summary store.EventSummary,
) error {
	s.summary = summary
	return nil
}

func (s *profileEventSummaryWriterStub) ListEventSummaries(
	context.Context,
	store.EventSummaryQuery,
) ([]store.EventSummary, error) {
	return nil, nil
}

type usageBlockedSecretResolver struct{ entered chan context.Context }

func (r usageBlockedSecretResolver) ResolveRef(ctx context.Context, _ string) (string, error) {
	select {
	case r.entered <- ctx:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	<-ctx.Done()
	return "", ctx.Err()
}
