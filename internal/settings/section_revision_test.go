package settings

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const testOverlayLockHelperHomeEnv = "COMPOZY_TEST_OVERLAY_LOCK_HOME"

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
			if applyB.Revision == "" || applyB.Revision == afterC.Revision {
				t.Fatalf(
					"applyB.Revision = %q leaked concurrent writer C revision %q",
					applyB.Revision,
					afterC.Revision,
				)
			}
			if applyB.Envelope == nil || applyB.Envelope.ProviderUsage == nil ||
				applyB.Envelope.ProviderUsage.Config.RefreshInterval != 10*time.Minute {
				t.Fatalf(
					"applyB.Envelope = %#v, want writer B state (RefreshInterval=10m)",
					applyB.Envelope,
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
				runtime.Gosched()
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
