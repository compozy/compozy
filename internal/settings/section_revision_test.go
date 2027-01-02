package settings

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const testOverlayLockHelperHomeEnv = "COMPOZY_TEST_OVERLAY_LOCK_HOME"

type countingInvalidatingWorkspaceResolver struct {
	fakeWorkspaceResolver
	invalidations atomic.Int32
}

func (r *countingInvalidatingWorkspaceResolver) Invalidate(string) {
	r.invalidations.Add(1)
}

type failAfterInvalidationCatalog struct {
	*recordingCmdPaletteCatalog
	resolver *countingInvalidatingWorkspaceResolver
	fail     atomic.Bool
	err      error
}

func (c *failAfterInvalidationCatalog) Catalog(
	ctx context.Context,
	request cmdpalette.CatalogRequest,
) (cmdpalette.Catalog, error) {
	if c.fail.Load() && c.resolver.invalidations.Load() > 0 {
		return cmdpalette.Catalog{}, c.err
	}
	return c.recordingCmdPaletteCatalog.Catalog(ctx, request)
}

type runtimeApplierFunc func(ctx context.Context, snap *compozyconfig.Config) []ApplyFailure

func (fn runtimeApplierFunc) ApplyActiveConfig(
	ctx context.Context, snap *compozyconfig.Config,
) []ApplyFailure {
	return fn(ctx, snap)
}

