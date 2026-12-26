import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import type { App, BrowserWindow, nativeImage, WebContents } from "electron";

import type { CloseBehavior } from "./product-contract";
import { attentionOverlay } from "./attention-overlay";

/** Platforms where Electron draws a counter badge on the app icon: the Dock and Linux launchers. */
const BADGE_PLATFORMS = new Set<NodeJS.Platform>(["darwin", "linux"]);

/** The page that reported the count. A navigation, a renderer crash or its destruction drops it. */
interface AttentionBadgeSource {
  readonly window: BrowserWindow;
  readonly page: WebContents;
}

/** The text that a screen reader gets with the overlay. */
export function attentionText(count: number): string {
  const locale = getLocale();
  return count === 1
    ? m.desktop_menu_attention_one({}, { locale })
    : m.desktop_menu_attention_count(
        { count: new Intl.NumberFormat(locale).format(count) },
        { locale }
      );
}

/**
 * Mirrors the product page's open attention count onto the app icon. The renderer owns the
 * count; the shell only shows it. The badge shows the count only while the shell shows a live
 * product page, so a runtime disconnect clears it and a soft reconnect restores it. A reload,
 * navigation or renderer crash of the reporting page drops the count until a live page reports.
 *
 * Windows has no badge for an app. There, the taskbar button of the window has an overlay icon.
 */
export class AttentionBadge {
  readonly #app: Pick<App, "setBadgeCount">;
  readonly #platform: NodeJS.Platform;
  readonly #images: Pick<typeof nativeImage, "createFromBitmap">;
  #reported = 0;
  #working = false;
  #behavior: CloseBehavior = "quit";
  readonly #tray: ((count: number, working: boolean, behavior: CloseBehavior) => void) | undefined;
  #live = false;
  #shown = 0;
  #source: AttentionBadgeSource | null = null;
  readonly #drop = (): void => {
    this.#reported = 0;
    this.#working = false;
    this.#behavior = "quit";
    this.#apply();
    this.#unbind();
  };
  /**
   * Windows ignores an overlay until the taskbar has the button of the window, and it gives no
   * error. The button exists when the operator leaves the window, and that is when the overlay
   * becomes useful.
   */
  readonly #redraw = (): void => {
    if (this.#shown > 0) this.#drawOverlay();
  };

  constructor(
    app: Pick<App, "setBadgeCount">,
    platform: NodeJS.Platform,
    images: Pick<typeof nativeImage, "createFromBitmap">,
    tray?: (count: number, working: boolean, behavior: CloseBehavior) => void
  ) {
    this.#tray = tray;
    this.#app = app;
    this.#platform = platform;
    this.#images = images;
  }

  /** Records the count that the page of `window` reports and shows it while the shell is live. */
  report(
    count: number,
    window: BrowserWindow,
    working = false,
    behavior: CloseBehavior = "quit"
  ): void {
    const page = window.webContents;
    if (page !== this.#source?.page) {
      // The count of an earlier page ends, and also the overlay on its window.
      this.#drop();
      this.#source = { window, page };
      page.once("did-navigate", this.#drop);
      page.once("render-process-gone", this.#drop);
      page.once("destroyed", this.#drop);
      if (this.#platform === "win32") window.on("blur", this.#redraw);
    }
    this.#working = working;
    this.#behavior = behavior;
    this.#reported = count;
    this.#apply();
  }

  /** Follows the shell state: only a live product page shows the badge. */
  follow(state: string): void {
    this.#live = state === "product";
    this.#apply();
  }

  /** Drops the count and hides the badge, as on quit. */
  clear(): void {
    this.#drop();
  }

  #unbind(): void {
    const source = this.#source;
    if (!source) return;
    this.#source = null;
    source.page.removeListener("did-navigate", this.#drop);
    source.page.removeListener("render-process-gone", this.#drop);
    source.page.removeListener("destroyed", this.#drop);
    source.window.removeListener("blur", this.#redraw);
  }

  #apply(): void {
    const next = this.#live ? this.#reported : 0;
    this.#tray?.(next, this.#live && this.#working, this.#live ? this.#behavior : "quit");
    if (next === this.#shown) return;
    this.#shown = next;
    if (BADGE_PLATFORMS.has(this.#platform)) this.#app.setBadgeCount(next);
    if (this.#platform === "win32") this.#drawOverlay();
  }

  #drawOverlay(): void {
    const window = this.#source?.window;
    if (!window || window.isDestroyed()) return;
    const count = this.#shown;
    if (count === 0) {
      window.setOverlayIcon(null, "");
      return;
    }
    const { pixels, width, height } = attentionOverlay(count);
    const icon = this.#images.createFromBitmap(pixels, { width, height });
    window.setOverlayIcon(icon, attentionText(count));
  }
}
