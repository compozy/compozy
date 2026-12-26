import { getLocale } from "@compozy/i18n";
import { BrowserWindow, type WebContents } from "electron";

import type { ShellSnapshot } from "../state/app-state";
import { linuxWindowIcon } from "./product-window-chrome";
import {
  focusProduct,
  presentWindow,
  recoveryPresentation,
  type WindowPresentation,
} from "./window-presentation";
import type { WindowTheme } from "./window-theme";

/** The boot window: a wide frame so the journey and its progress sit side by side (#1549). */
export const BOOT_WINDOW_SIZE = { width: 880, height: 540 } as const;
const BOOT_WINDOW_MINIMUM = { width: 840, height: 520 } as const;
/** macOS keeps its traffic lights over the page's ink; the page reserves their band. */
const MAC_TRAFFIC_LIGHT_POSITION = { x: 14, y: 14 } as const;

function bootWindowChrome(platform: NodeJS.Platform) {
  return platform === "darwin"
    ? { titleBarStyle: "hidden" as const, trafficLightPosition: MAC_TRAFFIC_LIGHT_POSITION }
    : {};
}

export class BootWindow {
  readonly #window: BrowserWindow;
  #presentation: WindowPresentation;
  #lastSnapshot: ShellSnapshot;
  #ready = false;

  constructor(options: {
    pagePath: string;
    snapshot?: ShellSnapshot;
    preloadPath: string;
    iconPath?: string;
    presentation: WindowPresentation;
    theme: Pick<WindowTheme, "backgroundColor" | "track">;
    onError: (error: Error) => void;
  }) {
    this.#presentation = options.presentation;
    this.#lastSnapshot = options.snapshot ?? { state: "resolving" };
    this.#window = new BrowserWindow({
      width: BOOT_WINDOW_SIZE.width,
      height: BOOT_WINDOW_SIZE.height,
      minWidth: BOOT_WINDOW_MINIMUM.width,
      minHeight: BOOT_WINDOW_MINIMUM.height,
      ...bootWindowChrome(process.platform),
      ...linuxWindowIcon(process.platform, options.iconPath),
      show: false,
      title: "CompozyOS",
      backgroundColor: options.theme.backgroundColor("canvas"),
      autoHideMenuBar: true,
      webPreferences: {
        contextIsolation: true,
        sandbox: true,
        nodeIntegration: false,
        webviewTag: false,
        devTools: false,
        preload: options.preloadPath,
      },
    });
    options.theme.track(this.#window, "canvas");
    this.#window.webContents.setWindowOpenHandler(() => ({ action: "deny" }));
    this.#window.webContents.on("will-navigate", event => event.preventDefault());
    this.#window.webContents.on("did-finish-load", () => {
      this.#ready = true;
      this.render(this.#lastSnapshot);
      presentWindow(this.#window, this.#presentation);
    });
    void this.#window
      .loadFile(options.pagePath, { query: { locale: getLocale() } })
      .catch(options.onError);
  }

  render(snapshot: ShellSnapshot): void {
    this.#lastSnapshot = snapshot;
    if (!this.#window.isDestroyed()) this.#window.webContents.send("boot:state", snapshot);
  }

  presentation(): WindowPresentation {
    // A fast runtime restart can replace the boot window before its first paint.
    if (!this.#ready) return this.#presentation;
    const mode = recoveryPresentation(this.#window, this.#presentation);
    // An inactive first launch restores saved geometry without taking keyboard focus.
    return mode === "background" && this.#presentation === "inactive" ? "inactive" : mode;
  }

  show(): boolean {
    if (this.#window.isDestroyed()) return false;
    this.#presentation = "foreground";
    if (this.#ready) focusProduct(this.#window);
    return true;
  }

  /** The boot page, or `null` after the window closed. */
  page(): WebContents | null {
    return this.#window.isDestroyed() ? null : this.#window.webContents;
  }

  /** Whether the window was closed; a closed boot window cannot be shown again. */
  isDestroyed(): boolean {
    return this.#window.isDestroyed();
  }

  close(): void {
    if (!this.#window.isDestroyed()) this.#window.close();
  }
}
