import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { baseLocale, locales, type Locale } from "../src/locales.ts";

/** One concept in `terms.json`. An asterisk at the end of a word or a key matches each longer one. */
interface Term {
  name: Record<Locale, string>;
  /** An English message that is only the name must use exactly the name of each language. */
  exact?: boolean;
  /** Check only messages whose English text has one of these words. */
  when?: readonly string[];
  /** Skip messages whose English text has one of these words. */
  unless?: readonly string[];
  /** Words that a message must not use for this concept. */
  avoid?: Partial<Record<Locale, readonly string[]>>;
  /** Keys that keep an avoided word or a different form of the name. */
  allow?: Partial<Record<Locale, readonly string[]>>;
}

interface Message {
  key: string;
  messages: Record<Locale, string>;
}

const root = fileURLToPath(new URL("../", import.meta.url));
const { terms }: { terms: readonly Term[] } = JSON.parse(
  readFileSync(join(root, "terms.json"), "utf8")
);

function wordPattern(words: readonly string[] | undefined): RegExp | undefined {
  if (!words?.length) return undefined;
  const parts = words.map(word => word.replace(/\*$/, "\\p{L}*"));
  return new RegExp(`(?<![\\p{L}\\p{N}_])(?:${parts.join("|")})(?![\\p{L}\\p{N}_])`, "iu");
}

const rules = terms.map(term => ({
  ...term,
  when: wordPattern(term.when),
  unless: wordPattern(term.unless),
  avoid: new Map(locales.map(locale => [locale, wordPattern(term.avoid?.[locale])])),
}));

// A message that starts or ends as a fragment of a sentence leaves this space.
const detachedPunctuation = /\s[,;:](?=\s|$)|\s\.$/;

function allows(keys: readonly string[] | undefined, key: string): boolean {
  return Boolean(
    keys?.some(item => (item.endsWith("*") ? key.startsWith(item.slice(0, -1)) : item === key))
  );
}

/** Each message that breaks a term or leaves a space before a punctuation mark. */
export function wordingProblems(entries: readonly Message[]): string[] {
  const problems: string[] = [];
  for (const { key, messages } of entries) {
    // Input names are code. Only the text around them is copy.
    const text = (locale: Locale) => messages[locale].replace(/\{\w+\}/g, "{}");
    const base = text(baseLocale);
    for (const locale of locales) {
      if (detachedPunctuation.test(text(locale))) {
        problems.push(`${key} (${locale}): remove the space before the punctuation mark.`);
      }
    }
    for (const rule of rules) {
      if (rule.unless?.test(base)) continue;
      const applies = rule.when?.test(base) ?? true;
      const exact = rule.exact && base.trim().toLowerCase() === rule.name[baseLocale].toLowerCase();
      for (const locale of locales) {
        const value = text(locale);
        const avoided = applies ? rule.avoid.get(locale)?.exec(value)?.[0] : undefined;
        const differs = exact && value.trim().toLowerCase() !== rule.name[locale].toLowerCase();
        if ((!avoided && !differs) || allows(rule.allow?.[locale], key)) continue;
        problems.push(
          `${key} (${locale}): the term is "${rule.name[locale]}"` +
            (avoided ? `, not "${avoided}".` : ".")
        );
      }
    }
  }
  return problems;
}

/** Reports every problem at one time, so one run shows the complete correction. */
export function assertWording(problems: readonly string[]) {
  if (!problems.length) return;
  throw new Error(
    `Correct these messages. packages/i18n/terms.json has the terms.\n${problems.join("\n")}`
  );
}
