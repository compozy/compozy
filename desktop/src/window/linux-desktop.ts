import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { CommandLine, Dialog } from "electron";
import { homedir } from "node:os";
import { join } from "node:path";

import { registerLinuxDesktop } from "../deep-links/linux-registration";

export function configureWayland(command: CommandLine) {
  const wayland =
    process.platform === "linux" &&
    (process.env.XDG_SESSION_TYPE === "wayland" || !!process.env.WAYLAND_DISPLAY);
  if (wayland) enableShortcutPortal(command);
  return wayland;
}

/** Chromium must select the portal before app readiness. Preserve other feature switches. */
export function enableShortcutPortal(
  command: Pick<CommandLine, "appendSwitch" | "getSwitchValue">
) {
  const features = new Set(command.getSwitchValue("enable-features").split(",").filter(Boolean));
  features.add("GlobalShortcutsPortal");
  command.appendSwitch("enable-features", [...features].join(","));
}

export function sandboxWarning(command: Pick<CommandLine, "hasSwitch">) {
  if (!command.hasSwitch("no-sandbox")) return;
  const locale = getLocale();
  return {
    title: m.desktop_boot_sandbox_disabled({}, { locale }),
    detail: m.desktop_boot_sandbox_warning({}, { locale }),
  };
}

/** The first warning precedes the first window. Playwright cannot attach an observer yet. */
export function sandboxAlert(dialog: Pick<Dialog, "showErrorBox">, e2eBuild: boolean) {
  return (title: string, detail: string) => {
    if (e2eBuild && process.env.COMPOZY_DESKTOP_E2E === "1") {
      Reflect.set(globalThis, "__compozySandboxWarning", { title, detail });
      return;
    }
    dialog.showErrorBox(title, detail);
  };
}

export async function prepareLinuxDesktop(
  icon: string,
  version: string,
  command: CommandLine,
  alert: (title: string, detail: string) => void,
  log: (message: string, error: unknown) => void
) {
  const warning = sandboxWarning(command);
  if (warning) alert(warning.title, warning.detail);
  try {
    await registerLinuxDesktop(
      process.env.APPIMAGE || process.execPath,
      version,
      process.env.XDG_DATA_HOME || join(homedir(), ".local", "share"),
      icon,
      error => log("install Linux desktop icon", error)
    );
  } catch (error) {
    log("register Linux desktop URI handler", error);
  }
}
