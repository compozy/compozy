import { app, type BrowserWindow } from "electron";

import type { ProductView } from "./product-view";

// A background recovery also defers maximize. An inactive first launch restores saved geometry.
export type WindowPresentation = "foreground" | "inactive" | "background" | "minimized" | "hidden";

export function recoveryPresentation(
  previous: BrowserWindow | undefined,
  fallback: WindowPresentation
): WindowPresentation {
  if (!previous || previous.isDestroyed()) return fallback;
  if (previous.isMinimized()) return "minimized";
  if (!previous.isVisible()) return "hidden";
  return previous.isFocused() ? "foreground" : "background";
}

export function presentProduct(
  view: ProductView,
  previous: ProductView | null,
  fallback: WindowPresentation
) {
  const mode = view.focusOnLoad ? "foreground" : recoveryPresentation(previous?.window, fallback);
  view.focusOnLoad = false;
  const restore = () => view.placement.restore(view.window);
  // Maximize and full screen can activate a hidden window before the operator requests it.
  if (mode === "foreground" || mode === "inactive") restore();
  else view.window.once("focus", restore);
  presentWindow(view.window, mode);
}

/** A reconnect can block the main process on a prompt in a hidden or minimized window. */
export function prepareUnloadPrompt(window: BrowserWindow) {
  if (window.isMinimized()) window.restore();
  if (!window.isVisible() || !window.isFocused()) presentWindow(window, "foreground");
}

export function requestProductFocus(view: ProductView | null): boolean {
  if (!view || view.window.isDestroyed()) return false;
  if (!view.ready) {
    view.focusOnLoad = true;
    return false;
  }
  focusProduct(view.window);
  return true;
}

export function focusProduct(window: BrowserWindow) {
  if (!window.isMinimized()) return presentWindow(window, "foreground");
  window.once("restore", () => presentWindow(window, "foreground"));
  window.restore();
}

export function presentWindow(window: BrowserWindow, presentation: WindowPresentation): void {
  if (presentation === "hidden") return;
  if (presentation === "minimized") {
    window.showInactive();
    window.minimize();
    return;
  }
  if (presentation === "inactive" || presentation === "background") {
    window.showInactive();
    return;
  }
  window.show();
  app.focus({ steal: true });
  window.moveTop();
  window.focus();
}