func testSectionRevisionServiceWithDeps(
	t *testing.T, homePaths compozyconfig.HomePaths, deps Dependencies,
) Service {
	t.Helper()
	db, err := openSettingsTestGlobalDB(t.Context(), t, homePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := db.Close(context.Background()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	deps.ApplyRecords = NewConfigApplyRecordRepository(db.DB(), nil)
	return testService(t, homePaths, deps)
}

func testSectionRevisionService(t *testing.T, homePaths compozyconfig.HomePaths) Service {
	t.Helper()
	return testSectionRevisionServiceWithDeps(t, homePaths, Dependencies{})
}

// TestConfigOverlayLockHelperProcess acts as a second OS process holding the config
// overlay file lock until its parent closes stdin, then commits an overlay edit.
func TestConfigOverlayLockHelperProcess(t *testing.T) {
	homeDir := strings.TrimSpace(os.Getenv(testOverlayLockHelperHomeEnv))
	if homeDir == "" {
		return
	}
	homePaths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom(%q) error = %v", homeDir, err)
	}
	target, err := compozyconfig.ResolveConfigWriteTarget(homePaths, "", compozyconfig.WriteScopeUser, "")
	if err != nil {
		t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
	}
	err = compozyconfig.WithConfigOverlayLock(
		t.Context(),
		homePaths,
		func(lock *compozyconfig.OverlayWriteLock) error {
			if _, writeErr := fmt.Fprintln(os.Stdout, "OVERLAY_LOCKED"); writeErr != nil {
				return writeErr
			}
			scanner := bufio.NewScanner(os.Stdin)
			scanner.Scan()
			_, editErr := lock.EditConfigOverlay("", target, func(editor *compozyconfig.OverlayEditor) error {
				return editor.SetValue([]string{"automation", "max_concurrent_jobs"}, int64(8))
			})
			return editErr
		},
	)
	if err != nil {
		t.Fatalf("helper WithConfigOverlayLock() error = %v", err)
	}
}

// Invariant: section revisions detect concurrent and cross-section inherited-state changes
// before any disk write occurs, while omitting expected_revision stays accepted for compatibility.
func TestSectionRevisionStaleWriteProtection(t *testing.T) {
	t.Parallel()

	t.Run("Should reject stale writes with StaleRevisionError without modifying config", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		svc := testSectionRevisionService(t, homePaths)

		firstRead, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
		if err != nil {
			t.Fatalf("GetSection(first) error = %v", err)
		}
		if !strings.HasPrefix(firstRead.Revision, "sha256:") {
			t.Fatalf("first revision = %q, want sha256: prefix", firstRead.Revision)
		}
		secondRead, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
		if err != nil {
			t.Fatalf("GetSection(second) error = %v", err)
		}
		if secondRead.Revision != firstRead.Revision {
			t.Fatalf("revision drifted across identical reads: %q != %q", secondRead.Revision, firstRead.Revision)
		}

		// Writer A saves with the current revision.
		writerA := firstRead.Automation.Config
		writerA.MaxConcurrentJobs = 7
		applyA, err := svc.ApplySection(ctx, SectionUpdateRequest{
			Section:          SectionAutomation,
			ExpectedRevision: firstRead.Revision,
			Automation:       &writerA,
		})
		if err != nil {
			t.Fatalf("ApplySection(writer A) error = %v", err)
		}
		if applyA.Revision == "" || applyA.Revision == firstRead.Revision {
			t.Fatalf(
				"writer A revision = %q, want updated revision distinct from %q",
				applyA.Revision,
				firstRead.Revision,
			)
		}

		// Writer B attempts to save with the stale revision.
		writerB := firstRead.Automation.Config
		writerB.MaxConcurrentJobs = 2
		_, err = svc.ApplySection(ctx, SectionUpdateRequest{
			Section:          SectionAutomation,
			ExpectedRevision: firstRead.Revision,
			Automation:       &writerB,
		})
		stale, ok := errors.AsType[*StaleRevisionError](err)
		if !ok {
			t.Fatalf("ApplySection(writer B) error = %v, want *StaleRevisionError", err)
		}
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("StaleRevisionError does not unwrap to ErrConflict: %v", err)
		}
		if stale.CurrentRevision != applyA.Revision {
			t.Fatalf("stale.CurrentRevision = %q, want %q", stale.CurrentRevision, applyA.Revision)
		}

		// Persisted config must still hold writer A's value.
		after, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
		if err != nil {
			t.Fatalf("GetSection(after) error = %v", err)
		}
		if after.Automation.Config.MaxConcurrentJobs != 7 {
			t.Fatalf("MaxConcurrentJobs = %d, want 7 (writer A preserved)", after.Automation.Config.MaxConcurrentJobs)
		}
	})

	t.Run("Should invalidate automation revision when defaults.timezone changes in general", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, "[defaults]\ntimezone = \"UTC\"\n")
		svc := testSectionRevisionService(t, homePaths)

		automationBefore, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
		if err != nil {
			t.Fatalf("GetSection(automation before) error = %v", err)
		}
		if !automationBefore.Automation.Config.TimezoneInherited {
			t.Fatalf("expected automation timezone to be inherited initially")
		}

		generalBefore, err := svc.GetSection(ctx, SectionRequest{Section: SectionGeneral})
		if err != nil {
			t.Fatalf("GetSection(general before) error = %v", err)
		}
		updatedGeneral := generalBefore.General.Settings
		updatedGeneral.Timezone = new("America/Sao_Paulo")
		if _, err := svc.ApplySection(ctx, SectionUpdateRequest{
			Section:          SectionGeneral,
			ExpectedRevision: generalBefore.Revision,
			General:          &updatedGeneral,
		}); err != nil {
			t.Fatalf("ApplySection(general timezone) error = %v", err)
		}

		// Stale automation editor still carrying UTC and old revision must be rejected so it
		// cannot write an unintended automation.timezone = "UTC" override.
		staleAutomation := automationBefore.Automation.Config
		staleAutomation.MaxConcurrentJobs = 9
		_, err = svc.ApplySection(ctx, SectionUpdateRequest{
			Section:          SectionAutomation,
			ExpectedRevision: automationBefore.Revision,
			Automation:       &staleAutomation,
		})
		if _, ok := errors.AsType[*StaleRevisionError](err); !ok {
			t.Fatalf("ApplySection(stale automation) error = %v, want *StaleRevisionError", err)
		}

		automationAfter, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
		if err != nil {
			t.Fatalf("GetSection(automation after) error = %v", err)
		}
		if !automationAfter.Automation.Config.TimezoneInherited ||
			automationAfter.Automation.Config.Timezone != "America/Sao_Paulo" {
			t.Fatalf(
				"automation timezone = (%q, inherited=%v), want (America/Sao_Paulo, true)",
				automationAfter.Automation.Config.Timezone,
				automationAfter.Automation.Config.TimezoneInherited,
			)
		}
	})

	t.Run("Should keep persona revision valid when general timezone changes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, "[defaults]\ntimezone = \"UTC\"\n")
		svc := testSectionRevisionService(t, homePaths)

		personaBefore, err := svc.GetSection(ctx, SectionRequest{Section: SectionPersona})
		if err != nil {
			t.Fatalf("GetSection(persona before) error = %v", err)
		}
		generalBefore, err := svc.GetSection(ctx, SectionRequest{Section: SectionGeneral})
		if err != nil {
			t.Fatalf("GetSection(general before) error = %v", err)
		}
		updatedGeneral := generalBefore.General.Settings
		updatedGeneral.Timezone = new("America/Sao_Paulo")
		if _, err := svc.ApplySection(ctx, SectionUpdateRequest{
			Section:          SectionGeneral,
			ExpectedRevision: generalBefore.Revision,
			General:          &updatedGeneral,
		}); err != nil {
			t.Fatalf("ApplySection(general timezone) error = %v", err)
		}

		// Saving Persona with its pre-change revision must succeed because General owns timezone.
		updatedPersona := personaBefore.Persona.Config
		updatedPersona.Agent = "reviewer"
		if _, err := svc.ApplySection(ctx, SectionUpdateRequest{
			Section:          SectionPersona,
			ExpectedRevision: personaBefore.Revision,
			Persona:          &updatedPersona,
		}); err != nil {
			t.Fatalf("ApplySection(persona after general timezone) error = %v", err)
		}
	})

	t.Run(
		"Should capture the written revision inside the overlay lock before concurrent post-unlock edits",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			homePaths := testHomePaths(t)
			target, err := compozyconfig.ResolveConfigWriteTarget(homePaths, "", compozyconfig.WriteScopeUser, "")
			if err != nil {
				t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
			}
			interleaved := false
			var interleaveErr error
			svc := testSectionRevisionServiceWithDeps(t, homePaths, Dependencies{
				RuntimeApplier: runtimeApplierFunc(func(context.Context, *compozyconfig.Config) []ApplyFailure {
					if interleaved {
						return nil
					}
					interleaved = true
					_, interleaveErr = compozyconfig.EditConfigOverlay(
						homePaths,
						"",
						target,
						func(editor *compozyconfig.OverlayEditor) error {
							return editor.SetValue([]string{"provider_usage", "refresh_interval"}, "15m")
						},
					)
					return nil
				}),
			})

			before, err := svc.GetSection(ctx, SectionRequest{Section: SectionProviderUsage})
			if err != nil {
				t.Fatalf("GetSection(before) error = %v", err)
			}
			writerB := before.ProviderUsage.Config.Clone()
			writerB.RefreshInterval = 10 * time.Minute
			applyB, err := svc.ApplySection(ctx, SectionUpdateRequest{
				Section:          SectionProviderUsage,
				ExpectedRevision: before.Revision,
				ProviderUsage:    &writerB,
			})
			if err != nil {
				t.Fatalf("ApplySection(writer B) error = %v", err)
			}
			if !interleaved || interleaveErr != nil {
				t.Fatalf("post-unlock interleave = (%t, %v), want (true, nil)", interleaved, interleaveErr)
			}

			afterC, err := svc.GetSection(ctx, SectionRequest{Section: SectionProviderUsage})
			if err != nil {
				t.Fatalf("GetSection(after C) error = %v", err)
			}
			if afterC.ProviderUsage.Config.RefreshInterval != 15*time.Minute {
				t.Fatalf(
					"RefreshInterval after C = %s, want 15m",
					afterC.ProviderUsage.Config.RefreshInterval,
				)
			}
			if applyB.Envelope == nil || applyB.Envelope.ProviderUsage == nil ||
				applyB.Envelope.ProviderUsage.Config.RefreshInterval != 10*time.Minute {
				t.Fatalf(
					"applyB.Envelope = %#v, want writer B state (RefreshInterval=10m)",
					applyB.Envelope,
				)
			}
			if applyB.Revision == "" ||
				applyB.Revision == before.Revision ||
				applyB.Revision == afterC.Revision ||
				applyB.Revision != applyB.Envelope.Revision {
				t.Fatalf(
					"applyB.Revision = %q, want writer B revision %q (distinct from before %q and writer C %q)",
					applyB.Revision,
					applyB.Envelope.Revision,
					before.Revision,
					afterC.Revision,
				)
			}

			// Re-submitting with writer B's revision must conflict against writer C instead of clobbering C.
			retryB := writerB.Clone()
			retryB.RefreshInterval = 20 * time.Minute
			_, err = svc.ApplySection(ctx, SectionUpdateRequest{
				Section:          SectionProviderUsage,
				ExpectedRevision: applyB.Revision,
				ProviderUsage:    &retryB,
			})
			stale, ok := errors.AsType[*StaleRevisionError](err)
			if !ok || stale.CurrentRevision != afterC.Revision {
				t.Fatalf("retry with B revision = %v, want *StaleRevisionError(%q)", err, afterC.Revision)
			}
		})

	t.Run(
		"Should serialize section revision check against concurrent overlay writes across processes",
		func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			homePaths := testHomePaths(t)
			svc := testSectionRevisionService(t, homePaths)
			if _, err := svc.ActiveConfig(ctx); err != nil {
				t.Fatalf("ActiveConfig() error = %v", err)
			}

			before, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
			if err != nil {
				t.Fatalf("GetSection(before) error = %v", err)
			}

			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConfigOverlayLockHelperProcess$")
			cmd.Env = append(os.Environ(), testOverlayLockHelperHomeEnv+"="+homePaths.HomeDir)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatalf("StdinPipe() error = %v", err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatalf("StdoutPipe() error = %v", err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatalf("Start(helper) error = %v", err)
			}
			t.Cleanup(func() {
				_ = stdin.Close()
				if cmd.ProcessState == nil && cmd.Process != nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			})

			reader := bufio.NewScanner(stdout)
			locked := false
			for reader.Scan() {
				if strings.TrimSpace(reader.Text()) == "OVERLAY_LOCKED" {
					locked = true
					break
				}
			}
			if !locked {
				t.Fatalf("helper exited before signaling OVERLAY_LOCKED (scan err=%v)", reader.Err())
			}

			// Proves cross-process OS flock blocks another process and reports actionable timeout guidance.
			timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 40*time.Millisecond)
			timeoutErr := compozyconfig.WithConfigOverlayLock(
				timeoutCtx,
				homePaths,
				func(*compozyconfig.OverlayWriteLock) error { return nil },
			)
			timeoutCancel()
			if !errors.Is(timeoutErr, context.DeadlineExceeded) ||
				!strings.Contains(timeoutErr.Error(), "another Compozy process is updating config") {
				t.Fatalf(
					"cross-process lock timeout err = %v, want DeadlineExceeded with operator guidance",
					timeoutErr,
				)
			}

			// Queue ApplySection behind the child process's held OS file lock.
			applyDone := make(chan error, 1)
			go func() {
				next := before.Automation.Config
				next.MaxConcurrentJobs = 3
				_, applyErr := svc.ApplySection(ctx, SectionUpdateRequest{
					Section:          SectionAutomation,
					ExpectedRevision: before.Revision,
					Automation:       &next,
				})
				applyDone <- applyErr
			}()

			svcImpl, ok := svc.(*service)
			if !ok {
				t.Fatalf("svc type = %T, want *service", svc)
			}
			for svcImpl.applyMu.TryLock() {
				svcImpl.applyMu.Unlock()
				select {
				case earlyErr := <-applyDone:
					t.Fatalf("ApplySection completed while child held cross-process lock: %v", earlyErr)
				case <-ctx.Done():
					t.Fatalf("timed out waiting for ApplySection to queue behind OS flock: %v", ctx.Err())
				default:
					runtime.Gosched()
				}
			}
			select {
			case earlyErr := <-applyDone:
				t.Fatalf("ApplySection completed while child held cross-process lock: %v", earlyErr)
			default:
			}

			if err := stdin.Close(); err != nil {
				t.Fatalf("close helper stdin error = %v", err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("helper process error = %v", err)
			}

			applyErr := <-applyDone
			if _, ok := errors.AsType[*StaleRevisionError](applyErr); !ok {
				t.Fatalf(
					"ApplySection() after concurrent process write error = %v, want *StaleRevisionError",
					applyErr,
				)
			}
			after, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
			if err != nil {
				t.Fatalf("GetSection(after) error = %v", err)
			}
			if after.Automation.Config.MaxConcurrentJobs != 8 {
				t.Fatalf(
					"MaxConcurrentJobs = %d, want 8 (concurrent process write preserved)",
					after.Automation.Config.MaxConcurrentJobs,
				)
			}
		})

	t.Run("Should allow writes without expected_revision during compatibility window", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		svc := testSectionRevisionService(t, homePaths)

		read, err := svc.GetSection(ctx, SectionRequest{Section: SectionObservability})
		if err != nil {
			t.Fatalf("GetSection(observability) error = %v", err)
		}
		next := read.Observability.Config
		next.RetentionDays = 21
		if _, err := svc.ApplySection(ctx, SectionUpdateRequest{
			Section:       SectionObservability,
			Observability: &next,
		}); err != nil {
			t.Fatalf("ApplySection(without expected_revision) error = %v", err)
		}

		cfg, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if cfg.Observability.RetentionDays != 21 {
			t.Fatalf("observability.retention_days = %d, want 21", cfg.Observability.RetentionDays)
		}
	})
}

