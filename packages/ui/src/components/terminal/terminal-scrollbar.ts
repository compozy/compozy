import type { Terminal } from "@xterm/xterm";

/** How long the bar stays after the last scroll. */
export const TERMINAL_SCROLLBAR_HIDE_MS = 700;

/**
 * An overlay pill inside the right-hand padding.
 *
 * The emulator draws a square 14px bar and keeps it on screen for as long as the
 * pointer rests over the grid. Its stylesheet and the theme rule it injects are
 * both outside every cascade layer, so each utility here has to be important.
 */
export const TERMINAL_SCROLLBAR_CLASS = [
  // The emulator's `invisible` class collides with the utility of the same name,
  // which would cut the fade short.
  "[&_.scrollbar]:visible!",
  "[&_.scrollbar]:opacity-0!",
  "[&_.scrollbar]:transition-opacity!",
  "[&_.scrollbar]:duration-[160ms]!",
  "[&_.scrollbar]:ease-out!",
  "motion-reduce:[&_.scrollbar]:transition-none!",
  "data-[scrolling]:[&_.scrollbar]:opacity-100!",
  "[&_.scrollbar:hover]:opacity-100!",
  "[&_.scrollbar:has(.active)]:opacity-100!",
  "[&_.scrollbar>.slider]:box-border!",
  "[&_.scrollbar>.slider]:rounded-full!",
  "[&_.scrollbar>.slider]:border-3!",
  "[&_.scrollbar>.slider]:border-solid!",
  "[&_.scrollbar>.slider]:border-transparent!",
  "[&_.scrollbar>.slider]:bg-clip-padding!",
].join(" ");

/**
 * Marks the view as scrolling while a person moves through the scrollback.
 *
 * Output that only follows the bottom is not scrolling: a busy server would
 * otherwise keep the bar on screen for as long as it prints.
 */
export function observeTerminalScrollbar(container: HTMLElement, terminal: Terminal): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let line = terminal.buffer.active.viewportY;
  let following = line >= terminal.buffer.active.baseY;

  function hide() {
    delete container.dataset.scrolling;
  }

  const subscription = terminal.onScroll(() => {
    const { baseY, viewportY } = terminal.buffer.active;
    const atBottom = viewportY >= baseY;
    const moved = viewportY !== line && !(following && atBottom);
    line = viewportY;
    following = atBottom;
    if (!moved) return;
    container.dataset.scrolling = "true";
    clearTimeout(timer);
    timer = setTimeout(hide, TERMINAL_SCROLLBAR_HIDE_MS);
  });
  return () => {
    subscription.dispose();
    clearTimeout(timer);
    hide();
  };
}
