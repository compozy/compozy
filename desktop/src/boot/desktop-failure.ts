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

/**
 * The product page did not open. Its window is gone, so the boot window shows this cause. A
 * timeout means that no answer arrived, and any other failure has its cause in the desktop log.
 */
export class ProductLoadError extends DesktopBootError {
  readonly code: "load_deadline_exceeded" | "boot_window_failed";

  constructor(reason: "timeout" | "load") {
    super(reason === "timeout" ? m.desktop_boot_window_timeout : m.desktop_boot_window_load_failed);
    this.code = reason === "timeout" ? "load_deadline_exceeded" : "boot_window_failed";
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

/** The error of a bootstrap that ended before the product window opened. */
export function bootstrapFailure(
  error: unknown,
  logs: { readonly desktopLog: string; readonly bootstrapLog: string }
): ShellSnapshot {
  return error instanceof ProductLoadError
    ? desktopFailure(error.code, logs.desktopLog, error)
    : desktopFailure("boot_window_failed", logs.bootstrapLog, error);
}

/** The message box for a start that fails before a window can show the cause. */
export function startFailure(
  error: unknown,
  logPath: string
): { readonly title: string; readonly content: string } {
  const locale = getLocale();
  const cause =
    error instanceof DesktopBootError
      ? error.label({}, { locale })
      : publicSafeText(error instanceof Error ? error.message : error, "");
  return {
    title: m.desktop_boot_error({}, { locale }),
    content: m.desktop_boot_start_failure(
      { cause: cause || m.desktop_boot_startup_failed({}, { locale }), path: logPath },
      { locale }
    ),
  };
}