// Invariant: ApplySection surfaces post-write section projection errors explicitly instead of
// returning a nil error with an empty revision or nil envelope, and invalidates workspace caches once.
func TestSectionRevisionProjectionFailureAndInvalidation(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should fail explicitly when post-write projection fails and invalidate workspace cache once",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			homePaths := testHomePaths(t)
			writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
			workspaceRoot := t.TempDir()
			resolver := &countingInvalidatingWorkspaceResolver{
				resolved: map[string]workspacepkg.ResolvedWorkspace{
					"ws-1": {ID: "ws-1", RootDir: workspaceRoot},
				},
			}
			projectionErr := errors.New("command catalog unavailable after commit")
			catalog := &failAfterInvalidationCatalog{
				recordingCmdPaletteCatalog: &recordingCmdPaletteCatalog{
					catalog: cmdpalette.Catalog{
						Commands: []cmdpalette.ResolvedCommand{
							{ID: "session.new", Source: cmdpalette.Source{Kind: cmdpalette.SourceKindCore}},
						},
					},
				},
				resolver: resolver,
				err:      projectionErr,
			}
			catalog.fail.Store(true)
			eventStore := &recordingEventSummaryStore{}
			svc := testSectionRevisionServiceWithDeps(t, homePaths, Dependencies{
				WorkspaceResolver: resolver,
				CmdPalette:        catalog,
				EventSummaries:    eventStore,
			})

			before, err := svc.GetSection(ctx, SectionRequest{
				Section:     SectionWindowManager,
				Scope:       ScopeWorkspace,
				WorkspaceID: "ws-1",
			})
			if err != nil {
				t.Fatalf("GetSection(before) error = %v", err)
			}
			shortcuts := map[string]windowmanager.ShortcutBinding{"session.new": {"alt+shift+KeyN"}}
			failed, err := svc.ApplySection(WithMutationSource(ctx, "http"), SectionUpdateRequest{
				Section:                SectionWindowManager,
				Scope:                  ScopeWorkspace,
				WorkspaceID:            "ws-1",
				ExpectedRevision:       before.Revision,
				WindowManagerShortcuts: &shortcuts,
			})
			if !errors.Is(err, projectionErr) {
				t.Fatalf("ApplySection(projection failure) error = %v, want %v", err, projectionErr)
			}
			if failed.Applied || failed.Revision != "" || failed.Envelope != nil {
				t.Fatalf("failed apply = %#v, want non-applied result without leaked revision", failed)
			}
			if got := resolver.invalidations.Load(); got != 1 {
				t.Fatalf("workspace invalidations after failed projection = %d, want 1", got)
			}
			summaries, err := eventStore.ListEventSummaries(
				ctx,
				store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
			)
			if err != nil {
				t.Fatalf("ListEventSummaries() error = %v", err)
			}
			if len(summaries) != 1 || summaries[0].Type != "settings.changed" {
				t.Fatalf("event summaries after committed projection error = %#v, want 1 settings.changed", summaries)
			}
			var content map[string]string
			if err := json.Unmarshal(summaries[0].ContentValue(), &content); err != nil {
				t.Fatalf("Unmarshal(summary content) error = %v", err)
			}
			if content["section"] != string(SectionWindowManager) ||
				content["operation"] != "patch" ||
				content["source"] != "http" ||
				content["workspace_id"] != "ws-1" {
				t.Fatalf(
					"summary content = %#v, want window-manager patch from http for ws-1",
					content,
				)
			}
			records, err := svc.ListApplyRecords(ctx, ApplyRecordFilter{})
			if err != nil {
				t.Fatalf("ListApplyRecords() error = %v", err)
			}
			if len(records) == 0 || records[0].WriteTarget != WriteTargetWorkspaceConfig ||
				records[0].Status == lifecycle.StatusFailed {
				t.Fatalf("apply records after committed write = %#v, want committed workspace target", records)
			}

			// Succeeding workspace write captures revision+envelope and invalidates cache exactly once.
			catalog.fail.Store(false)
			afterFirst, err := svc.GetSection(ctx, SectionRequest{
				Section:     SectionWindowManager,
				Scope:       ScopeWorkspace,
				WorkspaceID: "ws-1",
			})
			if err != nil {
				t.Fatalf("GetSection(afterFirst) error = %v", err)
			}
			nextShortcuts := map[string]windowmanager.ShortcutBinding{"session.new": {"alt+shift+KeyM"}}
			applied, err := svc.ApplySection(WithMutationSource(ctx, "http"), SectionUpdateRequest{
				Section:                SectionWindowManager,
				Scope:                  ScopeWorkspace,
				WorkspaceID:            "ws-1",
				ExpectedRevision:       afterFirst.Revision,
				WindowManagerShortcuts: &nextShortcuts,
			})
			if err != nil {
				t.Fatalf("ApplySection(success) error = %v", err)
			}
			if applied.Revision == "" || applied.Envelope == nil {
				t.Fatalf("applied = %#v, want captured revision and envelope", applied)
			}
			if got := resolver.invalidations.Load(); got != 2 {
				t.Fatalf("workspace invalidations across two writes = %d, want 2 (1 per write)", got)
			}
		},
	)

	t.Run(
		"Should succeed for apply-only Automation updates when runtime status is unavailable",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			homePaths := testHomePaths(t)
			writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
			healthySvc := testSectionRevisionService(t, homePaths)
			before, err := healthySvc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
			if err != nil {
				t.Fatalf("GetSection(before) error = %v", err)
			}

			runtimeErr := errors.New("automation scheduler unavailable")
			svc := testSectionRevisionServiceWithDeps(t, homePaths, Dependencies{
				AutomationRuntime: failingAutomationRuntimeProvider{err: runtimeErr},
			})

			desired := before.Automation.Config
			desired.MaxConcurrentJobs = 6
			applied, err := svc.ApplySection(WithMutationSource(ctx, "http"), SectionUpdateRequest{
				Section:          SectionAutomation,
				ExpectedRevision: before.Revision,
				Automation:       &desired,
			})
			if err != nil {
				t.Fatalf("ApplySection(automation with failing runtime) error = %v", err)
			}
			if applied.Revision == "" {
				t.Fatalf("applied = %#v, want non-empty committed revision", applied)
			}

			// Verify revision matches a healthy read of the same committed config.
			after, err := healthySvc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
			if err != nil {
				t.Fatalf("GetSection(after) error = %v", err)
			}
			if applied.Revision != after.Revision {
				t.Fatalf("applied.Revision = %q, want %q", applied.Revision, after.Revision)
			}
		},
	)
}

