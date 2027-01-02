import type { Locale, LocalePreference } from "@compozy/i18n";
import { contextBridge, ipcRenderer, webUtils } from "electron";

import { createBrowserBridge } from "../browser/renderer-bridge";
import { pageZoomForKey, PRODUCT_ZOOM_CHANNEL } from "../window/zoom-policy";

import { createProductRoutes } from "./product-routes";
import {
  PRODUCT_IPC_CHANNEL,
  isProductEvent,
  isProductMethod,
  validProductEventPayload,
  validProductParams,
  validProductResponse,
  type AttentionBadgeParams,
  type GlobalShortcutBinding,
  type GlobalShortcutRegistration,
  type NativeAppPermission,
  type OpenWithParams,
  type OpenInEditorParams,
  type OpenInEditorResult,
  type PickDirectoryParams,
  type ProductMethod,
  type ProductResponses,
  type ThemePreference,
} from "./product-contract";

async function invoke<M extends ProductMethod>(
  method: M,
  params: unknown
): Promise<ProductResponses[M]> {
  if (!isProductMethod(method)) throw new Error("The product action is not supported.");
  if (!validProductParams(method, params)) {
    throw new TypeError("Product action parameters are invalid.");
  }
  const response: unknown = await ipcRenderer.invoke(PRODUCT_IPC_CHANNEL, method, params);
  if (!validProductResponse(method, response)) {
    throw new Error("The product action returned an invalid response.");
  }
  return response;
}

// Resolve focus on the key event itself. A focus-change IPC can arrive after
// a shortcut when the operator moves between a terminal and another window.
window.addEventListener(
  "keydown",
  event => {
    if (!event.ctrlKey && !event.metaKey) return;
    const terminal =
      event.target instanceof Element && !!event.target.closest('[data-slot="terminal-view"]');
    const direction = pageZoomForKey(event, terminal, process.platform);
    if (!direction) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    ipcRenderer.send(PRODUCT_ZOOM_CHANNEL, direction);
  },
  true
);

// Capture daemon mount requests before the product renderer subscribes.
const browser = createBrowserBridge(ipcRenderer);

contextBridge.exposeInMainWorld("compozyShell", {
  platform: process.platform,
  browser,
  on(event: string, listener: (value: unknown) => void): () => void {
    if (!isProductEvent(event)) {
      throw new Error("The product event is not supported.");
    }
    if (typeof listener !== "function")
      throw new TypeError("A product-event listener is required.");
    const wrapped = (_ipcEvent: unknown, value: unknown): void => {
      if (!validProductEventPayload(event, value)) {
        throw new Error("The product event payload is invalid.");
      }
      listener(value);
    };
    ipcRenderer.on(event, wrapped);
    return () => ipcRenderer.removeListener(event, wrapped);
  },
  routes: createProductRoutes(ipcRenderer),
  globalShortcuts: {
    async sync(bindings: GlobalShortcutBinding[]): Promise<GlobalShortcutRegistration[]> {
      return await invoke("global_shortcuts.sync", { bindings });
    },
    async status(): Promise<GlobalShortcutRegistration[]> {
      return await invoke("global_shortcuts.status", {});
    },
  },
  locale: {
    async get(): Promise<LocalePreference | null> {
      return await invoke("locale.get", {});
    },
    async set(preference: LocalePreference, locale: Locale): Promise<void> {
      await invoke("locale.set", { preference, locale });
    },
  },
  theme: {
    async set(preference: ThemePreference): Promise<void> {
      await invoke("theme.set", { preference });
    },
  },
  attention: {
    /** Shows the open attention count on the app icon where the platform supports it; `0` hides it. */
    tray: true,
    async setBadgeCount(
      count: number,
      working = false,
      closeBehavior: AttentionBadgeParams["close_behavior"] = "quit"
    ): Promise<void> {
      const params: AttentionBadgeParams = { count, working, close_behavior: closeBehavior };
      await invoke("attention.set_badge", params);
    },
    /** Brings the product window forward, also from the Dock or the taskbar. */
    async reveal(): Promise<void> {
      await invoke("attention.reveal", {});
    },
  },
  nativeApps: {
    /** Opens the system settings page of one permission. The shell owns the address of the page. */
    async openPermission(permission: NativeAppPermission): Promise<void> {
      await invoke("native_apps.open_permission", { permission });
    },
  },
  dialogs: {
    /** Opens the native folder dialog; resolves the chosen absolute path or `null` on cancel. */
    async pickDirectory(options: PickDirectoryParams = {}): Promise<string | null> {
      return (await invoke("dialog.pick_directory", options)).path;
    },
  },
  files: {
    // Electron keeps native paths out of the renderer's File objects.
    getDroppedFilePath(file: File): string {
      return webUtils.getPathForFile(file);
    },
    async listOpenTargets() {
      return await invoke("files.list_open_targets", {});
    },
    async openWith(params: OpenWithParams) {
      return await invoke("files.open_with", params);
    },
    /**
     * Asks the shell to open a local file in the operator's editor. The shell confirms
     * outside-workspace targets natively and reads the editor command itself.
     */
    async openInEditor(params: OpenInEditorParams): Promise<OpenInEditorResult> {
      return await invoke("files.open_in_editor", params);
    },
  },
});
