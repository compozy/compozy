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
  return (
    <SettingRow
      data-testid="settings-page-general-memory-report-interval"
      help="How often CompozyOS writes its memory use to the logs."
      description="0 turns it off. Applies after CompozyOS restarts."
      label="Memory usage logging"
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
  return (
    <SettingsGroup data-testid="settings-page-general-redact" title="Privacy">
      <SettingRow
        data-testid="settings-page-general-redact-enabled"
        help="Masks text that looks like a password or API key."
        description="Known secrets are always hidden. Applies after CompozyOS restarts."
        label="Hide passwords and keys in logs"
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
  return (
    <SettingsGroup data-testid="settings-page-general-editor" title="Editor">
      <SettingRow
        data-testid="settings-page-general-editor-command"
        description="Used by the desktop app to open files from the transcript. Use {path}, {line} and {col}. Leave empty to use the system text editor."
        error={editorCommandError(saveError)}
        label="Editor command"
        control={
          <Input
            aria-label="Editor command"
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

const FALLBACK_COPY: Record<
  TimezoneFallbackSource,
  { note: string; option: (zone: string) => string; unset: (zone: string) => string }
> = {
  automation: {
    note: "from Automation",
    option: zone => `Use default (${zone}, from Automation)`,
    unset: zone =>
      `Not set. Agents and scheduled automations use the Automation time zone (${zone}).`,
  },
  host: {
    note: "this machine",
    option: zone => `Follow this machine’s time zone (${zone})`,
    unset: zone =>
      `Not set. Agents use this machine’s time zone (${zone}) and scheduled automations use UTC, unless Automation sets a zone.`,
  },
  utc: {
    note: "default",
    option: () => "Use default (UTC)",
    unset: () =>
      "Not set. Agents and scheduled automations use UTC, unless Automation sets a zone.",
  },
};

/** `defaults.timezone`: the zone agents present times in; schedules inherit it unless Automation overrides. */
export function TimezoneSection({
  draft,
  setDraft,
  runtime,
}: DraftSectionProps & { runtime: GeneralRuntime }) {
  const timezone = draft.timezone ?? "";
  const fallback = timezoneFallback(runtime);
  const copy = FALLBACK_COPY[fallback.source];
  return (
    <SettingsGroup data-testid="settings-page-general-timezone" title="Time zone">
      <SettingRow
        data-testid="settings-page-general-timezone-row"
        description={
          <>
            <span>
              {timezone
                ? "Agents show times in this zone. Scheduled automations use it unless Automation sets its own."
                : copy.unset(fallback.zone)}
            </span>{" "}
            <span>Applies after CompozyOS restarts.</span>
          </>
        }
        label="Your time zone"
        control={
          <TimezonePicker
            aria-label="Your time zone"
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
