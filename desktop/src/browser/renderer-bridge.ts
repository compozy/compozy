import type { IpcRenderer } from "electron";

import { isGuestMenuAction, validMenuEvent, type GuestMenuAction } from "./menu-event";
import { validBrowserKeymap, validBrowserPress, type BrowserChord } from "./browser-keymap";

const channels = [
  "open_tab",
  "release",
  "popup",
  "crash",
  "shortcut",
  "download",
  "turn",
  "pointer",
  "disconnected",
  "pick",
  "pick_cancelled",
  "devtools",
  "context_menu",
  "keyboard",
] as const;
type BrowserEvent = (typeof channels)[number];

export function validBrowserZoom(value: unknown): value is number {
  return typeof value === "number" && value >= 0.25 && value <= 5;
}

/** One side of a page in the window, in CSS pixels of the shell. */
export function validBrowserLength(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0 && value <= 100_000;
}

const shortcutKeys = new Set(["l", "r", "f", "[", "]", "=", "+", "-", "0", "w"]);

export function isBrowserShortcut(key: unknown): key is string {
  return typeof key === "string" && shortcutKeys.has(key);
}

export function validBrowserID(value: unknown): value is string {
  return typeof value === "string" && /^[a-zA-Z0-9_-]{1,256}$/u.test(value);
}

export function browserOpenRequest(
  data: unknown
): { tab_id: string; product_wc_id: number; driver_gen: number; workspace_id?: string } | null {
  if (!data || typeof data !== "object") return null;
  const { tab_id, product_wc_id, driver_gen, workspace_id } = data as Record<string, unknown>;
  if (
    !validBrowserID(tab_id) ||
    (workspace_id !== undefined && workspace_id !== "@user" && !validBrowserID(workspace_id)) ||
    typeof product_wc_id !== "number" ||
    !Number.isSafeInteger(product_wc_id) ||
    product_wc_id <= 0 ||
    typeof driver_gen !== "number" ||
    !Number.isSafeInteger(driver_gen) ||
    driver_gen <= 0
  )
    return null;
  const request = { tab_id, product_wc_id, driver_gen };
  return workspace_id === undefined ? request : { ...request, workspace_id };
}

function validAttachReply(data: unknown, tab: string): data is { src: string; partition: string } {
  if (!data || typeof data !== "object" || !("src" in data) || !("partition" in data)) return false;
  if (
    typeof data.src !== "string" ||
    typeof data.partition !== "string" ||
    !data.src.startsWith("about:blank#") ||
    data.src.length > 1024 ||
    !/^(?:persist:browser-[a-f0-9]{20}|incognito-[A-Za-z0-9_-]{16,80})$/u.test(data.partition)
  )
    return false;
  const params = new URLSearchParams(data.src.slice(12));
  return (
    params.get("tab") === tab &&
    /^[1-9]\d*$/u.test(params.get("gen") ?? "") &&
    /^[a-f0-9]{48}$/u.test(params.get("nonce") ?? "")
  );
}

function validEvent(
  event: Exclude<BrowserEvent, "open_tab">,
  data: unknown
): data is Record<string, unknown> {
  if (!data || typeof data !== "object" || !("tab_id" in data) || !validBrowserID(data.tab_id))
    return false;
  const value = data as Record<string, unknown>;
  switch (event) {
    case "download":
      return (
        validBrowserID(value.download_id) &&
        (value.reason === undefined || (value.state === "failed" && value.reason === "expired")) &&
        typeof value.filename === "string" &&
        value.filename.length > 0 &&
        value.filename.length <= 255 &&
        !/[/\\]/u.test(value.filename) &&
        (value.state === "progressing" ||
          value.state === "completed" ||
          value.state === "kept" ||
          value.state === "failed" ||
          value.state === "cancelled") &&
        Number.isSafeInteger(value.received) &&
        Number(value.received) >= 0 &&
        Number.isSafeInteger(value.total) &&
        Number(value.total) >= 0
      );
    case "disconnected":
    case "release":
      return true;
    case "pick_cancelled":
      return validBrowserID(value.annotation_session_id);
    case "pick":
      return (
        validBrowserID(value.annotation_session_id) &&
        Number.isFinite(value.x) &&
        Number.isFinite(value.y)
      );
    case "popup":
      return typeof value.url === "string" && /^https?:\/\//iu.test(value.url);
    case "shortcut":
      if (value.code !== undefined) return validBrowserPress(value);
      return isBrowserShortcut(value.key) && typeof value.meta === "boolean";
    case "context_menu":
      return validMenuEvent(value);
    case "crash":
      return typeof value.exhausted === "boolean" && Number.isSafeInteger(value.delay);
    case "devtools":
      return typeof value.open === "boolean";
    case "keyboard":
      return typeof value.page === "boolean";
    case "turn":
      return typeof value.active === "boolean";
    case "pointer":
      return !!value.params && typeof value.params === "object";
  }
}

