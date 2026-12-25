import { app, type BrowserWindow } from "electron";

import type { ProductView } from "./product-view";

export type WindowPresentation = "foreground" | "inactive" | "minimized" | "hidden";

export function recoveryPresentation(
  previous: BrowserWindow | undefined,
  fallback: WindowPresentation
): WindowPresentation {
  if (!previous || previous.isDestroyed()) return fallback;
  if (previous.isMinimized()) return "minimized";
  if (!previous.isVisible()) return "hidden";
  return previous.isFocused() ? "foreground" : "inactive";
}

export function presentProduct(
  view: ProductView,
  previous: ProductView | null,
  fallback: WindowPresentation
) {
  const mode = recoveryPresentation(previous?.window, fallback);
  const restore = () => view.placement.restore(view.window);
  // Maximize and full screen can activate a hidden window before the operator requests it.
  if (mode === "foreground" || (!previous && mode === "inactive" && fallback === "inactive"))
    restore();
  else view.window.once("focus", restore);
  presentWindow(view.window, mode);
}

export function presentWindow(window: BrowserWindow, presentation: WindowPresentation): void {
  if (presentation === "hidden") return;
  if (presentation === "minimized") {
    window.showInactive();
    window.minimize();
    return;
  }
  if (presentation === "inactive") {
    window.showInactive();
    return;
  }
  window.show();
  app.focus({ steal: true });
  window.moveTop();
  window.focus();
}
