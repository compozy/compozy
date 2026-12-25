import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Alert, AlertDescription, Button, ConfirmDialog, Switch } from "@compozy/ui";

import {
  SettingsGroup,
  SettingsPageFrame,
  SettingsPageState,
  SettingRow,
  useSettingsPalettePage,
  useSettingsTopbar,
} from "@/systems/settings";

export function PaletteSettingsPage() {
  const locale = useLocale();

  const page = useSettingsPalettePage();
  const [resetOpen, setResetOpen] = useState(false);
  useSettingsTopbar();

  if (page.isLoading) {
    return <SettingsPageState slug="palette" state="loading" />;
  }

  if (page.error || page.section === null) {
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="palette"
        state="error"
      />
    );
  }

  return (
    <SettingsPageFrame restart={page.restart} slug="palette">
      {page.saveError || page.resetError ? (
        <Alert data-testid="settings-palette-save-error" role="alert" variant="destructive">
          <AlertDescription>{page.saveError ?? page.resetError}</AlertDescription>
        </Alert>
      ) : null}

      <SettingsGroup title={m.web_routes_palette({}, { locale })}>
        <SettingRow
          control={
            <Switch
              aria-label={m.web_routes_agent_fallback({}, { locale })}
              checked={page.section.fallback_agent_enabled}
              data-testid="settings-palette-fallback-agent"
              disabled={page.isSaving}
              onCheckedChange={checked => page.setFallbackAgentEnabled(checked)}
            />
          }
          label={m.web_routes_agent_fallback({}, { locale })}
        />
        <SettingRow
          control={
            <Switch
              aria-label={m.web_routes_palette_personalization({}, { locale })}
              checked={page.section.personalization}
              data-testid="settings-palette-personalization"
              disabled={page.isSaving}
              onCheckedChange={checked => page.setPersonalization(checked)}
            />
          }
          label={m.web_routes_palette_personalization({}, { locale })}
        />
        <SettingRow
          control={
            <Button
              data-testid="settings-palette-reset"
              disabled={!page.canResetPersonalization || page.isResetting}
              size="sm"
              type="button"
              variant="secondary"
              onClick={() => setResetOpen(true)}
            >
              {m.web_routes_reset({}, { locale })}
            </Button>
          }
          description={page.scopeLabel}
          label={m.web_routes_reset_palette_personalization({}, { locale })}
        />
      </SettingsGroup>

      <ConfirmDialog
        cancelLabel={m.web_routes_cancel({}, { locale })}
        confirmLabel={m.web_routes_reset_personalization({}, { locale })}
        description={m.web_routes_this_removes_learned_ranking_and_recents_for_scope(
          { scope_label: page.scopeLabel },
          { locale }
        )}
        error={page.resetError}
        isPending={page.isResetting}
        open={resetOpen}
        title={m.web_routes_reset_palette_personalization_9({}, { locale })}
        tone="warning"
        onConfirm={async () => {
          try {
            await page.resetPersonalization();
          } catch {
            return;
          }
          setResetOpen(false);
        }}
        onOpenChange={setResetOpen}
      />
    </SettingsPageFrame>
  );
}
