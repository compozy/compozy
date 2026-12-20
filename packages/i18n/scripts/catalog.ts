import type { compilePattern } from "@inlang/paraglide-js";

import { baseLocale, locales, type Locale } from "../src/locales.ts";

export function byLocale<T>(create: (locale: Locale) => T): Record<Locale, T> {
  return Object.fromEntries(locales.map(locale => [locale, create(locale)])) as Record<Locale, T>;
}

type Pattern = Parameters<typeof compilePattern>[0]["pattern"];

const placeholder = /\{([a-zA-Z_][a-zA-Z0-9_]*)\}/g;

function parseCatalog(domain: string, locale: string, source: string): Record<string, string> {
  const path = `messages/${domain}/${locale}.json`;
  let values;
  try {
    values = JSON.parse(source);
  } catch (cause) {
    throw new Error(`Invalid JSON in ${path}.`, { cause });
  }
  if (
    !values ||
    typeof values !== "object" ||
    Array.isArray(values) ||
    !Object.keys(values).length
  ) {
    throw new Error(`${path} must contain a nonempty object.`);
  }
  for (const [key, value] of Object.entries(values)) {
    if (!key.startsWith(domain + "_") || !/^[a-z][a-z0-9_]*[a-z0-9]$/.test(key)) {
      throw new Error(
        `Use a lowercase key with the prefix ${domain}_ in ${path}. Invalid key: ${key}.`
      );
    }
    if (typeof value !== "string" || !value.trim()) {
      throw new Error(`Supply a message for ${key} in ${path}.`);
    }
    if (/[{}]/.test(value.replace(placeholder, ""))) {
      throw new Error(`Use {name} for each input in ${path} (${key}).`);
    }
  }
  // Count string tokens after validation. Each flat entry has exactly one key and one value.
  if (source.match(/"(?:[^"\\]|\\.)*"/g)?.length !== Object.keys(values).length * 2) {
    throw new Error(`Remove duplicate keys from ${path}.`);
  }
  return values;
}

function inputs(value: string): string[] {
  return [...new Set(Array.from(value.matchAll(placeholder), match => match[1]!))].sort();
}

export function readDomain(domain: string, sources: Record<Locale, string>) {
  if (!/^[a-z][a-z0-9_]*$/.test(domain)) throw new Error(`Invalid message domain: ${domain}.`);
  const catalogs = byLocale(locale => parseCatalog(domain, locale, sources[locale]));
  const keys = new Set(locales.flatMap(locale => Object.keys(catalogs[locale])));
  return Array.from(keys)
    .sort()
    .map(key => {
      const messages = byLocale(locale => {
        const value = catalogs[locale][key];
        if (!value) throw new Error(`Add ${key} to messages/${domain}/${locale}.json.`);
        return value;
      });
      const names = inputs(messages[baseLocale]);
      for (const locale of locales.slice(1)) {
        if (names.join(",") !== inputs(messages[locale]).join(",")) {
          throw new Error(`Use the same inputs for ${key} in ${baseLocale} and ${locale}.`);
        }
      }
      return { key, names, messages };
    });
}

function patternFor(text: string): Pattern {
  const pattern: Pattern = [];
  let start = 0;
  for (const match of text.matchAll(placeholder)) {
    pattern.push({ type: "text", value: text.slice(start, match.index) });
    pattern.push({ type: "expression", arg: { type: "variable-reference", name: match[1]! } });
    start = match.index! + match[0].length;
  }
  pattern.push({ type: "text", value: text.slice(start) });
  return pattern;
}

// Compile both languages offline. The flat catalog needs no project database or plugin loader.
export function compileDomain(
  messages: ReturnType<typeof readDomain>,
  compile: typeof compilePattern
) {
  const js = ['import { getLocale } from "@compozy/i18n";'];
  const types = ['import type { Locale } from "@compozy/i18n";'];
  for (const { key, names, messages: translations } of messages) {
    const declarations = names.map(name => ({ type: "input-variable" as const, name }));
    const code = byLocale(locale =>
      compile({
        declarations,
        locale,
        pattern: patternFor(translations[locale]),
      }).code.replaceAll("\r", "\\r")
    );
    const variants = locales
      .slice(1)
      .map(locale => `case ${JSON.stringify(locale)}: return ${code[locale]};`);
    js.push(
      `export function ${key}(i, options) { switch (options?.locale ?? getLocale()) { ${variants.join(" ")} default: return ${code[baseLocale]}; } }`
    );
    const inputsType = names.length
      ? `inputs: { ${names.map(name => name + ": string | number").join(", ")} }`
      : "inputs?: Record<string, never>";
    types.push(
      `export declare function ${key}(${inputsType}, options?: { locale?: Locale }): string;`
    );
  }
  return { js: js.join("\n") + "\n", types: types.join("\n") + "\n" };
}
