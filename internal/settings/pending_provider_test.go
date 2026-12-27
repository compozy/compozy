package settings

import (
	"context"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// TestPendingProviderDoesNotBreakUnrelatedSave covers a provider change that waits for a
// restart while another section is saved.
//
// Invariant: a pending provider change stays pending and the unrelated save still succeeds;
// the invalid combination is kept pending with a warning, never rejected after the file
// already carries it.
// Owner: Settings config-apply service; canonical suite: config_apply_service_test.go.
func TestPendingProviderDoesNotBreakUnrelatedSave(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a pending provider change while an unrelated section saves", func(t *testing.T) {
		t.Parallel()

		ctx := WithMutationSource(t.Context(), "cli")
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		db, err := openSettingsTestGlobalDB(ctx, t, homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		service := testService(t, homePaths, Dependencies{
			ApplyRecords: NewConfigApplyRecordRepository(db.DB(), nil),
		})

		// The custom provider becomes the default and the previous default is disabled.
		// The combination only validates once the restart applies it, so it stays pending.
		if _, err := service.ApplyCollectionItem(ctx, CollectionItemPutRequest{
			Collection: CollectionProviders,
			Name:       "custom",
			Provider: &ProviderSettings{
				Command: "custom-agent",
			},
		}); err != nil {
			t.Fatalf("ApplyCollectionItem(provider custom) error = %v", err)
		}
		if _, err := service.UpdateSection(ctx, SectionUpdateRequest{
			Section: SectionPersona,
			Persona: &compozyconfig.DefaultsConfig{Agent: "writer", Provider: "custom"},
		}); err != nil {
			t.Fatalf("UpdateSection(defaults.provider) error = %v", err)
		}
		// The disable lands in the file while the default change still waits for the
		// restart: the file carries a combination that only validates after it.
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig()+`

[providers.custom]
command = "custom-agent"

[providers.codex]
enabled = false
`)

		desired := AttentionSettings{Toasts: false, Sound: false, System: true}
		result, err := service.UpdateSection(ctx, SectionUpdateRequest{
			Section:                        SectionAttention,
			Attention:                      &desired,
			ReplaceAttentionWorkspaceMutes: true,
		})
		if err != nil {
			t.Fatalf("UpdateSection(attention) error = %v", err)
		}
		if !result.Applied {
			t.Fatalf("attention result = %#v, want the unrelated save applied", result)
		}
		// The pending combination is still on disk: the file keeps it until the restart
		// that applies the defaults.provider change.
		loaded, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithPendingProviderDefault())
		if err != nil {
			t.Fatalf("LoadForHome(updated attention) error = %v", err)
		}
		if loaded.Attention != (compozyconfig.AttentionConfig{Toasts: false, Sound: false, System: true}) {
			t.Fatalf("loaded Attention = %#v, want the saved attention", loaded.Attention)
		}
	})
}
