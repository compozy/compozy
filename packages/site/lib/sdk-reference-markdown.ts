/** The SDK reference as Markdown and search text, for `llms` output and the docs search index. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_reference";
import { sitePath } from "@/lib/site-locale";
import type { AdvancedIndex } from "fumadocs-core/search/server";

import {
  bodyOf,
  countOf,
  methodName,
  optionsOf,
  returnsOf,
  signatureOf,
  isSdkLang,
  type SdkLang,
  type SdkMethod,
  type SdkOption,
  type SdkResource,
} from "@/lib/sdk-reference-model";
import { sdkReference, sdkResourceById, sdkResourceForUrl } from "@/lib/sdk-reference";

const LANG_LABEL: Record<SdkLang, string> = { ts: "TypeScript", go: "Go" };
const FENCE: Record<SdkLang, string> = { ts: "ts", go: "go" };

function callLine(resource: SdkResource, method: SdkMethod, lang: SdkLang, locale: Locale): string {
  const signature = signatureOf(resource, method, lang);
  if (signature === null)
    return `- ${LANG_LABEL[lang]}: ${m.docs_reference_socket({}, { locale })}`;
  const returns = returnsOf(method, lang);
  const body = bodyOf(method, lang);
  return [
    `- ${LANG_LABEL[lang]}: \`${signature}\``,
    returns ? ` → \`${returns}\`` : "",
    body ? `; ${m.docs_reference_request_body({}, { locale })} \`${body}\`` : "",
  ].join("");
}

function optionLine({ field, name }: SdkOption, locale: Locale): string {
  const required = field.required ? ", " + m.docs_reference_required({}, { locale }) : "";
  const description = field.description ? `: ${field.description}` : "";
  return `- \`${name}\` (${field.in}, \`${field.type}\`${required})${description}`;
}

function methodMarkdown(resource: SdkResource, method: SdkMethod, locale: Locale): string {
  const lines = [
    `## ${methodName(method, "ts")}`,
    "",
    method.summary,
    "",
    `- ${m.docs_reference_route({}, { locale })}: \`${method.method} ${method.path}\` (${method.kind})`,
    `- ${m.docs_reference_tokens({}, { locale })}: ${method.app ? m.docs_reference_allowed({}, { locale }) : m.docs_reference_denied({}, { locale })}`,
    callLine(resource, method, "ts", locale),
    callLine(resource, method, "go", locale),
  ];
  if (method.kind === "websocket") {
    const fields = optionsOf(method, "ts");
    if (fields.length > 0)
      lines.push(
        "",
        m.docs_reference_route_params({}, { locale }) + ":",
        "",
        ...fields.map(option => optionLine(option, locale))
      );
  } else {
    for (const lang of ["ts", "go"] as const) {
      const fields = optionsOf(method, lang);
      if (fields.length > 0) {
        lines.push(
          "",
          m.docs_reference_options_lang({ lang: LANG_LABEL[lang] }, { locale }) + ":",
          "",
          ...fields.map(option => optionLine(option, locale))
        );
      }
    }
  }
  for (const lang of ["ts", "go"] as const) {
    const sample = method.samples[lang];
    if (sample) lines.push("", `\`\`\`${FENCE[lang]}`, sample, "```");
  }
  return lines.join("\n");
}

export function sdkResourceMarkdown(resource: SdkResource, locale: Locale = "en"): string {
  return resource.ops.map(method => methodMarkdown(resource, method, locale)).join("\n\n");
}

const RESOURCE_TAG = /<SdkResource\s+id="([^"]+)"\s*\/>/g;

/** Replaces each `<SdkResource id="…" />` of a generated stub with the methods it renders. */
export function expandSdkResources(source: string, locale: Locale = "en"): string {
  if (!RESOURCE_TAG.test(source)) return source;
  RESOURCE_TAG.lastIndex = 0;
  // The stub's "generated" comment is for editors, not readers.
  const body = source.replace(/\{\/\*[\s\S]*?\*\/\}\n*/g, "");
  return body.replace(RESOURCE_TAG, (tag, id: string) => {
    const resource = sdkResourceById(id, locale);
    return resource ? sdkResourceMarkdown(resource, locale) : tag;
  });
}

/** A hand-written SDK page the overview links to. */
export interface SdkGuideLink {
  url: string;
  title: string;
  description: string;
}

/** The language switch is page chrome: it says nothing in Markdown. */
const LANG_BAR_TAG = /^<SdkLangBar\s*\/>\n+/gm;
const GUIDE_LINKS_TAG = /<SdkGuideLinks\s*\/>/g;
const RESOURCE_GRID_TAG = /<SdkResourceGrid\s*\/>/g;

/**
 * Replaces the SDK overview's `<SdkGuideLinks />` and `<SdkResourceGrid />` with the lists they
 * render: the client guides (read only when the tag is there), and every resource with its method
 * count.
 */
