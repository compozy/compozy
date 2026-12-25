import type { DesktopLocale } from "../window/desktop-locale";
import type { BrowserWindow, IpcMain, IpcMainInvokeEvent } from "electron";

import {
  PRODUCT_IPC_CHANNEL,
  isProductMethod,
  validProductParams,
  type AttentionBadgeParams,
  type GlobalShortcutBinding,
  type OpenWithParams,
  type OpenInEditorParams,
  type PickDirectoryParams,
  type ThemePreference,
  type LocaleParams,
} from "./product-contract";
import type { AttentionBadge } from "./attention-badge";
import type { DirectoryDialog } from "./directory-dialog";
import type { FileOpener } from "./file-opener";
import { GlobalShortcutPolicy } from "../shortcuts/global-shortcut-policy";
import type { WindowTheme } from "../window/window-theme";

/** The product window and the loopback origin it serves, while one is attached. */
export interface ProductTarget {
  window: BrowserWindow;
  origin: string;
}

/**
 * True only for the product window's main frame on the product loopback origin. A subframe,
 * another origin, or another `webContents` (boot window, devtools) never qualifies.
 */
export function isProductMainFrame(
  event: Pick<IpcMainInvokeEvent, "senderFrame" | "sender">,
  target: ProductTarget | null
): boolean {
  if (!target || target.window.isDestroyed()) return false;
  const frame = event.senderFrame;
  if (!frame || frame !== event.sender.mainFrame) return false;
  if (event.sender !== target.window.webContents) return false;
  let origin: string;
  try {
    origin = new URL(target.origin).origin;
  } catch {
    return false;
  }
  return frame.origin === origin;
}

export class ProductBridgeController {
  readonly #ipcMain: Pick<IpcMain, "handle" | "removeHandler">;
  readonly #shortcuts: GlobalShortcutPolicy;
  readonly #locale: Pick<DesktopLocale, "preference" | "set">;
  readonly #theme: Pick<WindowTheme, "set">;
  readonly #directories: DirectoryDialog;
  readonly #files: FileOpener;
  readonly #badge: Pick<AttentionBadge, "report" | "clear">;
  readonly #reveal: () => void;
  readonly #productTarget: () => ProductTarget | null;

  constructor(options: {
    ipcMain: Pick<IpcMain, "handle" | "removeHandler">;
    shortcuts: GlobalShortcutPolicy;
    locale: Pick<DesktopLocale, "preference" | "set">;
    theme: Pick<WindowTheme, "set">;
    directories: DirectoryDialog;
    files: FileOpener;
    badge: Pick<AttentionBadge, "report" | "clear">;
    /** Restores and raises the product window. */
    reveal: () => void;
    productTarget: () => ProductTarget | null;
  }) {
    this.#ipcMain = options.ipcMain;
    this.#shortcuts = options.shortcuts;
    this.#locale = options.locale;
    this.#theme = options.theme;
    this.#directories = options.directories;
    this.#files = options.files;
    this.#badge = options.badge;
    this.#reveal = options.reveal;
    this.#productTarget = options.productTarget;
  }

  register(): void {
    this.#ipcMain.handle(PRODUCT_IPC_CHANNEL, async (event: IpcMainInvokeEvent, method, params) => {
      if (typeof method !== "string" || !isProductMethod(method)) {
        throw new Error("The product action is not supported.");
      }
      if (!validProductParams(method, params)) {
        throw new TypeError("Product action parameters are invalid.");
      }
      if (method === "locale.get" || method === "locale.set") {
        if (!isProductMainFrame(event, this.#productTarget())) {
          throw new Error("The product action is not allowed from this frame.");
        }
        if (method === "locale.get") return this.#locale.preference;
        const report = params as LocaleParams;
        await this.#locale.set(report);
        return report.preference;
      }
      if (method === "theme.set") {
        const { preference } = params as { preference: ThemePreference };
        await this.#theme.set(preference);
        return { preference };
      }
      if (method === "dialog.pick_directory") {
        const { default_path } = params as PickDirectoryParams;
        return { path: await this.#directories.pick(event.sender, default_path) };
      }
      if (method === "attention.set_badge") {
        if (!isProductMainFrame(event, this.#productTarget())) {
          throw new Error("The product action is not allowed from this frame.");
        }
        const { count } = params as AttentionBadgeParams;
        this.#badge.report(count, event.sender);
        return { count };
      }
      if (method === "attention.reveal") {
        if (!isProductMainFrame(event, this.#productTarget())) {
          throw new Error("The product action is not allowed from this frame.");
        }
        this.#reveal();
        return null;
      }
      if (
        method === "files.open_in_editor" ||
        method === "files.open_with" ||
        method === "files.list_open_targets"
      ) {
        const target = this.#productTarget();
        if (!isProductMainFrame(event, target)) {
          throw new Error("The product action is not allowed from this frame.");
        }
        if (method === "files.list_open_targets")
          return (await this.#files.listOpenTargets?.()) ?? [];
        if (method === "files.open_with") {
          return await this.#files.openWith(params as OpenWithParams, target?.window ?? null);
        }
        return await this.#files.open(params as OpenInEditorParams, target?.window ?? null);
      }
      if (method === "global_shortcuts.sync") {
        return this.#shortcuts.sync((params as { bindings: GlobalShortcutBinding[] }).bindings);
      }
      return this.#shortcuts.status();
    });
  }

  unregister(): void {
    this.#ipcMain.removeHandler(PRODUCT_IPC_CHANNEL);
    this.#shortcuts.unregisterAll();
    this.#badge.clear();
  }
}
