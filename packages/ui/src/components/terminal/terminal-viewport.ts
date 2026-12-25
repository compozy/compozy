import type { TerminalDimensions } from "./terminal-engine";
import type { TerminalInstance } from "./terminal-registry";

interface ViewportOptions {
  container: HTMLElement;
  instance: TerminalInstance;
  visible: () => boolean;
  blink: () => boolean;
  propose: (dimensions: TerminalDimensions) => void;
}

/** The first measurement is synchronous. Subsequent layout notifications
 * share one frame and never publish dimensions from an invisible box.
 */
export function observeTerminalViewport({
  container,
  instance,
  visible,
  blink,
  propose,
}: ViewportOptions) {
  const document = container.ownerDocument;
  const view = document.defaultView;
  let frame: number | undefined;
  let last: TerminalDimensions | undefined;
  let active = false;

  /**
   * A full-screen program owns every cell to the edge, so it gets no padding.
   * The attribute is what the padding styles key on.
   */
  function syncScreen() {
    container.dataset.screen = instance.terminal.buffer.active.type;
  }

  function schedule() {
    if (!view || frame !== undefined) return;
    frame = view.requestAnimationFrame(() => {
      frame = undefined;
      refresh();
    });
  }

  function refresh(metricsChanged = false) {
    const shown =
      visible() &&
      document.visibilityState !== "hidden" &&
      container.getClientRects().length > 0 &&
      (container.checkVisibility?.() ?? true);
    instance.terminal.options.cursorBlink = shown && blink();
    instance.renderer.setVisible(shown);
    if (!shown) {
      active = false;
      return;
    }
    if (!active && instance.terminal.rows > 0) {
      instance.terminal.refresh(0, instance.terminal.rows - 1);
    }
    syncScrollbarGutter(container, instance);
    const next = instance.fit.proposeDimensions();
    if (!next || next.cols <= 0 || next.rows <= 0) return;
    if (metricsChanged || !active || next.cols !== last?.cols || next.rows !== last?.rows) {
      last = { cols: next.cols, rows: next.rows };
      propose(last);
    }
    active = true;
  }

  function onVisibility() {
    refresh();
  }

  syncScreen();
  // Entering or leaving the alternate screen changes the padding once, and the
  // shared frame turns that change into one new fit.
  const screen = instance.terminal.buffer.onBufferChange(() => {
    syncScreen();
    schedule();
  });
  const observer = view?.ResizeObserver ? new view.ResizeObserver(schedule) : undefined;
  observer?.observe(container);
  document.addEventListener("visibilitychange", onVisibility);
  return {
    refresh,
    dispose() {
      screen.dispose();
      observer?.disconnect();
      if (frame !== undefined) view?.cancelAnimationFrame(frame);
      document.removeEventListener("visibilitychange", onVisibility);
    },
  };
}

/**
 * Gives the scrollbar the right-hand padding instead of a column of its own.
 *
 * The fit subtracts the ruler width from the row, so a gutter equal to the left
 * padding keeps both sides even and lets the bar float inside the space that is
 * already empty. Zero would mean the emulator's default gutter, hence the floor.
 */
function syncScrollbarGutter(container: HTMLElement, instance: TerminalInstance) {
  const style = container.ownerDocument.defaultView?.getComputedStyle(container);
  const inset = Number.parseFloat(style?.paddingLeft ?? "");
  const width = Math.max(1, Number.isFinite(inset) ? Math.round(inset) : 0);
  if (instance.terminal.options.overviewRuler?.width === width) return;
  instance.terminal.options.overviewRuler = { width };
}
