import { BrowserWindow, type BrowserWindowConstructorOptions } from "electron";

import { ProductLoadError } from "../boot/desktop-failure";
import { linuxWindowIcon, productWindowChrome } from "./product-window-chrome";
import type { ShellRoutes } from "./shell-routes";
import type { WindowPlacement } from "./window-placement";
import type { WindowTheme } from "./window-theme";

const LOAD_DEADLINE_MS = 10_000;
// The runtime serves the shell. A cached copy from before a runtime update would boot the
// previous release's bundle, so every shell load skips the HTTP cache (#742).
const SHELL_LOAD_OPTIONS = { extraHeaders: "pragma: no-cache\n" };

/** One native product window with the state that ends with it. */
export interface ProductView {
  readonly window: BrowserWindow;
  readonly placement: WindowPlacement;
  readonly routes: ShellRoutes;
  /** The page loaded once, so the window shows the product. Until then the window is hidden. */
  ready: boolean;
  /** An explicit activation while a replacement loads takes precedence over its old visibility. */
  focusOnLoad?: boolean;
}

export function newProductWindow(options: {
  placement: Pick<WindowPlacement, "options">;
  theme: Pick<WindowTheme, "backgroundColor" | "dark">;
  preloadPath: string;
  iconPath: string | undefined;
}): BrowserWindow {
  const window: BrowserWindowConstructorOptions = {
    ...options.placement.options,
    ...productWindowChrome(process.platform, options.theme.dark),
    ...linuxWindowIcon(process.platform, options.iconPath),
    show: false,
    title: "CompozyOS",
    backgroundColor: options.theme.backgroundColor("chrome"),
    autoHideMenuBar: true,
    webPreferences: {
      preload: options.preloadPath,
      contextIsolation: true,
      sandbox: true,
      nodeIntegration: false,
      webviewTag: true,
      devTools: true,
      // A hidden or occluded window must not burn renderer CPU. Nothing in the
      // renderer needs full-rate timers in the background: live session streams
      // close while the document is hidden, SSE delivery is not timer-driven,
      // and the bell's hidden 30s poll tolerates throttled wake-ups.
      backgroundThrottling: true,
    },
  };
  return new BrowserWindow(window);
}

/** Loads `url`. Electron resolves a load that the runtime answered with an error status. */
export async function loadShellPage(view: ProductView, url: string): Promise<void> {
  await view.window.loadURL(url, SHELL_LOAD_OPTIONS);
  if (view.routes.document === "failed") {
    throw new Error("The runtime answered the product page with an error status.");
  }
}

/** Loads the first page of a hidden window, which nobody can see fail. So the load has a deadline. */
export async function loadFirstPage(view: ProductView, url: string): Promise<void> {
  const deadline = Promise.withResolvers<never>();
  const timer = setTimeout(
    () => deadline.reject(new ProductLoadError("timeout")),
    LOAD_DEADLINE_MS
  );
  try {
    await Promise.race([loadShellPage(view, url), deadline.promise]);
  } finally {
    clearTimeout(timer);
  }
}
