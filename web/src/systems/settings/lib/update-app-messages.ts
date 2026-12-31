import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_update";

import type { SettingsUpdateStatus } from "../types";

type AppTrack = NonNullable<SettingsUpdateStatus["app"]>;

// The journal and older daemons carry English text only. Decode exact catalog
// values at the presentation boundary and leave external diagnostics intact.
const failureCodes = [
  "desktop_update_download_timeout",
  "desktop_update_installer_timeout",
  "desktop_update_restart_deferred",
  "desktop_update_restart_failed",
  "desktop_update_install_failed",
  "desktop_update_handoff_timeout",
  "desktop_update_previous_install_incomplete",
  "desktop_update_attempt_mismatch",
  "desktop_update_digest_mismatch",
] as const;

function failureText(detail: string, locale: Locale): string {
  if (!detail) return detail;
  const code = failureCodes.find(key => m[key]({}, { locale: "en" }) === detail);
  if (code) return m[code]({}, { locale });

  const error = /\bnet::ERR_[A-Z0-9_]+\b/u.exec(detail)?.[0];
  if (error && detail === m.desktop_update_network_failed({ error }, { locale: "en" })) {
    return m.desktop_update_network_failed({ error }, { locale });
  }
  const packageError =
    /^The system package install did not complete: (.+)\. Retry the update or install the package manually\.$/u.exec(
      detail
    )?.[1];
  if (
    packageError &&
    detail === m.desktop_update_package_install_failed({ error: packageError }, { locale: "en" })
  ) {
    return m.desktop_update_package_install_failed({ error: packageError }, { locale });
  }
  // The archived version may include a tag prefix absent from current_version.
  const version = / (\S+)\.$/u.exec(detail)?.[1];
  if (version && detail === m.desktop_update_version_unchanged({ version }, { locale: "en" })) {
    return m.desktop_update_version_unchanged({ version }, { locale });
  }
  return detail;
}

function trackMessage(app: AppTrack, locale: Locale): string {
  const { message, latest_version: version } = app;
  if (message === m.desktop_update_checks_paused({}, { locale: "en" })) {
    return m.desktop_update_checks_paused({}, { locale });
  }
  if (message === m.desktop_update_version_incomparable({}, { locale: "en" })) {
    return m.desktop_update_version_incomparable({}, { locale });
  }
  if (message === m.desktop_update_check_incomplete({}, { locale: "en" })) {
    return m.desktop_update_check_incomplete({}, { locale });
  }
  if (message === m.desktop_update_current({}, { locale: "en" })) {
    return m.desktop_update_current({}, { locale });
  }
  if (version && message === m.desktop_update_available({ version }, { locale: "en" })) {
    return m.desktop_update_available({ version }, { locale });
  }
  return message;
}

export function localizedAppUpdateTrack(app: AppTrack, locale: Locale): AppTrack {
  if (locale === "en") return app;
  return {
    ...app,
    message: trackMessage(app, locale),
    last_error: failureText(app.last_error, locale),
  };
}
