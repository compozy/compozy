import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { locales } from "../src/locales.ts";
import { byLocale, readDomain } from "./catalog.ts";

// Extensions ship their own JSON. Check them in preflight without importing them into the app.
export function validateExtensionCatalogs(extensions: string) {
  const files = locales.map(locale => locale + ".json").sort();
  let count = 0;
  for (const extension of readdirSync(extensions, { withFileTypes: true })) {
    if (!extension.isDirectory()) continue;
    const root = join(extensions, extension.name, "messages");
    if (!existsSync(root)) continue;
    const domains = readdirSync(root, { withFileTypes: true });
    if (!domains.length) throw new Error(`Supply a message domain in ${root}.`);
    for (const domain of domains) {
      const path = join(root, domain.name);
      if (!domain.isDirectory()) throw new Error(`Use a domain directory for ${path}.`);
      const actual = readdirSync(path).sort();
      if (actual.length !== files.length || files.some((file, index) => actual[index] !== file)) {
        throw new Error(`Supply exactly ${files.join(", ")} in ${path}.`);
      }
      const sources = byLocale(locale => readFileSync(join(path, locale + ".json"), "utf8"));
      try {
        count += readDomain(domain.name, sources).length;
      } catch (cause) {
        throw new Error(`Invalid catalog in ${path}.`, { cause });
      }
    }
  }
  return count;
}

if (import.meta.url === pathToFileURL(process.argv[1]!).href) {
  const root = fileURLToPath(new URL("../../../extensions/", import.meta.url));
  console.log(`Validated ${validateExtensionCatalogs(root)} extension messages.`);
}
