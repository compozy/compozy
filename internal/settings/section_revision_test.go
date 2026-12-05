package settings

import (
	"errors"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// Invariant: section revisions detect concurrent and cross-section inherited-state changes
// before any disk write occurs, while omitting expected_revision stays accepted for compatibility.
func TestSectionRevisionStaleWriteProtection(t *testing.T) {
	t.Parallel()

	t.Run("Should reject stale writes with StaleRevisionError without modifying config", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		svc := testService(t, homePaths, Dependencies{})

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
			SectionRequest:   SectionRequest{Section: SectionAutomation},
			ExpectedRevision: firstRead.Revision,
			Automation:       &writerA,
		})
		if err != nil {
			t.Fatalf("ApplySection(writer A) error = %v", err)
		}
		if applyA.Revision == "" || applyA.Revision == firstRead.Revision {
			t.Fatalf("writer A revision = %q, want updated revision distinct from %q", applyA.Revision, firstRead.Revision)
		}

		// Writer B attempts to save with the stale revision.
		writerB := firstRead.Automation.Config
		writerB.MaxConcurrentJobs = 2
		_, err = svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest:   SectionRequest{Section: SectionAutomation},
			ExpectedRevision: firstRead.Revision,
			Automation:       &writerB,
		})
		var stale *StaleRevisionError
		if !errors.As(err, &stale) {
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
		svc := testService(t, homePaths, Dependencies{})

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
			SectionRequest:   SectionRequest{Section: SectionGeneral},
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
			SectionRequest:   SectionRequest{Section: SectionAutomation},
			ExpectedRevision: automationBefore.Revision,
			Automation:       &staleAutomation,
		})
		var stale *StaleRevisionError
		if !errors.As(err, &stale) {
			t.Fatalf("ApplySection(stale automation) error = %v, want *StaleRevisionError", err)
		}

		automationAfter, err := svc.GetSection(ctx, SectionRequest{Section: SectionAutomation})
		if err != nil {
			t.Fatalf("GetSection(automation after) error = %v", err)
		}
		if !automationAfter.Automation.Config.TimezoneInherited ||
			automationAfter.Automation.Config.Timezone != "America/Sao_Paulo" {
			t.Fatalf("automation timezone = (%q, inherited=%v), want (America/Sao_Paulo, true)",
				automationAfter.Automation.Config.Timezone,
				automationAfter.Automation.Config.TimezoneInherited,
			)
		}
	})

	t.Run("Should allow writes without expected_revision during compatibility window", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		svc := testService(t, homePaths, Dependencies{})

		read, err := svc.GetSection(ctx, SectionRequest{Section: SectionObservability})
		if err != nil {
			t.Fatalf("GetSection(observability) error = %v", err)
		}
		next := read.Observability.Config
		next.LogLevel = "debug"
		if _, err := svc.ApplySection(ctx, SectionUpdateRequest{
			SectionRequest: SectionRequest{Section: SectionObservability},
			Observability:  &next,
		}); err != nil {
			t.Fatalf("ApplySection(without expected_revision) error = %v", err)
		}

		cfg, _, err := compozyconfig.LoadResolvedWithOptions(compozyconfig.LoadOptions{
			HomePaths: homePaths,
		})
		if err != nil {
			t.Fatalf("LoadResolvedWithOptions() error = %v", err)
		}
		if cfg.Observability.LogLevel != "debug" {
			t.Fatalf("observability.log_level = %q, want debug", cfg.Observability.LogLevel)
		}
	})
}
