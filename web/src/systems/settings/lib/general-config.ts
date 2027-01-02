import type { SettingsGeneralSection } from "../types";

type GeneralConfig = SettingsGeneralSection["config"];

/**
 * The general settings without the desktop app keys. The daemon refuses a save that has one of them
 * from another computer, so only the desktop apps page sends them.
 */
export function withoutDesktopAppKeys(config: GeneralConfig): GeneralConfig {
  const {
    native_apps_enabled: _enabled,
    native_apps_operator_quiet: _quiet,
    native_apps_action_timeout: _timeout,
    ...rest
  } = config;
  return rest;
}
