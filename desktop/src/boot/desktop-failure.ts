import { baseLocale, getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { ShellSnapshot } from "../state/app-state";
import { publicSafeText } from "../state/public-safe-text";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

/** Keep the diagnostic in the base language. Only the live boot view gets localized text. */
export class DesktopBootError extends Error {
  readonly label: Message;

  constructor(label: Message) {
    super(label({}, { locale: baseLocale }));
    this.label = label;
  }
}

const defaults = {
  runtime_recovery_failed: m.desktop_boot_recovery_failed,
  load_deadline_exceeded: m.desktop_boot_window_load_failed,
  boot_window_failed: m.desktop_boot_startup_failed,
};

export function desktopFailure(
  code: keyof typeof defaults,
  logPath: string,
  error?: unknown
): ShellSnapshot {
  const detail = publicSafeText(error instanceof Error ? error.message : error, "");
  const label =
    error instanceof DesktopBootError ? error.label : detail ? undefined : defaults[code];
  const locale = getLocale();
  return {
    state: "error",
    ...(locale !== baseLocale && label ? { boot: { failure: label({}, { locale }) } } : {}),
    error: {
      code,
      safe_message: detail || defaults[code]({}, { locale: baseLocale }),
      log_path: logPath,
    },
  };
}
