import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { Alert, AlertDescription, Button, Skeleton } from "@compozy/ui";
import { useAgentInstances } from "@/systems/agent";
import { useAlwaysOnSettings } from "../hooks/use-always-on-settings";
import type { AlwaysOnPanel } from "../lib/always-on-settings";
import { AlwaysOnSettingsView } from "./always-on-settings-view";
import { SettingsSaveBar } from "./settings-save-bar";

export function AlwaysOnAgentSettings() {
  const instances = useAgentInstances();
  return (
    <AlwaysOnSettings
      panel="agents"
      limitReached={instances.some(i => i.global_monthly_budget?.paused)}
    />
  );
}

export function AlwaysOnSettings({
  panel,
  limitReached,
}: {
  panel: AlwaysOnPanel;
  limitReached?: boolean;
}) {
  const locale = useLocale();
  const form = useAlwaysOnSettings(panel);
  if (form.loading) return <Skeleton className="h-28 w-full" />;
  if (!form.config || !form.draft)
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {m.settings_forms_ao_load({}, { locale })}
          <Button type="button" variant="ghost" size="sm" onClick={form.reload}>
            {m.settings_forms_try_again({}, { locale })}
          </Button>
        </AlertDescription>
      </Alert>
    );
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <AlwaysOnSettingsView
        panel={panel}
        draft={form.draft}
        config={form.config}
        errors={form.errors}
        limitReached={limitReached}
        disabled={form.saveState.kind === "saving"}
        onChange={form.setDraft}
      />
      <SettingsSaveBar
        className="static"
        slug={`always-on-${panel}`}
        state={form.saveState}
        onSave={form.save}
        onReset={form.reset}
        onReload={form.reload}
        onReapply={form.reapply}
      />
    </div>
  );
}
