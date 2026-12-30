/**
 * A generated API page as Markdown, for the `llms` output: the page's MDX only passes its
 * operations to `<OpenAPIPage>`, so the Markdown lists them from `lib/api-reference-data.json`
 * (written by `scripts/generate-openapi.ts`, `bun run generate:openapi`).
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_reference";
import * as siteMeta from "@compozy/i18n/messages/site_meta";
import pt from "@/lib/api-reference-data.pt-BR.json";
import data from "@/lib/api-reference-data.json";
import {
  apiOperationKey,
  type ApiFieldFacts,
  type ApiOperationFacts,
} from "@/lib/api-reference-build";
import type { AdvancedIndex } from "fumadocs-core/search/server";
import { apiOperations, operationAnchor } from "@/lib/api-reference";
import { canonicalPath } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";

export interface ApiResourceCard {
  slug: string;
  url: string;
  title: string;
  endpoints: number;
}

export interface ApiResourceGroup {
  id: string;
  heading: string;
  items: ApiResourceCard[];
}

export function formatApiEndpointCount(endpoints: number, locale: Locale): string {
  const count = endpoints.toLocaleString(locale);
  return endpoints === 1
    ? siteMeta.site_meta_endpoints_one({}, { locale })
    : siteMeta.site_meta_endpoints({ count }, { locale });
}

const OPERATIONS: Record<Locale, Record<string, ApiOperationFacts>> = {
  en: data as Record<string, ApiOperationFacts>,
  "pt-BR": pt as Record<string, ApiOperationFacts>,
};

// Index real endpoint anchors and summaries without loading the OpenAPI document in the search route.
export function apiSearchData(
  rawSource: string,
  data: AdvancedIndex["structuredData"],
  locale: Locale
): AdvancedIndex["structuredData"] {
  const operations = apiOperations(rawSource);
  if (!operations.length) return data;
  const headings = [...data.headings];
  const contents = [...data.contents];
  for (const { method, path } of operations) {
    const operation = OPERATIONS[locale][apiOperationKey(method, path)];
    if (!operation) throw new Error(`${method} ${path} is missing from api-reference-data.json`);
    const id = operationAnchor(method, path);
    headings.push({ id, content: operation.summary });
    contents.push({ heading: id, content: `${operation.method} ${operation.path}` });
  }
  return { headings, contents };
}

function fieldLine(field: ApiFieldFacts, locale: Locale): string {
  const facts = [
    field.in,
    `\`${field.type}\``,
    field.required ? m.docs_reference_required({}, { locale }) : "",
  ].filter(Boolean);
  const description = field.description ? `: ${field.description}` : "";
  return `- \`${field.name}\` (${facts.join(", ")})${description}`;
}

export function apiOperationMarkdown(operation: ApiOperationFacts, locale: Locale = "en"): string {
  const lines = [`## ${operation.summary}`, "", `\`${operation.method} ${operation.path}\``];
  if (operation.parameters.length > 0) {
    lines.push(
      "",
      m.docs_reference_parameters({}, { locale }) + ":",
      "",
      ...operation.parameters.map(field => fieldLine(field, locale))
    );
  }
  const { body } = operation;
  if (body) {
    const facts = [
      body.contentType,
      `\`${body.type}\``,
      body.required ? m.docs_reference_required({}, { locale }) : "",
    ];
    lines.push(
      "",
      `${m.docs_reference_body({}, { locale })} (${facts.filter(Boolean).join(", ")}):`
    );
    if (body.fields.length > 0)
      lines.push("", ...body.fields.map(field => fieldLine(field, locale)));
  }
  return lines.join("\n");
}

/** The editor note fumadocs-openapi writes at the top of every page it generates. */
const GENERATED_COMMENT = /\{\/\*[\s\S]*?\*\/\}\n*/g;

/**
 * The Markdown of a generated API page: its processed text without the generated-file comment,
 * then one section per operation its `<OpenAPIPage>` renders. Any other page is returned as is.
 */
export function expandApiOperations(
  processed: string,
  rawSource: string,
  locale: Locale = "en"
): string {
  const operations = apiOperations(rawSource);
  if (operations.length === 0) return processed;
  const sections = operations.map(({ method, path }) => {
    const operation = OPERATIONS[locale][apiOperationKey(method, path)];
    if (!operation) throw new Error(`${method} ${path} is missing from api-reference-data.json`);
    return apiOperationMarkdown(operation, locale);
  });
  return [processed.replace(GENERATED_COMMENT, "").trim(), ...sections]
    .filter(Boolean)
    .join("\n\n");
}

const API_RESOURCE_GRID_TAG = /<ApiResourceGrid(?:\s+[^/>]*)?\s*\/>/g;

/**
 * Replaces `<ApiResourceGrid />` on the API overview page with the same categorized resource list
 * rendered in HTML, linking each generated resource page with its endpoint count.
 */
export function expandApiResourceGrid(
  processed: string,
  groups: () => readonly ApiResourceGroup[],
  locale: Locale = "en"
): string {
  if (!processed.includes("<ApiResourceGrid")) return processed;
  return processed.replace(API_RESOURCE_GRID_TAG, () => {
    const resolved = groups();
    if (resolved.length === 0) return "";
    return resolved
      .map(group => {
        const items = group.items.map(item => {
          const href = sitePath(canonicalPath(item.url), locale);
          return `- [${item.title}](${href}): ${formatApiEndpointCount(item.endpoints, locale)}`;
        });
        return [`### ${group.heading}`, "", ...items].join("\n");
      })
      .join("\n\n");
  });
}
