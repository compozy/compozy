import { screen, type BrowserWindow } from "electron";
import { placeWindow } from "./display-policy";
import type { PersistedWindowState } from "./window-state-policy";

function placement(state: PersistedWindowState | null) {
  return placeWindow(state, screen.getAllDisplays(), screen.getPrimaryDisplay());
}

function capture(window: BrowserWindow) {
  const bounds = window.getNormalBounds();
  const display = screen.getDisplayMatching(bounds);
  return {
    ...bounds,
    display_id: display.id,
    scale_factor: display.scaleFactor,
    maximized: window.isMaximized(),
    fullscreen: window.isFullScreen(),
  };
}

export class WindowPlacement {
  readonly #initial: ReturnType<typeof placement>;
  #preferred: PersistedWindowState | null;
  #restored = false;
  #resumeAt = 0;
  constructor(saved: PersistedWindowState | null) {
    this.#preferred = saved;
    this.#initial = placement(saved);
  }

  get options() {
    const { bounds, minWidth, minHeight } = this.#initial;
    return { ...bounds, minWidth, minHeight };
  }

  /**
   * Restores maximize and full screen when the first page is ready. Both show a hidden window, so
   * an earlier call puts an empty window on the screen.
   */
  restore(window: BrowserWindow) {
    this.#restored = true;
    if (this.#initial.maximized) window.maximize();
    if (this.#initial.fullscreen) window.setFullScreen(true);
  }

  /** The placement to save. `null` before the restore and while the displays change. */
  snapshot(window: BrowserWindow) {
    if (!this.#restored || Date.now() < this.#resumeAt) return null;
    this.#preferred = capture(window);
    return this.#preferred;
  }

  track(window: BrowserWindow, save: () => void) {
    this.#preferred ??= capture(window);
    let timer: ReturnType<typeof setTimeout> | undefined;
    const changed = () => {
      this.#resumeAt = Date.now() + 1000;
      clearTimeout(timer);
      timer = setTimeout(() => {
        if (window.isDestroyed()) return;
        const next = placement(this.#preferred);
        window.setMinimumSize(next.minWidth, next.minHeight);
        if (!window.isFullScreen() && !window.isMaximized()) window.setBounds(next.bounds);
      }, 250);
    };
    const schedule = () => {
      if (Date.now() >= this.#resumeAt) save();
    };
    window.on("move", schedule);
    window.on("resize", schedule);
    window.on("maximize", schedule);
    window.on("unmaximize", schedule);
    window.on("enter-full-screen", schedule);
    window.on("leave-full-screen", schedule);
    screen.on("display-added", changed);
    screen.on("display-removed", changed);
    screen.on("display-metrics-changed", changed);
    window.once("closed", () => {
      clearTimeout(timer);
      screen.off("display-added", changed);
      screen.off("display-removed", changed);
      screen.off("display-metrics-changed", changed);
    });
  }
}
