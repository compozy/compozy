import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

import type { Page } from "@playwright/test";

import { repoRoot } from "./browser-steps";

const root = path.join(repoRoot, "packages/i18n/messages");

interface Message {
  key: string;
  en: string;
  pt: string;
}

const read = (catalog: string, locale: string) =>
  JSON.parse(readFileSync(path.join(root, catalog, `${locale}.json`), "utf8")) as Record<
    string,
    unknown
  >;

// The site, the documentation and the desktop shell are not on these screens.
const messages = readdirSync(root)
  .filter(catalog => !/^(?:site|docs|native|desktop)/.test(catalog))
  .flatMap((catalog): Message[] => {
    const pt = read(catalog, "pt-BR");
    return Object.entries(read(catalog, "en")).flatMap(([key, en]) => {
      const translated = pt[key];
      return typeof en === "string" && typeof translated === "string"
        ? [{ key: `${catalog}/${key}`, en, pt: translated }]
        : [];
    });
  });
const byKey = new Map(messages.map(message => [message.key, message]));

/** The Portuguese text of one message, as the operator reads it. */
export function pt(key: string, values: Record<string, string | number> = {}): string {
  const message = byKey.get(key);
  if (!message) throw new Error(`The catalogs have no message ${key}.`);
  return message.pt.replace(/\{(\w+)\}/g, (_, name: string) => String(values[name]));
}

/** Matches the message with any values. A message with almost no words of its own matches nothing. */
function matcher(text: string): RegExp | undefined {
  const own = text.replace(/\{\w+\}/g, "").replace(/[^\p{L}]/gu, "");
  if (own.length < (text.includes("{") ? 3 : 2)) return undefined;
  const source = text
    .trim()
    .split(/\{\w+\}/)
    .map(part => part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
    .join(".+");
  return new RegExp(`^${source}$`, "u");
}

const matchers = messages.map(({ key, en, pt: translated }) => ({
  key,
  pt: matcher(translated),
  en: en === translated ? undefined : matcher(en),
}));

interface ScreenText {
  text: string;
  clipped: boolean;
}

/** The tab of a window cuts a long session name in each language. */
const cutByDesign = new Set(["shell_apps/shell_apps_browser_of_session"]);

/** Each text on screen and each accessible name, and if something cuts it. */
const screenTexts = (page: Page) =>
  page.evaluate(() => {
    const found: { text: string; clipped: boolean }[] = [];
    const shown = (element: Element) =>
      element.checkVisibility({ opacityProperty: true, visibilityProperty: true });
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const node = walker.currentNode;
      const text = node.textContent?.trim().replace(/\s+/g, " ");
      const parent = node.parentElement;
      if (!text || !parent || parent.closest("script, style") || !shown(parent)) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const box = range.getBoundingClientRect();
      if (box.width === 0 || box.bottom < 0 || box.top > innerHeight) continue;
      let clipped = false;
      let hidden = false;
      let scrolls = false;
      for (let at: Element | null = parent; at && at !== document.body; at = at.parentElement) {
        const { overflowX, overflowY } = getComputedStyle(at);
        if (overflowX === "visible" && overflowY === "visible") continue;
        const area = at.getBoundingClientRect();
        // A text for screen readers has an area of one pixel.
        if (area.width <= 1 || area.height <= 1) hidden = true;
        if (/auto|scroll/.test(overflowX + overflowY)) {
          // The operator can scroll to this text. Out of the area, it is not on screen now.
          if (box.bottom <= area.top || box.top >= area.bottom) hidden = true;
          if (box.right <= area.left || box.left >= area.right) hidden = true;
          scrolls = true;
        } else if (!scrolls) {
          if (box.right > area.right + 1 || box.left < area.left - 1) clipped = true;
          if (box.bottom > area.bottom + 2 || box.top < area.top - 2) clipped = true;
        }
      }
      if (!scrolls && (box.right > innerWidth + 1 || box.left < -1)) clipped = true;
      if (!hidden) found.push({ text, clipped });
    }
    for (const element of document.querySelectorAll("[aria-label], [placeholder], [title]")) {
      if (!shown(element)) continue;
      for (const name of ["aria-label", "placeholder", "title"]) {
        const text = element.getAttribute(name)?.trim();
        if (text) found.push({ text, clipped: false });
      }
    }
    return found;
  });

/**
 * Compares the screen with the catalogs. It fails with the key of each English text and of each
 * text that something cuts. Names of pages, sessions and agents are not in the catalogs.
 */
export async function expectPortuguese(page: Page): Promise<void> {
  const texts: ScreenText[] = await screenTexts(page);
  const problems = new Set<string>();
  for (const { text, clipped } of texts) {
    const translated = matchers.filter(entry => entry.pt?.test(text));
    if (clipped && translated.some(({ key }) => !cutByDesign.has(key))) {
      problems.add(`Clipped "${text}": ${translated.map(({ key }) => key).join(", ")}`);
    }
    if (translated.length > 0) continue;
    const english = matchers.filter(entry => entry.en?.test(text));
    if (english.length > 0) {
      problems.add(`English "${text}": ${english.map(({ key }) => key).join(", ")}`);
    }
  }
  if (problems.size > 0) throw new Error([...problems].join("\n"));
}
