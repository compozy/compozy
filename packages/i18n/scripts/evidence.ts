import assert from "node:assert/strict";
import {
  appendFileSync,
  cpSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { baseLocale, locales, type Locale } from "../src/locales.ts";
import { byLocale, readDomain } from "./catalog.ts";
import { generate } from "./generate.ts";

const root = fileURLToPath(new URL("../", import.meta.url));
const generated = join(root, "generated");
const source = join(root, "messages");
const evidence = join(root, "../../web/.artifacts");
const loadModule = createRequire(import.meta.url);
type Message = (inputs: Record<string, string>, options: { locale: Locale }) => string;

function read(path: string) {
  return readFileSync(path, "utf8");
}

function render(module: string, key: string, locale: Locale, template: string, names: string[]) {
  const inputs = Object.fromEntries(names.map(name => [name, "Üser · {" + name + "} $& /path"]));
  const expected = template.replace(/\{(\w+)\}/g, (_, name) => inputs[name]!);
  const message: Message = loadModule(module)[key];
  assert.equal(typeof message, "function", `Missing export ${key}.`);
  assert.equal(message(inputs, { locale }), expected, `Incorrect message ${key} in ${locale}.`);
}

// Expand only literal segments. Interpolated data must retain its original bytes.
function pseudo(text: string) {
  return (
    "⟦" +
    text.replace(/\{\w+\}|[a-z]+/gi, part =>
      part.startsWith("{") ? part : part.replace(/[aeiou]/gi, vowel => vowel + "̈" + vowel)
    ) +
    "⟧"
  );
}

async function measure(temp: string) {
  const messages = join(temp, "messages");
  const out = join(temp, "generated");
  cpSync(source, messages, { recursive: true });
  const cold = await generate(messages, out);
  assert.equal(cold.compiled.length + cold.nativeDomains.length, cold.domains);
  const warm = await generate(messages, cold.out);
  assert.deepEqual(warm.compiled, []);
  assert.equal(warm.phases.importMs, 0);
  assert.equal(warm.compiledBytes, 0);
  assert.equal(readdirSync(out).filter(file => file.endsWith(".js")).length, cold.compiled.length);

  // Change one real domain in the scratch copy. The production output stays untouched.
  const target = "runtime_language";
  const path = join(messages, target, baseLocale + ".json");
  const values: Record<string, string> = JSON.parse(read(path));
  for (const key of Object.keys(values)) values[key] = pseudo(values[key]!);
  writeFileSync(path, JSON.stringify(values));
  const edit = await generate(messages, warm.out);
  assert.deepEqual(edit.compiled, [target]);

  let rendered = 0;
  let pseudoMessages = 0;
  let generatedBytes = 0;
  const files = locales.map(locale => locale + ".json").sort();
  for (const domain of [...cold.compiled, ...cold.nativeDomains]) {
    assert.deepEqual(
      readdirSync(join(source, domain))
        .filter(file => file.endsWith(".json"))
        .sort(),
      files,
      domain
    );
    const sources = byLocale(locale => read(join(source, domain, locale + ".json")));
    const module = join(generated, domain + ".js");
    const entries = readDomain(domain, sources);
    const expanded = Object.fromEntries(
      entries.map(entry => [entry.key, pseudo(entry.messages[baseLocale])])
    );
    // Check input parity for the expanded catalog against every real locale.
    readDomain(domain, { ...sources, [baseLocale]: JSON.stringify(expanded) });
    pseudoMessages += entries.length;
    if (domain.startsWith("native_")) continue;
    generatedBytes += Buffer.byteLength(read(module));
    for (const entry of entries) {
      for (const locale of locales) {
        render(module, entry.key, locale, entry.messages[locale], entry.names);
        rendered++;
      }
      if (domain === target) {
        render(join(out, domain + ".js"), entry.key, baseLocale, expanded[entry.key]!, entry.names);
      }
    }
  }
  const bundle = JSON.parse(read(join(evidence, "i18n-bundle.json")));
  assert.ok(
    bundle.transforms > 0 && bundle.transforms <= cold.compiled.length,
    "Generate at most one client module per domain."
  );
  const metrics = {
    domains: cold.domains,
    nativeDomains: cold.nativeDomains.length,
    messages: cold.messages,
    rendered,
    pseudoMessages,
    generatedBytes,
    catalogBytes: cold.catalogBytes,
    coldCompiledBytes: cold.compiledBytes,
    coldReadAndValidateMs: cold.phases.readAndValidateMs,
    coldImportMs: cold.phases.importMs,
    coldCompileMs: cold.phases.compileMs,
    coldWriteMs: cold.phases.writeMs,
    coldMs: cold.milliseconds,
    warmMs: warm.milliseconds,
    editMs: edit.milliseconds,
    coldCompiled: cold.compiled.length,
    warmCompiled: warm.compiled.length,
    editCompiled: edit.compiled,
    clientTransforms: bundle.transforms,
    startupBytes: bundle.startupBytes,
    startupGzipBytes: bundle.startupGzipBytes,
    shellBytes: bundle.shellBytes,
    shellGzipBytes: bundle.shellGzipBytes,
    shellFiles: bundle.shellFiles,
  };
  writeFileSync(join(evidence, "i18n-generation.json"), JSON.stringify(metrics, null, 2));
  const summary =
    [
      "### Paraglide",
      "| Metric | Value |",
      "| --- | --- |",
      ...Object.entries(metrics).map(([key, value]) => `| ${key} | ${value} |`),
    ].join("\n") + "\n";
  console.log(summary);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary);
}

const scratch = join(root, ".tmp");
mkdirSync(scratch, { recursive: true });
const temp = mkdtempSync(join(scratch, "evidence-"));
try {
  await measure(temp);
} finally {
  rmSync(temp, { recursive: true, force: true });
}
