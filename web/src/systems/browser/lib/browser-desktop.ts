import type { BrowserTab } from "../types";
import type { BrowserContextAction } from "./browser-wire-messages";

export function acceptsDesktopInput(
  tab: BrowserTab,
  interactive: boolean,
  annotationSessionId?: string
) {
  const { control, viewer } = tab;
  if (!interactive || control.owner.startsWith("agent:") || control.draining || control.devtools)
    return false;
  if (tab.state !== undefined && tab.state !== "ready") return false;
  // The window shows a prompt of the page above the webview, but not on a vault page or during a
  // pick. Chromium can send a click on the prompt to the webview, so the page gets no input until
  // the operator answers the prompt.
  const prompted = Boolean(tab.pending_dialog || tab.pending_file_choosers?.length);
  if (prompted && !tab.vault_tainted && !annotationSessionId) return false;
  if (control.annotating) return Boolean(annotationSessionId && viewer?.driving);
  if (!viewer) return true;
  return viewer.can_drive && (viewer.driving || control.owner === "unclaimed");
}

export interface BrowserDesktopBridge {
  /** The id this app gives the daemon with its relay ticket. An older app does not tell it. */
  clientId?: () => Promise<string>;
  authorize: (tab: string) => Promise<{ src: string; partition: string }>;
  /** The app sends `keyboard`. An older app refuses a listener for it. */
  lendsKeyboard?: boolean;
  releaseFocus?: (tab: string) => Promise<void>;
  setDisplay: (tab: string, fill: boolean, zoom: number) => Promise<void>;
  /** The page keeps this size in a move to another display. An older app does not hold it. */
  setPlace?: (tab: string, width: number, height: number) => Promise<void>;
  showDownload: (id: string) => Promise<void>;
  /** Puts a file that waits in the app in the Downloads folder. An older app keeps no file. */
  saveDownload?: (id: string) => Promise<void>;
  /** Stops a file in progress, and its last event is `cancelled`. An older app cannot stop one. */
  cancelDownload?: (id: string) => Promise<void>;
  toggleDevTools: (tab: string) => Promise<void>;
  /** Does one row of the page's menu. An older app reports no menu. */
  menuAction?: (tab: string, menu: string, action: BrowserContextAction | "copy") => Promise<void>;
  pick: (tab: string, session: string | null) => Promise<void>;
  on: (
    event:
      | "open_tab"
      | "release"
      | "disconnected"
      | "popup"
      | "crash"
      | "shortcut"
      | "download"
      | "turn"
      | "pointer"
      | "pick"
      | "pick_cancelled"
      | "devtools"
      | "context_menu"
      | "keyboard",
    handler: (data: Record<string, unknown>) => void
  ) => () => void;
}
export function browserDesktopBridge() {
  if (typeof window === "undefined") return undefined;
  const host = window as Window & {
    compozyShell?: { browser?: BrowserDesktopBridge };
    compozyDesktop?: { browser?: BrowserDesktopBridge };
  };
  return host.compozyShell?.browser ?? host.compozyDesktop?.browser;
}

export function subscribeToBrowser(
  bridge: BrowserDesktopBridge,
  id: string,
  name: Parameters<BrowserDesktopBridge["on"]>[0],
  callback: (data: Record<string, unknown>) => void
) {
  return bridge.on(name, data => {
    if (data.tab_id === id) callback(data);
  });
}
