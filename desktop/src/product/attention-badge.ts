import type { App, WebContents } from "electron";

/** Platforms where Electron draws a counter badge on the app icon: the Dock and Linux launchers. */
const BADGE_PLATFORMS = new Set<NodeJS.Platform>(["darwin", "linux"]);

/** The page that reported the count. A navigation, a renderer crash or its destruction drops it. */
export type AttentionBadgeSource = Pick<WebContents, "once" | "removeListener">;

/**
 * Mirrors the product page's open attention count onto the app icon. The renderer owns the
 * count; the shell only shows it. The badge shows the count only while the shell shows a live
 * product page, so a runtime disconnect clears it and a soft reconnect restores it. A reload,
 * navigation or renderer crash of the reporting page drops the count until a live page reports.
 */
export class AttentionBadge {
  readonly #app: Pick<App, "setBadgeCount">;
  readonly #supported: boolean;
  #reported = 0;
  #live = false;
  #shown = 0;
  #source: AttentionBadgeSource | null = null;
  readonly #drop = (): void => {
    this.#unbind();
    this.#reported = 0;
    this.#apply();
  };

  constructor(app: Pick<App, "setBadgeCount">, platform: NodeJS.Platform) {
    this.#app = app;
    this.#supported = BADGE_PLATFORMS.has(platform);
  }

  /** Records the count that `source` reports and shows it while the shell is live. */
  report(count: number, source: AttentionBadgeSource): void {
    if (source !== this.#source) {
      this.#unbind();
      this.#source = source;
      source.once("did-navigate", this.#drop);
      source.once("render-process-gone", this.#drop);
      source.once("destroyed", this.#drop);
    }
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
    source.removeListener("did-navigate", this.#drop);
    source.removeListener("render-process-gone", this.#drop);
    source.removeListener("destroyed", this.#drop);
  }

  #apply(): void {
    const next = this.#live ? this.#reported : 0;
    if (!this.#supported || next === this.#shown) return;
    this.#shown = next;
    this.#app.setBadgeCount(next);
  }
}
