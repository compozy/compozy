import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { notifyUser } from "@/lib/user-feedback";

import type { OpenInEditorResult } from "./desktop-shell-bridge";

/** Where the editor command lives, for the toast's Open Settings action. */
export const EDITOR_SETTINGS_PATH = "/settings/general";

/** Maps a non-success bridge result to its toast; `opened` and `cancelled` stay silent. */
export function reportOpenInEditorResult(
  result: OpenInEditorResult,
  path: string,
  openSettings: () => void,
  locale: Locale = getLocale()
): void {
  if (result.status !== "error") return;
  const settingsAction = {
    label: m.shell_commands_open_settings({}, { locale }),
    onClick: openSettings,
  };
  switch (result.code) {
    case "not_found":
      notifyUser({ tone: "error", message: m.shell_commands_file_not_found({ path }, { locale }) });
      return;
    case "not_a_file":
      notifyUser({ tone: "error", message: m.shell_commands_not_a_file({ path }, { locale }) });
      return;
    case "editor_failed":
    case "editor_not_configured":
      notifyUser({ tone: "error", message: result.message, action: settingsAction });
      return;
    default:
      notifyUser({ tone: "error", message: result.message });
  }
}
