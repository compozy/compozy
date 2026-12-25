import { screen, type BrowserWindow, type WebContents } from "electron";

export interface PageSize {
  width: number;
  height: number;
}

interface MovedPage {
  holdSize: (size: PageSize) => void;
  freeSize: () => void;
}

/** The shell can need this time to lay out its pages at the scale of the new display. */
const settleTime = 1000;

const displayScales = () => screen.getAllDisplays().map(({ scaleFactor }) => scaleFactor);

/**
 * Keeps the size of each page while its window moves between displays with different scales.
 * Chromium gives the new scale to a page before the shell gives its new size in pixels. At twice the
 * scale, the page would have half its size for a short time and lose its scroll position.
 */
export class WindowMoves {
  readonly #pages = new Map<WebContents, { page: MovedPage; size?: PageSize }>();
  /** A display that the operator disconnects is not in the list when its window moves. */
  #scales = displayScales();
  #settle: ReturnType<typeof setTimeout> | undefined;

  constructor(window: BrowserWindow) {
    window.on("move", () => this.#moved());
    window.once("closed", () => clearTimeout(this.#settle));
  }

  watch(contents: WebContents, page: MovedPage): void {
    this.#pages.set(contents, { page });
    contents.once("destroyed", () => this.#pages.delete(contents));
  }

  /** The shell reports the size of the page in the window, in pixels that ignore the scale. */
  place(contents: WebContents, size: PageSize): void {
    const entry = this.#pages.get(contents);
    if (!entry) return;
    entry.size = size;
    if (this.#settle) entry.page.holdSize(size);
  }

  #moved(): void {
    if (!this.#settle) {
      const before = this.#scales;
      this.#scales = displayScales();
      if (new Set([...before, ...this.#scales]).size < 2) return;
      // The new scale goes to the shell first, so this command gets to the page before it.
      for (const { page, size } of this.#pages.values()) if (size) page.holdSize(size);
    }
    clearTimeout(this.#settle);
    this.#settle = setTimeout(() => {
      this.#settle = undefined;
      for (const { page } of this.#pages.values()) page.freeSize();
    }, settleTime);
  }
}

const windows = new WeakMap<BrowserWindow, WindowMoves>();

/** The relay connects again, and its window can move at that time. */
export function windowMoves(window: BrowserWindow): WindowMoves {
  let current = windows.get(window);
  if (!current) {
    current = new WindowMoves(window);
    windows.set(window, current);
  }
  return current;
}
