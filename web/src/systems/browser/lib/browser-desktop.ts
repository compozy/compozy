import type { BrowserTab } from "../types";

export function acceptsDesktopInput(
  tab: BrowserTab,
  interactive: boolean,
  annotationSessionId?: string
) {
  const { control, viewer } = tab;
  if (control.draining || control.devtools) return false;
  if (tab.state !== undefined && tab.state !== "ready") return false;
  if (control.annotating) return Boolean(annotationSessionId && viewer?.driving);
  if (!viewer) return interactive;
  if (!viewer.can_drive) return false;
  return viewer.driving || control.owner === "unclaimed" || control.owner.startsWith("agent:");
}

export interface BrowserDesktopBridge {
  authorize: (tab: string) => Promise<{ src: string; partition: string }>;
  setDisplay: (tab: string, fill: boolean, zoom: number) => Promise<void>;
  showDownload: (id: string) => Promise<void>;
  toggleDevTools: (tab: string) => Promise<void>;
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
      | "devtools",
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
