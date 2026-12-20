import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { HelpTip, Slider } from "@compozy/ui";

import type { WindowManagerConfigEditorModel } from "../hooks/use-window-manager-config-editor";
import { WINDOW_MANAGER_RANGES } from "../lib/window-manager-config-ranges";
import { SettingsAdvancedFold, SettingsProvChip } from "./settings-advanced-fold";
import { SettingsGroup } from "./settings-group";
import { SettingsTile, SettingsTiles } from "./settings-tiles";
import { SettingRow } from "./setting-row";
import { WindowManagerBehaviorPicks } from "./layouts/window-manager-behavior-picks";
import { WindowManagerGapEditor } from "./layouts/window-manager-gap-editor";

/**
 * Global window-manager defaults. One save bar for the whole page lives on the
 * route; this composes the sections and nothing else. Shortcuts live on their
 * own page because they apply live instead of joining this draft.
 */
export function WindowManagerConfigEditor({ editor }: { editor: WindowManagerConfigEditorModel }) {
  const locale = useLocale();

  return (
    <>
      <SettingsGroup
        description={m.settings_layout_takes_effect_as_soon_as_you_save({}, { locale })}
        title={m.settings_layout_window_behavior({}, { locale })}
      >
        <WindowManagerBehaviorPicks draft={editor.draft} setDraft={editor.setDraft} />
      </SettingsGroup>

      <SettingsAdvancedFold data-testid="settings-page-layouts-advanced" padded>
        <SettingsGroup
          bare
          help={m.settings_layout_drag_the_guides_every_value_is_measured_in({}, { locale })}
          title={m.settings_layout_spacing({}, { locale })}
        >
          <WindowManagerConfigCard
            help={m.settings_layout_drag_the_four_outer_guides_for_screen_insets({}, { locale })}
            problem={editor.problems.find(problem => problem.field === "gaps")?.message}
            title={m.settings_layout_gaps({}, { locale })}
          >
            <WindowManagerGapEditor draft={editor.draft} setDraft={editor.setDraft} />
          </WindowManagerConfigCard>
        </SettingsGroup>
        <SettingsGroup title={m.settings_layout_history({}, { locale })}>
          <SettingRow
            control={
              <div className="flex items-center gap-3">
                <Slider
                  aria-label={m.settings_layout_layout_history_steps({}, { locale })}
                  className="w-44"
                  max={WINDOW_MANAGER_RANGES.historyLimit.max}
                  min={WINDOW_MANAGER_RANGES.historyLimit.min}
                  value={editor.draft.historyLimit}
                  onValueChange={historyLimit =>
                    editor.setDraft(current => ({ ...current, historyLimit }))
                  }
                />
                <span className="w-16 shrink-0 font-mono text-form-hint tabular-nums text-fg">
                  {editor.draft.historyLimit}
                  {m.settings_layout_steps({}, { locale })}
                </span>
              </div>
            }
            description={m.settings_layout_older_steps_fall_off_the_end({}, { locale })}
            error={editor.problems.find(problem => problem.field === "historyLimit")?.message}
            label={
              <>
                {m.settings_layout_layout_history({}, { locale })}
                <SettingsProvChip>history_limit</SettingsProvChip>
              </>
            }
          />
          <SettingsTiles className="p-4">
            <SettingsTile
              label={m.settings_layout_config_section({}, { locale })}
              mono
              value="[window_manager]"
            />
            <SettingsTile
              label={m.settings_layout_scope({}, { locale })}
              value={m.settings_layout_scope_everywhere({}, { locale })}
            />
            <SettingsTile
              detail={m.settings_layout_no_restart_needed({}, { locale })}
              label={m.settings_layout_lifecycle({}, { locale })}
              value={m.settings_layout_lifecycle_live({}, { locale })}
            />
          </SettingsTiles>
        </SettingsGroup>
      </SettingsAdvancedFold>
    </>
  );
}

/** Group a behavior control with its explanation and validation error. */
function WindowManagerConfigCard({
  title,
  help,
  problem,
  className,
  children,
}: {
  title: string;
  help: string;
  problem?: string;
  className?: string;
  children: React.ReactNode;
}) {
  const locale = useLocale();

  return (
    <section
      className={`flex flex-col overflow-hidden rounded-lg bg-card shadow-card ${className ?? ""}`}
    >
      <header className="border-b border-line-soft px-3.5 py-3">
        <div className="flex items-center gap-1.5">
          <h3 className="text-body font-medium text-fg">{title}</h3>
          <HelpTip
            label={m.settings_layout_about_value(
              { value: String(title.toLowerCase()) },
              { locale }
            )}
          >
            {help}
          </HelpTip>
        </div>
      </header>
      <div className="flex flex-1 flex-col gap-3 p-3.5">
        {children}
        {problem ? (
          <p className="text-form-hint text-destructive" role="alert">
            {problem}
          </p>
        ) : null}
      </div>
    </section>
  );
}
