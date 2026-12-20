import { readFile } from "node:fs/promises";
import {
  getLocale,
  isLocalePreference,
  resolveLocale,
  setLocalePreference,
  type LocalePreference,
} from "@compozy/i18n";

import { writeFileAtomic } from "../files/atomic-write";
import type { LocaleParams } from "../product/product-contract";

/** The preference belongs to this desktop home, independent of the current loopback port. */
export class DesktopLocale {
  readonly #path: string;
  readonly #refresh: () => void;
  #preference: LocalePreference | null = null;
  #saved: LocalePreference | null = null;
  #pending = Promise.resolve();

  constructor(path: string, refresh: () => void) {
    this.#path = path;
    this.#refresh = refresh;
  }

  get preference() {
    return this.#preference;
  }

  async load(languages: readonly string[]): Promise<void> {
    try {
      const value: unknown = JSON.parse(await readFile(this.#path, "utf8"));
      if (isLocalePreference(value)) this.#preference = value;
    } catch {
      // A missing or unreadable file leaves the renderer's preference in control.
    }
    this.#saved = this.#preference;
    setLocalePreference(resolveLocale(this.#preference ?? "system", languages));
  }

  async set({ preference, locale }: LocaleParams): Promise<void> {
    this.#preference = preference;
    // The main process has no navigator. The renderer supplies the resolved language.
    if (getLocale() !== locale) {
      setLocalePreference(locale);
      this.#refresh();
    }
    const write = this.#pending.then(async () => {
      const latest = this.#preference;
      if (latest === this.#saved) return;
      await writeFileAtomic(this.#path, JSON.stringify(latest) + "\n", 0o600);
      this.#saved = latest;
    });
    this.#pending = write.catch(() => undefined);
    await write;
  }
}
