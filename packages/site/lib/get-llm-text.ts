import type { Locale } from "@compozy/i18n";
import { sitePath } from "@/lib/site-locale";
import { docsFor } from "@/lib/localized-source";
import type { InferPageType } from "fumadocs-core/source";
import { expandApiOperations, expandApiResourceGrid } from "@/lib/api-reference-markdown";
import { apiResourceGroups } from "@/lib/api-resource-groups";
import { localizeMarkdownLinks } from "@/lib/markdown-links";
import { expandMdxComponents, hasDynamicReleaseTags } from "@/lib/mdx-llm-expand";
import { getCurrentRelease } from "@/lib/release/current-release";
import { SDK_GUIDE_PAGES } from "@/lib/sdk-reference-build";
import {
  expandSdkLanguages,
  expandSdkOverview,
  expandSdkResources,
  type SdkGuideLink,
} from "@/lib/sdk-reference-markdown";
import type { docsSource } from "@/lib/source";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";

type DocsPage = InferPageType<typeof docsSource>;

export interface GetLLMTextOptions {
  releaseTag?: string;
}

/**
 * Both texts below are compiled into the page module by Fumadocs, so a revalidating route
 * never reads `content/docs` from disk: a deployed function does not ship those files.
 */

/** The page's MDX body as authored, without its frontmatter: what the page templates parse. */
export function getDocsPageSource(page: DocsPage): string {
  const raw = page.data._exports.rawSource;
  if (typeof raw !== "string") {
    throw new Error(
      `${page.path} has no compiled rawSource: check postprocess in docs-collection.ts`
    );
  }
  return raw;
}

/** The client guides the SDK overview lists, in sidebar order. */
function sdkGuides(locale: Locale): SdkGuideLink[] {
  return SDK_GUIDE_PAGES.flatMap(slug => {
    const page = docsFor(locale).getPage(["sdk", slug]);
    return page
      ? [
          {
            url: sitePath(page.url, locale),
            title: page.data.title,
            description: page.data.description ?? "",
          },
        ]
      : [];
  });
}

export async function getLLMText(
  page: DocsPage,
  locale: Locale = "en",
  options?: GetLLMTextOptions
): Promise<string> {
  // The authored Markdown with its includes embedded and its imports and exports dropped.
  const processed = await page.data.getText("processed");
  const description = page.data.description ?? "";
  // A generated API page keeps its operations in the export the processed text drops, and the API
  // overview renders its categorized resource links via `<ApiResourceGrid />`.
  const value =
    page.slugs[0] === "api"
      ? expandApiResourceGrid(
          expandApiOperations(processed, getDocsPageSource(page), locale),
          () => apiResourceGroups(locale),
          locale
        )
      : processed;

  // SDK pages hold components; their Markdown lists what they render.
  const sdkExpanded = expandSdkLanguages(
    expandSdkOverview(expandSdkResources(value, locale), () => sdkGuides(locale), locale),
    locale
  );

  const releaseTag =
    options?.releaseTag ??
    (hasDynamicReleaseTags(sdkExpanded) ? (await getCurrentRelease()).tag : undefined);
  const body = localizeMarkdownLinks(
    expandMdxComponents(sdkExpanded, { locale, releaseTag }),
    locale
  );

  return [
    `# ${page.data.title}`,
    `URL: ${absoluteUrl(sitePath(canonicalPath(page.url), locale))}`,
    "",
    description,
    "",
    body,
  ].join("\n");
}