export function expandSdkOverview(
  source: string,
  guides: () => readonly SdkGuideLink[],
  locale: Locale = "en"
): string {
  return source
    .replace(LANG_BAR_TAG, "")
    .replace(GUIDE_LINKS_TAG, () =>
      guides()
        .map(guide => `- [${guide.title}](${guide.url}): ${guide.description}`)
        .join("\n")
    )
    .replace(RESOURCE_GRID_TAG, () =>
      sdkReference(locale)
        .resources.map(
          resource =>
            `- [${resource.title}](${sitePath(`/docs/sdk/${resource.slug}`, locale)}): ${countOf(resource.ops.length, m.docs_reference_method({}, { locale }))}, \`compozy.${resource.id}\` ${m.docs_reference_typescript({}, { locale })}`
        )
        .join("\n")
    );
}

/** JSX attributes as the guides write them: `name="…"`, `type={'…'}`, or a bare flag. */
const ATTRS = String.raw`(?:\s+\w+(?:=(?:"[^"]*"|\{'[^']*'\}|\{"[^"]*"\}))?)*`;
const ATTR = /(\w+)(?:=(?:"([^"]*)"|\{'([^']*)'\}|\{"([^"]*)"\}))?/g;

function attrsOf(raw: string): Map<string, string> {
  const attrs = new Map<string, string>();
  for (const [, name = "", ...values] of raw.matchAll(ATTR)) {
    attrs.set(name, values.find(value => value !== undefined) ?? "");
  }
  return attrs;
}

const FIELD = new RegExp(
  String.raw`^[ \t]*<SdkField(${ATTRS})\s*(?:\/>|>([\s\S]*?)<\/SdkField>)`,
  "gm"
);
const FIELDS_OPEN = new RegExp(String.raw`^[ \t]*<SdkFields(${ATTRS})\s*>[ \t]*\n`, "gm");
const LANG_OPEN = new RegExp(String.raw`^[ \t]*<(?:SdkLang|SdkSymbol)(${ATTRS})\s*(\/?)>`, "gm");
const CLOSE = /\n*^[ \t]*<\/(?:SdkLang|SdkSymbol|SdkFields)>[ \t]*$/gm;

/** `<SdkField>`: one list item, as the resource pages list options. */
function fieldItem(tag: string, raw: string, children: string | undefined, locale: Locale): string {
  const attrs = attrsOf(raw);
  const name = attrs.get("name");
  const type = attrs.get("type");
  if (name === undefined || type === undefined) return tag;
  const required = attrs.has("required") ? ", " + m.docs_reference_required({}, { locale }) : "";
  const text = children?.replace(/\s+/g, " ").trim();
  return `- \`${name}\` (\`${type}\`${required})${text ? `: ${text}` : ""}`;
}

/** `<SdkLang>` and `<SdkSymbol>`: the content they show for one client, under its name. */
function langLabel(tag: string, raw: string, selfClosing: string, locale: Locale): string {
  const attrs = attrsOf(raw);
  const lang = attrs.get("lang");
  if (!isSdkLang(lang)) return tag;
  if (!selfClosing) return `**${LANG_LABEL[lang]}**`;
  return attrs.has("none")
    ? `**${LANG_LABEL[lang]}**\n\n${m.docs_reference_no_go({}, { locale })}`
    : tag;
}

/**
 * Unwraps the client guides' per-language content: each `<SdkLang>` and `<SdkSymbol>` block under
 * a "TypeScript" or "Go" label, each `<SdkFields>` as a titled list of its `<SdkField>` rows. The
 * page shows one language at a time; the Markdown keeps both.
 */
export function expandSdkLanguages(source: string, locale: Locale = "en"): string {
  return source
    .replace(FIELD, (tag, raw: string, children?: string) => fieldItem(tag, raw, children, locale))
    .replace(FIELDS_OPEN, (tag, raw: string) => {
      const title = attrsOf(raw).get("title");
      return title ? `${title}:\n\n` : tag;
    })
    .replace(LANG_OPEN, (tag, raw: string, closing: string) => langLabel(tag, raw, closing, locale))
    .replace(CLOSE, "");
}

/** One search entry per method, so a method name or summary finds its resource page. */
export function sdkSearchData(
  url: string,
  structuredData: AdvancedIndex["structuredData"],
  locale: Locale = "en"
): AdvancedIndex["structuredData"] {
  const resource = sdkResourceForUrl(url, locale);
  if (!resource) return structuredData;
  return {
    headings: [
      ...structuredData.headings,
      ...resource.ops.map(method => ({ id: method.id, content: method.id })),
    ],
    contents: [
      ...structuredData.contents,
      ...resource.ops.map(method => ({
        heading: method.id,
        content: [method.summary, method.go?.name, `${method.method} ${method.path}`]
          .filter(Boolean)
          .join(" · "),
      })),
    ],
  };
}
