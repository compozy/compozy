package settings

import (
	"context"
	"slices"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

func TestGeneralSettingsVoice(t *testing.T) {
	t.Parallel()

	t.Run("Should persist dictation as a restart-required change and clear it back off", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		db, err := openSettingsTestGlobalDB(ctx, t, homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		service := testService(t, homePaths, Dependencies{ApplyRecords: NewConfigApplyRecordRepository(db.DB(), nil)})
		cfg, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatal(err)
		}
		general := generalSettingsFromConfig(&cfg)
		voice := compozyconfig.DefaultSessionVoiceConfig()
		voice.Endpoint = "http://127.0.0.1:8178/v1/audio/transcriptions"
		voice.Language = "pt"
		general.Voice = &voice
		want := []string{"session.voice.endpoint", "session.voice.language"}
		if changed := diffGeneralSettings(&cfg, general); !slices.Equal(changed, want) {
			t.Fatalf("diffGeneralSettings() = %v, want %v", changed, want)
		}
		result, err := service.ApplySection(WithMutationSource(ctx, "http"), SectionUpdateRequest{
			Section: SectionGeneral, General: &general,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !result.RestartRequired || result.Record.Lifecycle != lifecycle.RestartRequired {
			t.Fatalf("voice apply = %#v, want a restart-required change", result)
		}
		updated, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Session.Voice != voice {
			t.Fatalf("persisted session.voice = %#v, want %#v", updated.Session.Voice, voice)
		}

		// Omitting the block keeps the persisted values.
		general.Voice = nil
		if _, err := service.UpdateSection(
			ctx,
			SectionUpdateRequest{Section: SectionGeneral, General: &general},
		); err != nil {
			t.Fatal(err)
		}
		replayed, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatal(err)
		}
		if replayed.Session.Voice != voice {
			t.Fatalf("omitted voice block changed session.voice: %#v", replayed.Session.Voice)
		}

		// Clearing endpoint and language turns dictation off and returns to auto-detect.
		cleared := compozyconfig.DefaultSessionVoiceConfig()
		general.Voice = &cleared
		if _, err := service.UpdateSection(
			ctx,
			SectionUpdateRequest{Section: SectionGeneral, General: &general},
		); err != nil {
			t.Fatal(err)
		}
		off, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatal(err)
		}
		if off.Session.Voice.Enabled() || off.Session.Voice.Language != "" {
			t.Fatalf("cleared session.voice = %#v, want dictation off and auto-detect", off.Session.Voice)
		}
	})
}
