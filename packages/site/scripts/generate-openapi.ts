import type { Locale } from "@compozy/i18n";
import { portugueseDocument, referenceLabel } from "../lib/reference-locales";
import path from "node:path";
import { promises as fs } from "node:fs";
import { fileURLToPath } from "node:url";
import { generateFiles } from "fumadocs-openapi";
import { createOpenAPI } from "fumadocs-openapi/server";
import { buildApiOperationFacts } from "../lib/api-reference-build";
import { applyApiTagSplits } from "../lib/api-tag-splits";
import { API_TAG_ICONS } from "../lib/docs-icons";
import { COMPOZY_OPENAPI_ID, COMPOZY_OPENAPI_PATH } from "../lib/openapi";
import { API_SECTIONS } from "../lib/docs-navigation";
import { readRegisteredAPIRoutes, routePattern, type APIRoute } from "../lib/registered-api-routes";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const OUT_DIR = path.resolve(HERE, "../content/docs/api");
const DATA_FILE = path.resolve(HERE, "../lib/api-reference-data.json");
const REPO_ROOT = path.resolve(HERE, "../../..");
const PRESERVE = new Set(["index.mdx"]);
const OPENAPI_METHODS = new Set(["get", "post", "patch", "put", "delete"]);

type OpenAPIDocument = {
  paths?: Record<string, Record<string, unknown>>;
};

type OpenAPIOperation = {
  tags?: string[];
  [key: string]: unknown;
};

type OpenAPIOptions = NonNullable<Parameters<typeof createOpenAPI>[0]>;
type OpenAPIInput = NonNullable<OpenAPIOptions["input"]>;
type OpenAPISchemaRecord = Exclude<OpenAPIInput, string[]>;
type OpenAPISchemaValue = OpenAPISchemaRecord[string];
type ResolveSchemaValue<T> = T extends () => infer Output ? Awaited<Output> : T;
type OpenAPISchemaOutput = ResolveSchemaValue<OpenAPISchemaValue>;
type FumadocsDocument = Exclude<OpenAPISchemaOutput, string>;

let referenceDocument: OpenAPIDocument | null = null;

async function cleanGenerated(output: string): Promise<void> {
  const entries = await fs.readdir(output);
  const removals: Array<Promise<void>> = [];
  for (const entry of entries) {
    if (entry.endsWith(".mdx") && !PRESERVE.has(entry)) {
      removals.push(fs.rm(path.join(output, entry), { force: true }));
    }
  }
  await Promise.all(removals);
}

function isCoveredByRegisteredRoute(openapiPath: string, method: string, routes: APIRoute[]) {
  const upperMethod = method.toUpperCase();
  return routes.some(
    route => route.method === upperMethod && routePattern(route.path).test(openapiPath)
  );
}

function isOpenAPIOperation(method: string, value: unknown): value is OpenAPIOperation {
  return OPENAPI_METHODS.has(method) && typeof value === "object" && value !== null;
}

function filterUnimplementedRoutes(doc: OpenAPIDocument, routes: APIRoute[]): OpenAPIDocument {
  for (const [openapiPath, pathItem] of Object.entries(doc.paths ?? {})) {
    for (const [method, operation] of Object.entries(pathItem)) {
      if (!isOpenAPIOperation(method, operation)) {
        continue;
      }
      if (!isCoveredByRegisteredRoute(openapiPath, method, routes)) {
        delete pathItem[method];
      }
    }

    const hasOperation = Object.entries(pathItem).some(([method, operation]) =>
      isOpenAPIOperation(method, operation)
    );
    if (!hasOperation) {
      delete doc.paths?.[openapiPath];
    }
  }
  return doc;
}

async function loadReferenceDocument(): Promise<OpenAPIDocument> {
  if (referenceDocument) {
    return referenceDocument;
  }
  const raw = await fs.readFile(COMPOZY_OPENAPI_PATH, "utf8");
  const routes = readRegisteredAPIRoutes(REPO_ROOT);
  referenceDocument = applyApiTagSplits(
    filterUnimplementedRoutes(JSON.parse(raw) as OpenAPIDocument, routes)
  );
  return referenceDocument;
}

