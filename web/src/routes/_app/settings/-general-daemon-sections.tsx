import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import type { Dispatch, SetStateAction } from "react";

import { SettingRow, SettingsGroup, type SettingsGeneralSection } from "@/systems/settings";
import { TimezonePicker } from "@/systems/settings/components/timezone-picker";
import { Input, Switch } from "@compozy/ui";

type GeneralConfig = SettingsGeneralSection["config"];
type GeneralRuntime = SettingsGeneralSection["runtime"];

interface DraftSectionProps {
  draft: GeneralConfig;
  setDraft: Dispatch<SetStateAction<GeneralConfig | null>>;
}

/** Memory-usage logging cadence — an operator knob, rendered as a row inside General's Advanced fold. */
export function MemoryReportRow({ draft, setDraft }: DraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingRow
      data-testid="settings-page-general-memory-report-interval"
      help={m.web_routes_how_often_compozyos_writes_its_memory_use_to({}, { locale })}
      description={m.web_routes_0_turns_it_off_applies_after_compozyos_restarts({}, { locale })}
      label={m.web_routes_memory_usage_logging({}, { locale })}
      control={
        <Input
          className="w-32 font-mono"
          data-testid="settings-page-general-memory-report-interval-input"
          value={draft.daemon.memory_report_interval}
          placeholder="5m"
          onChange={event =>
            setDraft(prev => {
              const current = prev ?? draft;
              return {
                ...current,
                daemon: { ...current.daemon, memory_report_interval: event.target.value },
              };
            })
          }
        />
      }
    />
  );
}

export function RedactionSection({ draft, setDraft }: DraftSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup
      data-testid="settings-page-general-redact"
      title={m.web_routes_privacy({}, { locale })}
    >
      <SettingRow
        data-testid="settings-page-general-redact-enabled"
        help={m.web_routes_masks_text_that_looks_like_a_password_or({}, { locale })}
        description={m.web_routes_known_secrets_are_always_hidden_applies_after_compozyos(
          {},
          { locale }
        )}
        label={m.web_routes_hide_passwords_and_keys_in_logs({}, { locale })}
        control={
          <Switch
            data-testid="settings-page-general-redact-enabled-switch"
            checked={draft.redact.enabled}
            onCheckedChange={checked =>
              setDraft(prev => {
                const current = prev ?? draft;
                return { ...current, redact: { ...current.redact, enabled: checked } };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}

/** The PATCH validation message, shown on the row when it names the editor command. */
function editorCommandError(saveError: string | null): string | undefined {
  return saveError?.includes("desktop.editor_command") ? saveError : undefined;
}

/** `desktop.editor_command`: the argv template the desktop app opens transcript files with. */
export function EditorCommandSection({
  draft,
  setDraft,
  saveError,
}: DraftSectionProps & { saveError: string | null }) {
  const locale = useLocale();

  return (
    <SettingsGroup
      data-testid="settings-page-general-editor"
      title={m.web_routes_editor({}, { locale })}
    >
      <SettingRow
        data-testid="settings-page-general-editor-command"
        description={m.web_routes_used_by_the_desktop_app_to_open_files(
          { path: "{path}", line: "{line}", col: "{col}" },
          { locale }
        )}
        error={editorCommandError(saveError)}
        label={m.web_routes_editor_command({}, { locale })}
        control={
          <Input
            aria-label={m.web_routes_editor_command({}, { locale })}
            className="font-mono"
            data-testid="settings-page-general-editor-command-input"
            placeholder="code -g {path}:{line}:{col}"
            value={draft.desktop?.editor_command ?? ""}
            onChange={event =>
              setDraft(prev => {
                const current = prev ?? draft;
                return { ...current, desktop: { editor_command: event.target.value } };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}

type TimezoneFallbackSource = "automation" | "host" | "utc";

interface TimezoneFallback {
  zone: string;
  source: TimezoneFallbackSource;
}

/** The zone agents use while `defaults.timezone` is unset, as the daemon resolves it. */
function timezoneFallback(runtime: GeneralRuntime): TimezoneFallback {
  const zone = runtime.fallback_timezone || runtime.host_timezone || "UTC";
  const source = runtime.fallback_timezone_source;
  if (source === "automation" || source === "host" || source === "utc") return { zone, source };
  return { zone, source: runtime.host_timezone ? "host" : "utc" };
}

const FALLBACK_COPY = (
  locale: Locale
): Record<
  TimezoneFallbackSource,
  { note: string; option: (zone: string) => string; unset: (zone: string) => string }
> => ({
  automation: {
    get note() {
      return m.web_routes_from_automation({}, { locale });
    },
    option: zone =>
      m.web_routes_use_default_zone_from_automation({ zone }, { locale: getLocale() }),
    unset: zone =>
      m.web_routes_not_set_agents_and_scheduled_automations_use_the(
        { zone },
        { locale: getLocale() }
      ),
  },
  host: {
    get note() {
      return m.web_routes_this_machine({}, { locale });
    },
    option: zone =>
      m.web_routes_follow_this_machines_time_zone_zone({ zone }, { locale: getLocale() }),
    unset: zone =>
      m.web_routes_not_set_agents_use_this_machines_time_zone({ zone }, { locale: getLocale() }),
  },
  utc: {
    note: "default",
    option: () => m.web_routes_use_default_utc({}, { locale: getLocale() }),
    unset: () =>
      m.web_routes_not_set_agents_and_scheduled_automations_use_utc({}, { locale: getLocale() }),
  },
});

/** `defaults.timezone`: the zone agents present times in; schedules inherit it unless Automation overrides. */
export function TimezoneSection({
  draft,
  setDraft,
  runtime,
}: DraftSectionProps & { runtime: GeneralRuntime }) {
  const locale = useLocale();

  const timezone = draft.timezone ?? "";
  const fallback = timezoneFallback(runtime);
  const copy = FALLBACK_COPY(locale)[fallback.source];
  return (
    <SettingsGroup
      data-testid="settings-page-general-timezone"
      title={m.web_routes_time_zone({}, { locale })}
    >
      <SettingRow
        data-testid="settings-page-general-timezone-row"
        description={
          <>
            <span>
              {timezone
                ? m.web_routes_agents_show_times_in_this_zone_scheduled_automations({}, { locale })
                : copy.unset(fallback.zone)}
            </span>{" "}
            <span>{m.web_routes_applies_after_compozyos_restarts({}, { locale })}</span>
          </>
        }
        label={m.web_routes_your_time_zone({}, { locale })}
        control={
          <TimezonePicker
            aria-label={m.web_routes_your_time_zone({}, { locale })}
            data-testid="settings-page-general-timezone-picker"
            value={timezone}
            hostTimezone={runtime.host_timezone}
            inheritedTimezone={fallback.zone}
            inheritLabel={copy.option(fallback.zone)}
            inheritedNote={copy.note}
            onChange={next =>
              setDraft(prev => {
                const current = prev ?? draft;
                return { ...current, timezone: next };
              })
            }
          />
        }
      />
    </SettingsGroup>
  );
}
