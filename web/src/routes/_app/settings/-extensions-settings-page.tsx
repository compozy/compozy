import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useSettingsExtensionsPage } from "@/systems/settings/hooks/use-settings-extensions-page";
import {
  SettingsPageFrame,
  SettingsPageState,
  SettingsSaveBar,
  useSettingsSaveBarState,
  useSettingsTopbar,
} from "@/systems/settings";

import { PolicySection } from "./-extensions-policy-section";
import { ExtensionPalettePanels } from "./-extension-palette-panel";

export function ExtensionsSettingsPage() {
  const locale = useLocale();

  const page = useSettingsExtensionsPage();
  useSettingsTopbar();
  const saveBarState = useSettingsSaveBarState({
    isDirty: page.isPolicyDirty,
    isSaving: page.isSavingPolicy,
    isConflict: page.isPolicyConflict,
    error: page.savePolicyError,
    warnings: page.policyWarnings,
  });

  if (page.isLoading) return <SettingsPageState slug="extensions" state="loading" />;
  if (page.error || !page.envelope || !page.draft)
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="extensions"
        state="error"
      />
    );
  const enabledSources: string[] = [];
  if (page.draft.sources.github.enabled) enabledSources.push("github");
  if (page.draft.sources.git.enabled) enabledSources.push("git");
  return (
    <SettingsPageFrame
      meta={[
        {
          key: "sources",
          content: (
            <span>
              {m.web_routes_sources({}, { locale })}{" "}
              <span className="font-medium text-muted-foreground">
                {enabledSources.length
                  ? enabledSources.join(", ")
                  : m.web_routes_no_sources({}, { locale })}
              </span>
            </span>
          ),
        },
        {
          key: "unverified",
          content: page.draft.trust.allow_unverified
            ? m.web_routes_unverified_allowed({}, { locale })
            : m.web_routes_unverified_blocked({}, { locale }),
        },
      ]}
      restart={page.restart}
      saveBar={
        <SettingsSaveBar
          onReapply={page.handleReapplyPolicy}
          onReload={page.handleReloadPolicy}
          onReset={page.handleResetPolicy}
          onSave={page.handleSavePolicy}
          slug="extensions"
          state={saveBarState}
        />
      }
      slug="extensions"
    >
      <ExtensionPalettePanels extensions={page.envelope.installed ?? []} />
      <PolicySection
        canMutate={page.canMutatePolicy}
        draft={page.draft}
        setDraft={value =>
          page.updatePolicyDraft(current => (typeof value === "function" ? value(current) : value))
        }
      />
    </SettingsPageFrame>
  );
}
