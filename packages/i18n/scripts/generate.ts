import { createHash, randomUUID } from "node:crypto";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  renameSync,
  unlinkSync,
  watch,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { baseLocale, locales } from "../src/locales.ts";
import { byLocale, compileDomain, readDomain } from "./catalog.ts";

const root = fileURLToPath(new URL("../", import.meta.url));

function digest(...inputs: string[]) {
  return createHash("sha256").update(inputs.join("\0")).digest("hex");
}

function read(path: string) {
  return readFileSync(path, "utf8");
}

function publish(path: string, source: string) {
  if (existsSync(path) && read(path) === source) return;
  const temp = path + "." + randomUUID();
  writeFileSync(temp, source);
  renameSync(temp, path);
}

export async function generate(messages = join(root, "messages"), out = join(root, "generated")) {
  const started = performance.now();
  let catalogBytes = 0;
  const compiler = digest(
    read(join(root, "package.json")),
    read(join(root, "src/locales.ts")),
    read(join(root, "scripts/catalog.ts")),
    read(join(root, "scripts/generate.ts"))
  );
  const domains = readdirSync(messages, { withFileTypes: true })
    .filter(entry => entry.isDirectory())
    .map(entry => entry.name)
    .sort();
  if (!domains.length) throw new Error("Supply at least one message domain.");
  mkdirSync(out, { recursive: true });
  const outputs = new Set<string>();
  const pending: {
    domain: string;
    entries: ReturnType<typeof readDomain>;
    input: string;
    js: string;
    types: string;
    stamp: string;
  }[] = [];
  const owners = new Map<string, string>();
  for (const domain of domains) {
    const sources = byLocale(locale => read(join(messages, domain, locale + ".json")));
    for (const locale of locales) catalogBytes += Buffer.byteLength(sources[locale]);
    const [js, types, stamp] = [".js", ".d.ts", ".digest"].map(suffix => {
      outputs.add(domain + suffix);
      return join(out, domain + suffix);
    }) as [string, string, string];
    const input = digest(compiler, domain, ...locales.map(locale => sources[locale]));
    const cached =
      existsSync(stamp) &&
      existsSync(js) &&
      existsSync(types) &&
      read(stamp) === digest(input, read(js), read(types));
    const entries = cached ? undefined : readDomain(domain, sources);
    // The output digest covers all locales. A hit needs only the keys for cross-domain collisions.
    const keys = entries?.map(entry => entry.key) ?? Object.keys(JSON.parse(sources[baseLocale]));
    for (const key of keys) {
      if (owners.has(key))
        throw new Error(`Duplicate message ${key} in ${owners.get(key)} and ${domain}.`);
      owners.set(key, domain);
    }
    if (entries) pending.push({ domain, entries, input, js, types, stamp });
  }

  // Validate the complete input before publishing. Compile one domain at a time to bound memory.
  const validated = performance.now();
  let importMs = 0;
  let compileMs = 0;
  let writeMs = 0;
  let compiledBytes = 0;
  if (pending.length) {
    const { compilePattern } = await import("@inlang/paraglide-js");
    importMs = performance.now() - validated;
    for (const { entries, js, types, stamp, input } of pending) {
      const before = performance.now();
      const result = compileDomain(entries, compilePattern);
      const compiled = performance.now();
      compileMs += compiled - before;
      publish(js, result.js);
      publish(types, result.types);
      publish(stamp, digest(input, result.js, result.types));
      writeMs += performance.now() - compiled;
      compiledBytes += Buffer.byteLength(result.js) + Buffer.byteLength(result.types);
    }
  }
  for (const file of readdirSync(out)) {
    if (/\.(?:js|d\.ts|digest)$/.test(file) && !outputs.has(file)) unlinkSync(join(out, file));
  }
  return {
    out,
    domains: domains.length,
    messages: owners.size,
    catalogBytes,
    compiledBytes,
    phases: {
      readAndValidateMs: Math.round(validated - started),
      importMs: Math.round(importMs),
      compileMs: Math.round(compileMs),
      writeMs: Math.round(writeMs),
    },
    compiled: pending.map(item => item.domain),
    milliseconds: Math.round(performance.now() - started),
  };
}

if (import.meta.url === pathToFileURL(process.argv[1]!).href) {
  const prepared =
    process.env.TURBO_HASH && existsSync(join(root, "generated", "runtime_language.js"));
  if (process.argv.includes("--ensure") && prepared) process.exit(0);
  const result = await generate();
  console.log(
    `Paraglide compiled ${result.compiled.length}/${result.domains} domains (${result.messages} messages) in ${result.milliseconds} ms.`
  );
  if (process.env.CI && result.compiled.length) {
    console.log(
      "Paraglide generation",
      JSON.stringify({
        ...result.phases,
        catalogBytes: result.catalogBytes,
        compiledBytes: result.compiledBytes,
      })
    );
  }
  if (process.argv.includes("--watch")) {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let queue = Promise.resolve();
    watch(join(root, "messages"), { recursive: true }, () => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        queue = queue.then(async () => {
          try {
            await generate();
          } catch (error) {
            console.error(error);
          }
        });
      }, 80);
    });
  }
}
