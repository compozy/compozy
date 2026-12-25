import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import { dialog, systemPreferences, type BrowserWindow, type WebContents } from "electron";

import type { GuestPolicy } from "./browser-session";
import type { MediaDevice } from "./page-permissions";

const blocked = {
  microphone: [m.desktop_dialog_microphone_blocked, m.desktop_dialog_microphone_blocked_detail],
  camera: [m.desktop_dialog_camera_blocked, m.desktop_dialog_camera_blocked_detail],
} as const;

function reportBlocked(window: BrowserWindow, device: MediaDevice) {
  if (window.isDestroyed() || !window.isVisible()) return;
  const locale = getLocale();
  const [message, detail] = blocked[device];
  void dialog
    .showMessageBox(window, {
      type: "warning",
      message: message({}, { locale }),
      detail: detail({}, { locale }),
    })
    .catch(() => undefined);
}

/** The questions of a page to the operator, in the window that shows the page. */
export function pageQuestions(
  window: BrowserWindow,
  contents: WebContents
): Pick<GuestPolicy, "choose" | "prompt" | "useDevices"> {
  const choose = async (message: string, choices: readonly string[]) => {
    if (window.isDestroyed() || !window.isVisible()) return undefined;
    const { response } = await dialog.showMessageBox(window, {
      type: "warning",
      message,
      buttons: [m.desktop_dialog_deny({}, { locale: getLocale() }), ...choices],
      defaultId: 0,
      cancelId: 0,
    });
    if (response < 1 || window.isDestroyed() || contents.isDestroyed()) return undefined;
    return response - 1;
  };
  return {
    choose,
    prompt: async message => {
      const allow = m.desktop_dialog_allow({}, { locale: getLocale() });
      return (await choose(message, [allow])) !== undefined;
    },
    useDevices: async devices => {
      if (process.platform !== "darwin") return true;
      for (const device of devices) {
        // macOS asks only one time for each device. Then it repeats the answer of the operator.
        if (await systemPreferences.askForMediaAccess(device)) continue;
        reportBlocked(window, device);
        return false;
      }
      return true;
    },
  };
}