async function readUsedTags(): Promise<string[]> {
  const doc = await loadReferenceDocument();
  const tags = new Set<string>();
  for (const ops of Object.values(doc.paths ?? {})) {
    for (const op of Object.values(ops)) {
      if (!isOpenAPIOperation("get", op)) continue;
      for (const tag of op.tags ?? []) tags.add(tag);
    }
  }
  return [...tags];
}

function tagSlug(tag: string): string {
  return tag.toLowerCase().replace(/\s+/g, "-");
}

function buildMetaPages(usedTagSlugs: Set<string>, locale: Locale): string[] {
  const placed = new Set<string>();
  const pages: string[] = ["index"];
  for (const section of API_SECTIONS) {
    const present = section.ids.filter(id => usedTagSlugs.has(id));
    if (present.length === 0) continue;
    pages.push(`---${locale === "en" ? section.label : referenceLabel(section.label)}---`);
    for (const id of present) {
      pages.push(id);
      placed.add(id);
    }
  }
  const trailing = [...usedTagSlugs].filter(slug => !placed.has(slug)).sort();
  if (trailing.length > 0) {
    pages.push(locale === "en" ? "---More---" : "---Mais---", ...trailing);
  }
  return pages;
}

async function writeMeta(usedTagSlugs: Set<string>, output: string, locale: Locale): Promise<void> {
  // No `"root": true`: the reference lives as a collapsed folder inside the single /docs tree (D3).
  const meta = {
    title: locale === "en" ? "API Reference" : "Referência da API",
    icon: "FileCode",
    pages: buildMetaPages(usedTagSlugs, locale),
  };
  await fs.writeFile(path.join(output, "meta.json"), `${JSON.stringify(meta, null, 4)}\n`, "utf8");
}

function iconForTitle(title: string): string | undefined {
  return API_TAG_ICONS[tagSlug(title)];
}

/** The operation facts the pages' `llms` Markdown lists, read before fumadocs touches the document. */
async function writeOperationFacts(document: OpenAPIDocument, file: string): Promise<void> {
  const facts = buildApiOperationFacts(document);
  await fs.writeFile(file, `${JSON.stringify(facts)}\n`, "utf8");
}

async function generate(
  document: OpenAPIDocument,
  locale: Locale,
  tags: Set<string>
): Promise<void> {
  const pt = locale === "pt-BR";
  const output = pt ? path.resolve(HERE, "../content/docs-pt-BR/api") : OUT_DIR;
  await fs.mkdir(output, { recursive: true });
  await cleanGenerated(output);
  await writeOperationFacts(
    document,
    pt ? path.resolve(HERE, "../lib/api-reference-data.pt-BR.json") : DATA_FILE
  );
  await generateFiles({
    input: createOpenAPI({
      input: { [COMPOZY_OPENAPI_ID]: async () => document as FumadocsDocument },
    }),
    output,
    per: "tag",
    includeDescription: true,
    addGeneratedComment: true,
    frontmatter: (title, description, context) => {
      const label = pt
        ? referenceLabel(
            context.type === "tag" && context.tag.name ? context.tag.name : tagSlug(title)
          )
        : title;
      const frontmatter: Record<string, unknown> = {
        title: label,
        description:
          description ??
          (pt
            ? `Endpoints HTTP do CompozyOS para ${label}.`
            : `CompozyOS ${title} HTTP endpoints.`),
        full: true,
        _generated: "fumadocs-openapi",
      };
      const icon = iconForTitle(title);
      if (icon) frontmatter.icon = icon;
      return frontmatter;
    },
  });
  await writeMeta(tags, output, locale);
}

async function main(): Promise<void> {
  const source = await loadReferenceDocument();
  const tags = new Set((await readUsedTags()).map(tagSlug));
  const portuguese = portugueseDocument(source);
  await generate(source, "en", tags);
  await generate(portuguese, "pt-BR", tags);
}

main().catch(err => {
  console.error("[generate-openapi] failed:", err);
  process.exit(1);
});
