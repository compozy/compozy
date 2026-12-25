import type { TerminalSettingsConfig } from "../lib/terminal-settings-types";

export const terminalSettingsFixture: TerminalSettingsConfig = {
  default_shell: "",
  shell_integration: true,
  scrollback_bytes: 1_048_576,
  detached_ttl: "24h",
  exit_retention: "15m",
  recording: false,
  recording_retention_days: 30,
  max_per_workspace: 32,
  max_per_daemon: 128,
  max_subscribers: 16,
};

export const terminalAppearanceFixture = {
  cursor_style: "block",
  cursor_blink: true,
  scrollback_lines: 5000,
  minimum_contrast_ratio: 0,
} satisfies NonNullable<TerminalSettingsConfig["appearance"]>;
