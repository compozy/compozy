import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_apps";

const REASONS: Record<string, typeof m.desktop_apps_reason_terminal> = {
  terminal: m.desktop_apps_reason_terminal,
  browser: m.desktop_apps_reason_browser,
  password_manager: m.desktop_apps_reason_password_manager,
  system_settings: m.desktop_apps_reason_system_settings,
  compozy: m.desktop_apps_reason_compozy,
};

/** Why no agent gets an app. An unknown reason of a newer daemon keeps the general sentence. */
export function refusalReason(refusal: string, locale: Locale): string {
  const reason = Object.hasOwn(REASONS, refusal) ? REASONS[refusal] : undefined;
  return (reason ?? m.desktop_apps_reason_invalid_app)({}, { locale });
}

/** The kinds of app that CompozyOS always refuses. No setting changes them. */
export function fixedRefusals(locale: Locale) {
  return [
    { id: "terminal", name: m.desktop_apps_refused_terminal({}, { locale }) },
    { id: "browser", name: m.desktop_apps_refused_browser({}, { locale }) },
    { id: "password_manager", name: m.desktop_apps_refused_password_manager({}, { locale }) },
    { id: "system_settings", name: m.desktop_apps_refused_system_settings({}, { locale }) },
    { id: "compozy", name: m.desktop_apps_refused_compozy({}, { locale }) },
  ].map(item => ({ ...item, reason: refusalReason(item.id, locale) }));
}
