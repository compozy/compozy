import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { locales } from "../src/locales.ts";
import { byLocale, readDomain } from "./catalog.ts";
import { assertWording, wordingProblems } from "./terms.ts";

/** Reads each domain directory of one catalog root. */
function readCatalogs(root: string) {
  const files = locales.map(locale => locale + ".json").sort();
  const domains = readdirSync(root, { withFileTypes: true });
  if (!domains.length) throw new Error(`Supply a message domain in ${root}.`);
  return domains.flatMap(domain => {
    const path = join(root, domain.name);
    if (!domain.isDirectory()) throw new Error(`Use a domain directory for ${path}.`);
    const actual = readdirSync(path).sort();
    if (actual.length !== files.length || files.some((file, index) => actual[index] !== file)) {
      throw new Error(`Supply exactly ${files.join(", ")} in ${path}.`);
    }
    const sources = byLocale(locale => readFileSync(join(path, locale + ".json"), "utf8"));
    try {
      return readDomain(domain.name, sources);
    } catch (cause) {
      throw new Error(`Invalid catalog in ${path}.`, { cause });
    }
  });
}

// Extensions ship their own JSON. Check them in preflight without importing them into the app.
export function validateExtensionCatalogs(extensions: string) {
  let count = 0;
  const problems: string[] = [];
  for (const extension of readdirSync(extensions, { withFileTypes: true })) {
    if (!extension.isDirectory()) continue;
    const root = join(extensions, extension.name, "messages");
    if (!existsSync(root)) continue;
    const entries = readCatalogs(root);
    count += entries.length;
    problems.push(...wordingProblems(entries).map(problem => `${extension.name}: ${problem}`));
  }
  assertWording(problems);
  return count;
}

if (import.meta.url === pathToFileURL(process.argv[1]!).href) {
  const root = fileURLToPath(new URL("../../../extensions/", import.meta.url));
  console.log(`Validated ${validateExtensionCatalogs(root)} extension messages.`);
  // A change without a web lane does not run the generator, so preflight reads its catalogs too.
  const shared = readCatalogs(fileURLToPath(new URL("../messages/", import.meta.url)));
  assertWording(wordingProblems(shared));
  console.log(`Validated ${shared.length} shared messages.`);
}
