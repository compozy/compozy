/**
 * Writes the SDK Reference: one `content/docs/sdk/<resource>.mdx` stub per SDK resource, the
 * section's `meta.json`, and `lib/sdk-reference-data.json` (the model the stubs render). Inputs are
 * the OpenAPI document, the SDK samples, the TypeScript and Go clients' generated sources, and the
 * TypeScript `PromptInput`.
 */
import { portugueseSdk } from "../lib/reference-locales";
import path from "node:path";
import { promises as fs } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  SDK_GENERATED_MARKER,
  buildSdkReference,
  renderResourceStub,
  renderSdkMeta,
  type OpenAPIDocument,
} from "../lib/sdk-reference-build";
import type { SDKSampleManifest } from "../lib/sdk-samples";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const SITE = path.resolve(HERE, "..");
const REPO_ROOT = path.resolve(SITE, "../..");
const OUT_DIR = path.join(SITE, "content/docs/sdk");
const DATA_FILE = path.join(SITE, "lib/sdk-reference-data.json");
const GO_CLIENT = path.join(REPO_ROOT, "sdk/go/client");
const TS_TYPES = path.join(REPO_ROOT, "sdk/client/src/generated/sdk/types.gen.ts");
const TS_SSE_TYPES = path.join(REPO_ROOT, "sdk/client/src/generated/sse/types.gen.ts");
const TS_PROMPT = path.join(REPO_ROOT, "sdk/client/src/prompt.ts");

async function readJson<T>(file: string): Promise<T> {
  return JSON.parse(await fs.readFile(file, "utf8")) as T;
}

async function readGoSource(): Promise<string> {
  const files = (await fs.readdir(GO_CLIENT))
    .filter(file => file.endsWith(".go") && !file.endsWith("_test.go"))
    .sort();
  const sources = await Promise.all(
    files.map(file => fs.readFile(path.join(GO_CLIENT, file), "utf8"))
  );
  return sources.join("\n");
}

/** Removes stubs this generator wrote earlier, so a dropped resource does not leave a page behind. */
async function cleanGenerated(output: string): Promise<void> {
  const entries = await fs.readdir(output);
  const removals: Array<Promise<void>> = [];
  const reads = entries.flatMap(entry =>
    entry.endsWith(".mdx")
      ? [fs.readFile(path.join(output, entry), "utf8").then(text => ({ entry, text }))]
      : []
  );
  for (const { entry, text } of await Promise.all(reads)) {
    if (text.includes(`_generated: ${SDK_GENERATED_MARKER}`)) {
      removals.push(fs.rm(path.join(output, entry), { force: true }));
    }
  }
  await Promise.all(removals);
}

async function main(): Promise<void> {
  const [openapi, samples, goSource, tsTypes, tsSseTypes, tsPrompt] = await Promise.all([
    readJson<OpenAPIDocument>(path.join(REPO_ROOT, "openapi/compozy.json")),
    readJson<SDKSampleManifest>(path.join(REPO_ROOT, "openapi/sdk-samples.json")),
    readGoSource(),
    fs.readFile(TS_TYPES, "utf8"),
    fs.readFile(TS_SSE_TYPES, "utf8"),
    fs.readFile(TS_PROMPT, "utf8"),
  ]);
  const reference = buildSdkReference({
    openapi,
    samples,
    goSource,
    tsTypes,
    tsSseTypes,
    tsPrompt,
  });
  for (const [locale, model, output, file] of [
    ["en", reference, OUT_DIR, DATA_FILE],
    [
      "pt-BR",
      portugueseSdk(reference),
      path.join(SITE, "content/docs-pt-BR/sdk"),
      path.join(SITE, "lib/sdk-reference-data.pt-BR.json"),
    ],
  ] as const) {
    await fs.mkdir(output, { recursive: true });
    await cleanGenerated(output);
    await Promise.all([
      ...model.resources.map(resource =>
        fs.writeFile(
          path.join(output, `${resource.slug}.mdx`),
          renderResourceStub(resource, locale),
          "utf8"
        )
      ),
      fs.writeFile(path.join(output, "meta.json"), renderSdkMeta(model, locale), "utf8"),
      fs.writeFile(file, `${JSON.stringify(model)}\n`, "utf8"),
    ]);
  }
  console.log(
    `[generate-sdk-reference] ${reference.stats.operations} operations on ${reference.stats.resources} resources`
  );
}

main().catch(error => {
  console.error("[generate-sdk-reference] failed:", error);
  process.exit(1);
});
