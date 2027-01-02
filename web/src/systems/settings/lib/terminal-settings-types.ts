import type { components } from "@compozy/client";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
/** Required daemon keys plus the optional emulator preferences. */
export const TERMINAL_SETTINGS_KEYS = [
  "appearance",
  "default_shell",
  "shell_integration",
  "scrollback_bytes",
  "detached_ttl",
  "exit_retention",
  "agent_idle_ttl",
  "save_output",
  "relaunch",
  "recording",
  "recording_retention_days",
  "max_per_workspace",
  "max_per_daemon",
  "max_subscribers",
] as const;

export type TerminalSettingsKey = (typeof TERMINAL_SETTINGS_KEYS)[number];

export interface TerminalSettingsConfig {
  appearance?: components["schemas"]["SettingsTerminalAppearancePayload"];
  default_shell: string;
  shell_integration: boolean;
  scrollback_bytes: number;
  detached_ttl: string;
  exit_retention: string;
  /** Absent from an older daemon. */
  agent_idle_ttl?: string;
  /** Absent from an older daemon. */
  save_output?: boolean;
  /** Absent from an older daemon. */
  relaunch?: boolean;
  recording: boolean;
  recording_retention_days: number;
  max_per_workspace: number;
  max_per_daemon: number;
  max_subscribers: number;
}

export type TerminalSettingsProjection =
  | {
      status: "absent";
      values: Partial<TerminalSettingsConfig>;
      invalidKeys: readonly TerminalSettingsKey[];
    }
  | {
      status: "ready";
      values: Partial<TerminalSettingsConfig>;
      invalidKeys: readonly TerminalSettingsKey[];
    };

export function terminalSettingsInvalidKeyMessage(
  key: TerminalSettingsKey,
  locale: Locale = getLocale()
): string {
  return m.settings_forms_key_is_missing_or_invalid({ key }, { locale });
}
