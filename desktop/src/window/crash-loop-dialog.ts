import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import { dialog, type BrowserWindow } from "electron";

export async function showCrashLoopDialog(window: BrowserWindow): Promise<void> {
  const observer = Reflect.get(globalThis, "__compozyCrashDialogObserver");
  if (process.env.COMPOZY_DESKTOP_E2E === "1" && typeof observer === "function") {
    observer();
    return;
  }
  await dialog.showMessageBox(window, {
    type: "error",
    title: "CompozyOS",
    message: m.desktop_menu_crash({}, { locale: getLocale() }),
    detail: m.desktop_menu_crash_detail({}, { locale: getLocale() }),
  });
}