export function createBrowserBridge(ipc: Pick<IpcRenderer, "invoke" | "on" | "removeListener">) {
  const waiting = new Map<
    string,
    { request: NonNullable<ReturnType<typeof browserOpenRequest>>; expires: number }
  >();
  const observers = new Set<(data: Record<string, unknown>) => void>();
  ipc.on("browser:open_tab", (_event, data: unknown) => {
    const request = browserOpenRequest(data);
    if (!request) return;
    if (observers.size) {
      for (const observer of observers) observer(request);
      return;
    }
    const now = Date.now();
    for (const [id, entry] of waiting) {
      if (entry.expires <= now) waiting.delete(id);
    }
    if (waiting.size >= 256 && !waiting.has(request.tab_id)) return;
    waiting.set(request.tab_id, { request, expires: now + 30_000 });
  });
  return {
    /** The app sends `keyboard` when an agent needs the keyboard of the window for one action. */
    lendsKeyboard: true,
    /** The id that this app uses as `desktop_client_id` in its relay ticket. */
    async clientId(): Promise<string> {
      const id: unknown = await ipc.invoke("browser:client-id");
      if (!validBrowserID(id)) throw new Error("Invalid browser client.");
      return id;
    },
    async authorize(tab: string) {
      if (!validBrowserID(tab)) throw new TypeError("Invalid browser tab.");
      const result: unknown = await ipc.invoke("browser:authorize", tab);
      if (!validAttachReply(result, tab)) throw new Error("Browser authorization failed.");
      return { src: result.src, partition: result.partition };
    },
    async releaseFocus(tab: string): Promise<void> {
      if (!validBrowserID(tab)) throw new TypeError("Invalid browser tab.");
      await ipc.invoke("browser:release-focus", tab);
    },
    async setDisplay(tab: string, fill: boolean, zoom: number) {
      if (!validBrowserID(tab) || typeof fill !== "boolean" || !validBrowserZoom(zoom))
        throw new TypeError("Invalid browser viewport.");
      await ipc.invoke("browser:display", tab, fill, zoom);
    },
    /** The size of the page in the window, which the page keeps in a move to another display. */
    async setPlace(tab: string, width: number, height: number): Promise<void> {
      if (!validBrowserID(tab) || !validBrowserLength(width) || !validBrowserLength(height))
        throw new TypeError("Invalid browser place.");
      await ipc.invoke("browser:place", tab, width, height);
    },
    /** The keys of the web shell, which a page of this window does not get or gets first. */
    async setKeymap(keymap: BrowserChord[]): Promise<void> {
      if (!validBrowserKeymap(keymap)) throw new TypeError("Invalid browser keymap.");
      await ipc.invoke("browser:keymap", keymap);
    },
    async showDownload(id: string): Promise<void> {
      if (!validBrowserID(id)) throw new TypeError("Invalid download.");
      await ipc.invoke("browser:show-download", id);
    },
    /** Puts a file with the state `kept` in the Downloads folder. */
    async saveDownload(id: string): Promise<void> {
      if (!validBrowserID(id)) throw new TypeError("Invalid download.");
      await ipc.invoke("browser:save-download", id);
    },
    /** Stops a file with the state `progressing`. Its last event has the state `cancelled`. */
    async cancelDownload(id: string): Promise<void> {
      if (!validBrowserID(id)) throw new TypeError("Invalid download.");
      await ipc.invoke("browser:cancel-download", id);
    },
    async toggleDevTools(tab: string): Promise<void> {
      if (!validBrowserID(tab)) throw new TypeError("Invalid browser tab.");
      await ipc.invoke("browser:toggle-devtools", tab);
    },
    /** Does one action of the menu that `context_menu` reported. */
    async menuAction(tab: string, menu: string, action: GuestMenuAction): Promise<void> {
      if (!validBrowserID(tab) || !validBrowserID(menu) || !isGuestMenuAction(action))
        throw new TypeError("Invalid browser menu action.");
      await ipc.invoke("browser:menu-action", tab, menu, action);
    },
    async pick(tab: string, annotation: string | null): Promise<void> {
      if (!validBrowserID(tab) || (annotation !== null && !validBrowserID(annotation))) {
        throw new TypeError("Invalid browser annotation.");
      }
      await ipc.invoke("browser:pick-mode", tab, annotation);
    },
    on(event: BrowserEvent, listener: (data: Record<string, unknown>) => void) {
      if (!channels.includes(event) || typeof listener !== "function")
        throw new TypeError("Invalid browser event.");
      if (event === "open_tab") {
        observers.add(listener);
        const now = Date.now();
        for (const [id, entry] of waiting) {
          waiting.delete(id);
          if (entry.expires > now) listener(entry.request);
        }
        return () => {
          observers.delete(listener);
        };
      }
      const channel = "browser:" + event;
      const wrapped = (_event: unknown, data: unknown) => {
        if (validEvent(event, data)) listener(data);
      };
      ipc.on(channel, wrapped);
      return () => ipc.removeListener(channel, wrapped);
    },
  };
}
