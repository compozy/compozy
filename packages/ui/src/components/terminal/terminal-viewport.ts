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

  const observer = view?.ResizeObserver
    ? new view.ResizeObserver(() => {
        if (frame !== undefined) return;
        frame = view.requestAnimationFrame(() => {
          frame = undefined;
          refresh();
        });
      })
    : undefined;
  observer?.observe(container);
  document.addEventListener("visibilitychange", onVisibility);
  return {
    refresh,
    dispose() {
      observer?.disconnect();
      if (frame !== undefined) view?.cancelAnimationFrame(frame);
      document.removeEventListener("visibilitychange", onVisibility);
    },
  };
}