type failingAutomationRuntimeProvider struct {
	err error
}

func (f failingAutomationRuntimeProvider) AutomationRuntimeStatus(
	context.Context,
) (AutomationRuntimeStatus, error) {
	return AutomationRuntimeStatus{}, f.err
}

func TestAlwaysOnSettingsRevision(t *testing.T) {
	t.Parallel()
	t.Run("Should let a linked computer echo desktop values but reject changes atomically", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionGeneral, Scope: ScopeUser}
		read := func() SectionEnvelope {
			t.Helper()
			current, err := svc.GetSection(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			return current
		}
		before := read()
		echo := before.General.Settings
		echo.ProviderFallbackOnLimit = new(false)
		saved, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: req, General: &echo, ExpectedRevision: before.Revision,
		})
		if err != nil || !saved.Applied || saved.Revision == before.Revision {
			t.Fatalf("unchanged desktop settings prevented a linked save: %+v, %v", saved, err)
		}
		current := read()
		if *current.General.Settings.ProviderFallbackOnLimit || current.Revision != saved.Revision {
			t.Fatal("The linked computer did not save the fallback setting.")
		}
		for _, change := range []func(*GeneralSettings){
			func(v *GeneralSettings) { v.NativeAppsEnabled = new(true) },
			func(v *GeneralSettings) { v.NativeAppsOperatorQuiet = new(7 * time.Second) },
			func(v *GeneralSettings) { v.NativeAppsActionTimeout = new(20 * time.Second) },
		} {
			update := current.General.Settings
			change(&update)
			update.ProviderFallbackOnLimit = new(true)
			_, err := svc.ApplySection(ctx, SectionUpdateRequest{
				SectionRequest: req, General: &update, ExpectedRevision: current.Revision,
			})
			if !errors.Is(err, ErrNativeAppsForbidden) || read().Revision != current.Revision {
				t.Fatalf("linked save changed the section or returned the wrong error: %v", err)
			}
		}
		local := current.General.Settings
		local.NativeAppsOperatorQuiet = new(7 * time.Second)
		result, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: req, General: &local, ExpectedRevision: current.Revision, CanChangeNativeApps: true,
		})
		if err != nil || !result.Applied || *read().General.Settings.NativeAppsOperatorQuiet != 7*time.Second {
			t.Fatalf("local change = %+v, error = %v", result, err)
		}
		stale := SectionUpdateRequest{SectionRequest: req, General: &echo, ExpectedRevision: current.Revision}
		if _, err := svc.ApplySection(ctx, stale); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale revision returned %v", err)
		}
		stale.ExpectedRevision = ""
		if _, err := svc.ApplySection(ctx, stale); !errors.Is(err, ErrNativeAppsForbidden) ||
			read().Revision != result.Revision {
			t.Fatalf("legacy save after a local change returned %v", err)
		}
	})
	t.Run("Should apply fallback and desktop times live and preserve omitted fields", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionGeneral, Scope: ScopeUser}
		before, err := svc.GetSection(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		update := before.General.Settings
		update.ProviderFallbackOnLimit = new(false)
		update.ProviderFallbackMinWait = new(24 * time.Hour)
		update.NativeAppsOperatorQuiet = new(time.Second)
		update.NativeAppsActionTimeout = new(2 * time.Minute)
		result, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: req, General: &update, CanChangeNativeApps: true, ExpectedRevision: before.Revision,
		})
		if err != nil || !result.Applied || result.RestartRequired || result.Revision == before.Revision {
			t.Fatalf("general apply = %+v, error = %v", result, err)
		}
		update.ProviderFallbackOnLimit = nil
		update.ProviderFallbackMinWait = nil
		update.NativeAppsOperatorQuiet = nil
		update.NativeAppsActionTimeout = new(5 * time.Second)
		if _, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: req, General: &update, CanChangeNativeApps: true, ExpectedRevision: result.Revision,
		}); err != nil {
			t.Fatal(err)
		}
		active, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fallback, apps := active.Session.ProviderFallback, active.NativeApps
		if fallback.OnLimit || fallback.MinWait != 24*time.Hour || apps.OperatorQuiet != time.Second ||
			apps.ActionTimeout != 5*time.Second {
			t.Fatalf("active fallback = %+v, desktop = %+v", fallback, apps)
		}
	})
	t.Run("Should defer only the precheck concurrency change until restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAutomation, Scope: ScopeUser}
		before, err := svc.GetSection(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		update := before.Automation.Config
		update.PrechecksEnabled = new(false)
		update.PrechecksTimeout = new("5m")
		update.PrechecksMinInterval = new("10s")
		update.PrechecksFailureThreshold = new(20)
		update.PrechecksMaxConcurrent = new(32)
		result, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: req, Automation: &update, ExpectedRevision: before.Revision,
		})
		if err != nil || !result.Applied || !result.RestartRequired ||
			result.NextAction != lifecycle.NextActionRestartDaemon {
			t.Fatalf("mixed precheck apply = %+v, error = %v", result, err)
		}
		saved, err := svc.GetSection(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Revision == before.Revision || saved.Revision != result.Revision ||
			saved.Automation.Config.PrechecksMaxConcurrent == nil || *saved.Automation.Config.PrechecksMaxConcurrent != 32 {
			t.Fatalf("saved prechecks = %+v", saved.Automation.Config)
		}
		update.PrechecksMaxConcurrent = nil
		update.PrechecksEnabled = nil
		update.PrechecksMinInterval = nil
		update.PrechecksFailureThreshold = nil
		update.PrechecksTimeout = new("1s")
		next, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: req, Automation: &update, ExpectedRevision: saved.Revision,
		})
		if err != nil || !next.Applied || next.RestartRequired {
			t.Fatalf("live precheck apply = %+v, error = %v", next, err)
		}
		active, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := compozyconfig.AutomationPrechecks{
			Enabled: false, Timeout: "1s", MinInterval: "10s", FailureThreshold: 20,
			MaxConcurrent: *before.Automation.Config.PrechecksMaxConcurrent,
		}
		if active.Automation.Prechecks != want {
			t.Fatalf("active prechecks = %+v, want %+v", active.Automation.Prechecks, want)
		}
		if pending, err := svc.HasPendingConfigRestart(ctx); err != nil || !pending {
			t.Fatalf("pending restart = %t, error = %v", pending, err)
		}
	})
	t.Run("Should reject out-of-range controls without changing either section", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		svc := testSectionRevisionService(t, testHomePaths(t))
		for _, section := range []SectionName{SectionGeneral, SectionAutomation} {
			req := SectionRequest{Section: section, Scope: ScopeUser}
			before, err := svc.GetSection(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if section == SectionGeneral {
				for i, change := range []func(*GeneralSettings){
					func(v *GeneralSettings) { v.ProviderFallbackMinWait = new(59 * time.Second) },
					func(v *GeneralSettings) { v.NativeAppsOperatorQuiet = new(61 * time.Second) },
					func(v *GeneralSettings) { v.NativeAppsActionTimeout = new(4 * time.Second) },
				} {
					value := before.General.Settings
					change(&value)
					bad := SectionUpdateRequest{SectionRequest: req, General: &value, CanChangeNativeApps: true}
					if _, err := svc.UpdateSection(ctx, bad); !errors.Is(err, ErrValidation) {
						t.Fatalf("general case %d returned %v", i, err)
					}
				}
			} else {
				for i, change := range []func(*AutomationSettings){
					func(v *AutomationSettings) { v.PrechecksTimeout = new("301s") },
					func(v *AutomationSettings) { v.PrechecksMaxConcurrent = new(0) },
					func(v *AutomationSettings) { v.PrechecksMinInterval = new("9s") },
					func(v *AutomationSettings) { v.PrechecksFailureThreshold = new(21) },
				} {
					value := before.Automation.Config
					change(&value)
					bad := SectionUpdateRequest{SectionRequest: req, Automation: &value}
					if _, err := svc.UpdateSection(ctx, bad); !errors.Is(err, ErrValidation) {
						t.Fatalf("automation case %d returned %v", i, err)
					}
				}
			}
			after, err := svc.GetSection(ctx, req)
			if err != nil || after.Revision != before.Revision {
				t.Fatalf("%s revision changed after invalid writes, error = %v", section, err)
			}
		}
	})
	t.Run("Should apply move limits live and reject a mixed invalid patch", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		before, err := svc.GetSection(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		apply := func(revision string, move compozyconfig.AlwaysOnMoveOverlay) (ApplyResult, error) {
			return svc.ApplySection(ctx, SectionUpdateRequest{
				SectionRequest: req, ExpectedRevision: revision,
				AlwaysOn: &AlwaysOnPatch{Config: compozyconfig.AlwaysOnOverlay{Move: move}},
			})
		}
		result, err := apply(before.Revision, compozyconfig.AlwaysOnMoveOverlay{
			MaxPayloadBytes: new(int64(32 << 20)), PhaseTimeout: new(2 * time.Minute),
		})
		if err != nil || !result.Applied || result.RestartRequired || result.Revision == before.Revision {
			t.Fatalf("move apply: %+v %v", result, err)
		}
		active, err := svc.ActiveConfig(ctx)
		want := compozyconfig.AlwaysOnMoveConfig{MaxPayloadBytes: 32 << 20, PhaseTimeout: 2 * time.Minute}
		if err != nil || active.Agents.AlwaysOn.Move != want {
			t.Fatalf("active move limits: %+v %v", active.Agents.AlwaysOn.Move, err)
		}
		_, err = apply(result.Revision, compozyconfig.AlwaysOnMoveOverlay{
			MaxPayloadBytes: new(int64(64 << 20)), PhaseTimeout: new(16 * time.Minute),
		})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("invalid move limits: %v", err)
		}
		after, err := svc.GetSection(ctx, req)
		if err != nil || after.Revision != result.Revision || after.AlwaysOn.Config.Move != want {
			t.Fatalf("stored move limits: %+v %v", after.AlwaysOn, err)
		}
	})
	t.Run("Should apply both Swarm settings to the active configuration", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		before, err := svc.GetSection(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		patch := compozyconfig.AlwaysOnSwarmOverlay{Enabled: new(false), MaxLiveMembers: new(7)}
		result, err := svc.ApplySection(
			t.Context(),
			SectionUpdateRequest{SectionRequest: req, ExpectedRevision: before.Revision,
				AlwaysOn: &AlwaysOnPatch{Config: compozyconfig.AlwaysOnOverlay{Swarm: patch}}},
		)
		if err != nil || !result.Applied || result.RestartRequired {
			t.Fatalf("live change: %+v %v", result, err)
		}
		active, err := svc.ActiveConfig(t.Context())
		if err != nil || active.Agents.AlwaysOn.Swarm.Enabled || active.Agents.AlwaysOn.Swarm.MaxLiveMembers != 7 {
			t.Fatalf("active team: %+v %v", active.Agents.AlwaysOn.Swarm, err)
		}
	})
	t.Run("Should apply inspection live while a port change waits for restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		svc := testSectionRevisionService(t, homePaths)
		initial, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, homePaths.ConfigFile, strings.Replace(baseSettingsConfig(), "port = 9001", "port = 9002", 1))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		before, err := svc.GetSection(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		result, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest:   req,
			ExpectedRevision: before.Revision,
			AlwaysOn: &AlwaysOnPatch{
				Inspection: []compozyconfig.InspectionPattern{{Argv: []string{"git", "status", "*"}}},
			},
		})
		if err != nil || !result.Applied || result.RestartRequired || result.NextAction != lifecycle.NextActionNone ||
			result.Record.Lifecycle != lifecycle.Live || result.Record.DesiredHash == result.Record.ActiveHash {
			t.Fatalf("live inspection with pending port change: %+v %v", result, err)
		}
		active, err := svc.ActiveConfig(ctx)
		if err != nil || active.HTTP.Port != initial.HTTP.Port || len(active.Tools.Terminal.Inspection) != 1 {
			t.Fatalf("active port %d, inspection %+v: %v", active.HTTP.Port, active.Tools.Terminal.Inspection, err)
		}
		if pending, err := svc.HasPendingConfigRestart(ctx); err != nil || !pending {
			t.Fatalf("pending port change: %v %v", pending, err)
		}
	})
	t.Run("Should validate reminders and apply the new schedule live", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		for _, tc := range []struct {
			delays []string
			quiet  string
			valid  bool
		}{
			{[]string{"2h", "1h"}, "", false}, {[]string{"1h"}, "25:00-06:00", false},
			{[]string{"20m"}, "20:00-07:00", true}, {[]string{}, "", true},
		} {
			before, err := svc.GetSection(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			result, err := svc.ApplySection(
				t.Context(),
				SectionUpdateRequest{
					SectionRequest:   req,
					ExpectedRevision: before.Revision,
					AlwaysOn:         &AlwaysOnPatch{ReminderDelays: &tc.delays, QuietHours: &tc.quiet},
				},
			)
			if !tc.valid {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("invalid schedule: %v", err)
				}
				continue
			}
			if err != nil || !result.Applied || result.RestartRequired {
				t.Fatalf("apply reminders: %+v %v", result, err)
			}
			active, err := svc.ActiveConfig(t.Context())
			if err != nil || !slices.Equal(active.Remote.Push.ReminderDelays, tc.delays) ||
				active.Remote.Push.QuietHours != tc.quiet {
				t.Fatalf("active schedule: %+v %v", active.Remote.Push, err)
			}
		}
	})
	t.Run("Should set and remove monthly limits live without changing the approval timeout", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		for _, tc := range []struct {
			tokens int64
			usd    float64
			valid  bool
		}{{-1, 1, false}, {100, -1, false}, {20000, 14.25, true}, {0, 0, true}} {
			section, err := svc.GetSection(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := svc.ApplySection(
				t.Context(),
				SectionUpdateRequest{SectionRequest: req, ExpectedRevision: section.Revision, AlwaysOn: &AlwaysOnPatch{
					Config: compozyconfig.AlwaysOnOverlay{MonthlyTokenLimit: &tc.tokens, MonthlyUSDLimit: &tc.usd},
				}},
			)
			if !tc.valid {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("invalid monthly limits %+v: %v", tc, err)
				}
				continue
			}
			if err != nil || !saved.Applied || saved.RestartRequired {
				t.Fatalf("apply %+v: %+v %v", tc, saved, err)
			}
			active, err := svc.ActiveConfig(t.Context())
			value := active.Agents.AlwaysOn
			if err != nil || value.MonthlyTokenLimit != tc.tokens || value.MonthlyUSDLimit != tc.usd ||
				value.HoldTimeout != 72*time.Hour {
				t.Fatalf("active %+v: %v", value, err)
			}
		}
	})

	t.Run("Should disable routine suggestions without a restart", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		first, err := svc.GetSection(t.Context(), req)
		if err != nil || first.AlwaysOn == nil || !first.AlwaysOn.Config.RoutineSuggestions {
			t.Fatalf("initial routines: %+v, %v", first.AlwaysOn, err)
		}
		disabled := false
		saved, err := svc.ApplySection(
			t.Context(),
			SectionUpdateRequest{SectionRequest: req, ExpectedRevision: first.Revision, AlwaysOn: &AlwaysOnPatch{
				Config: compozyconfig.AlwaysOnOverlay{RoutineSuggestions: &disabled},
			}},
		)
		if err != nil || !saved.Applied || saved.RestartRequired {
			t.Fatalf("save routines: %+v, %v", saved, err)
		}
		active, err := svc.ActiveConfig(t.Context())
		if err != nil || active.Agents.AlwaysOn.RoutineSuggestions ||
			active.Agents.AlwaysOn.HoldTimeout != 72*time.Hour {
			t.Fatalf("live settings: %+v, %v", active, err)
		}
	})
	t.Run("Should change only the expiry of new holds without a restart", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		first, err := svc.GetSection(t.Context(), req)
		if err != nil || first.AlwaysOn == nil || first.AlwaysOn.Config.HoldTimeout != 72*time.Hour {
			t.Fatalf("initial hold: %+v, %v", first.AlwaysOn, err)
		}
		for _, duration := range []time.Duration{0, -time.Second, 90 * time.Minute} {
			saved, err := svc.ApplySection(
				t.Context(),
				SectionUpdateRequest{SectionRequest: req, ExpectedRevision: first.Revision, AlwaysOn: &AlwaysOnPatch{
					Config: compozyconfig.AlwaysOnOverlay{HoldTimeout: &duration},
				}},
			)
			if duration <= 0 {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("invalid hold %s returned %v", duration, err)
				}
				continue
			}
			if err != nil || !saved.Applied || saved.RestartRequired {
				t.Fatalf("hold %s: %+v, %v", duration, saved, err)
			}
			active, err := svc.ActiveConfig(t.Context())
			if err != nil || active.Agents.AlwaysOn.HoldTimeout != duration ||
				active.Agents.AlwaysOn.ApprovalTimeout != 12*time.Hour {
				t.Fatalf("active settings = %+v, %v", active.Agents.AlwaysOn, err)
			}
		}
	})
	t.Run("Should apply the daily notice limit live and preserve zero", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		first, err := svc.GetSection(t.Context(), req)
		if err != nil || first.AlwaysOn == nil || first.AlwaysOn.Config.NoticesPerDay != 6 {
			t.Fatalf("notice default: %+v, %v", first.AlwaysOn, err)
		}
		revision := first.Revision
		for _, limit := range []int{-1, 51, 1, 50, 0} {
			patch := SectionUpdateRequest{SectionRequest: req, ExpectedRevision: revision, AlwaysOn: &AlwaysOnPatch{
				Config: compozyconfig.AlwaysOnOverlay{NoticesPerDay: &limit},
			}}
			saved, err := svc.ApplySection(t.Context(), patch)
			if limit < 0 || limit > 50 {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("limit %d returned %v", limit, err)
				}
				continue
			}
			if err != nil || saved.RestartRequired || !saved.Applied {
				t.Fatalf("limit %d: %+v, %v", limit, saved, err)
			}
			revision = saved.Revision
			active, err := svc.ActiveConfig(t.Context())
			if err != nil || active.Agents.AlwaysOn.NoticesPerDay != limit {
				t.Fatalf("live limit %d: %v", limit, err)
			}
		}
	})
	t.Run("Should apply the repeat limit live and preserve zero", func(t *testing.T) {
		t.Parallel()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		first, err := svc.GetSection(t.Context(), req)
		if err != nil || first.AlwaysOn == nil || first.AlwaysOn.Config.RepeatLimit != 4 {
			t.Fatalf("repeat default: %+v, %v", first.AlwaysOn, err)
		}
		revision := first.Revision
		for _, limit := range []int{-1, 1, 21, 2, 20, 0} {
			patch := SectionUpdateRequest{SectionRequest: req, ExpectedRevision: revision, AlwaysOn: &AlwaysOnPatch{
				Config: compozyconfig.AlwaysOnOverlay{RepeatLimit: &limit},
			}}
			saved, err := svc.ApplySection(t.Context(), patch)
			if limit < 0 || limit == 1 || limit > 20 {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("limit %d returned %v", limit, err)
				}
				continue
			}
			if err != nil || saved.RestartRequired || !saved.Applied {
				t.Fatalf("limit %d: %+v, %v", limit, saved, err)
			}
			revision = saved.Revision
			active, err := svc.ActiveConfig(t.Context())
			if err != nil || active.Agents.AlwaysOn.RepeatLimit != limit {
				t.Fatalf("live limit %d: %v", limit, err)
			}
		}
	})
	t.Run("Should validate inspection rules and preserve unrelated fields across partial edits", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		svc := testSectionRevisionService(t, testHomePaths(t))
		req := SectionRequest{Section: SectionAlwaysOn, Scope: ScopeUser}
		initial, err := svc.GetSection(ctx, req)
		if err != nil || initial.Revision == "" || initial.AlwaysOn == nil {
			t.Fatalf("initial section %+v: %v", initial, err)
		}
		patch := SectionUpdateRequest{SectionRequest: req, ExpectedRevision: initial.Revision, AlwaysOn: &AlwaysOnPatch{
			Inspection: []compozyconfig.InspectionPattern{{Argv: []string{"git", "status", "*"}}},
		}}
		saved, err := svc.ApplySection(ctx, patch)
		if err != nil || !saved.Applied || saved.RestartRequired || saved.Revision == initial.Revision {
			t.Fatalf("save %+v: %v", saved, err)
		}
		live, err := svc.ActiveConfig(ctx)
		if err != nil || len(live.Tools.Terminal.Inspection) != 1 ||
			strings.Join(live.Tools.Terminal.Inspection[0].Argv, " ") != "git status *" {
			t.Fatalf("active inspection %+v: %v", live.Tools.Terminal, err)
		}
		live.Tools.Terminal.Inspection[0].Argv[0] = "changed"
		snapshot, err := svc.ActiveConfig(ctx)
		if err != nil || snapshot.Tools.Terminal.Inspection[0].Argv[0] != "git" {
			t.Fatalf("mutable inspection snapshot %+v: %v", snapshot.Tools.Terminal, err)
		}
		patch.AlwaysOn.Inspection = []compozyconfig.InspectionPattern{}
		if _, err := svc.ApplySection(ctx, patch); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale write: %v", err)
		}
		patch.ExpectedRevision = saved.Revision
		patch.AlwaysOn.Inspection = []compozyconfig.InspectionPattern{{Argv: []string{"*"}}}
		if _, err := svc.ApplySection(ctx, patch); !errors.Is(err, ErrValidation) {
			t.Fatalf("invalid pattern: %v", err)
		}
		patch.AlwaysOn = &AlwaysOnPatch{
			Config: compozyconfig.AlwaysOnOverlay{
				RotationThreshold:     new(0.66),
				CheckInAuditRetention: new(48 * time.Hour),
			},
		}
		updated, err := svc.ApplySection(ctx, patch)
		if err != nil || !updated.Applied || updated.RestartRequired {
			t.Fatalf("partial edit %+v: %v", updated, err)
		}
		after, err := svc.GetSection(ctx, req)
		if err != nil || after.Revision != updated.Revision || after.AlwaysOn.Config.RotationThreshold != 0.66 ||
			after.AlwaysOn.Config.CheckInAuditRetention != 48*time.Hour || len(after.AlwaysOn.Terminal.Inspection) != 1 ||
			after.AlwaysOn.Config.MaxProposals != initial.AlwaysOn.Config.MaxProposals {
			t.Fatalf("saved settings %+v: %v", after.AlwaysOn, err)
		}
		patch.ExpectedRevision = updated.Revision
		patch.AlwaysOn = &AlwaysOnPatch{
			Inspection: []compozyconfig.InspectionPattern{},
			Config:     compozyconfig.AlwaysOnOverlay{AutoAcceptPerDay: new(0)},
		}
		cleared, err := svc.ApplySection(ctx, patch)
		if err != nil || !cleared.RestartRequired {
			t.Fatalf("mixed lifecycle %+v: %v", cleared, err)
		}
		live, err = svc.ActiveConfig(ctx)
		if err != nil || len(live.Tools.Terminal.Inspection) != 0 ||
			live.Agents.AlwaysOn.AutoAcceptPerDay != initial.AlwaysOn.Config.AutoAcceptPerDay {
			t.Fatalf("mixed active settings %+v: %v", live.Agents.AlwaysOn, err)
		}
		stored, err := svc.GetSection(ctx, req)
		if err != nil || stored.AlwaysOn.Config.AutoAcceptPerDay != 0 || len(stored.AlwaysOn.Terminal.Inspection) != 0 {
			t.Fatalf("stored settings %+v: %v", stored.AlwaysOn, err)
		}
	})
}
