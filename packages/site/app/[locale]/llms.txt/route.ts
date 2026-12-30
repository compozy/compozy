import type { Locale } from "@compozy/i18n";
import * as site from "@compozy/i18n/messages/site";
import * as llm from "@compozy/i18n/messages/site_llm";
import * as sources from "@compozy/i18n/messages/site_marketplace_sources";
import * as m from "@compozy/i18n/messages/site_meta";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";
import { legalDocuments } from "@/components/legal/legal-content";
import { allPosts } from "@/lib/blog";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
import { isOptionalCliLeafPage, localizedSitePath, orderedDocsCatalog } from "@/lib/llm-docs-order";
import { docsFor } from "@/lib/localized-source";
import { selectCurrentReleaseTag } from "@/lib/release/current-release";
import { absoluteUrl, canonicalPath, docsMarkdownPath, siteConfig } from "@/lib/site-config";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export const revalidate = 300;

const CANONICAL_OPENAPI_URL = `${siteConfig.repoUrl}/blob/${siteConfig.repoBranch}/openapi/compozy.json`;
const CANONICAL_SKILL_URL = `${siteConfig.repoUrl}/blob/${siteConfig.repoBranch}/skills/compozy/SKILL.md`;

function section(title: string, lines: string[]): string {
  if (!lines.length) return "";
  return `## ${title}\n\n${lines.join("\n")}\n`;
}

function linkLine(title: string, path: string, description?: string): string {
  const desc = description ? `: ${description}` : "";
  return `- [${title}](${absoluteUrl(canonicalPath(path))})${desc}`;
}

function externalLinkLine(title: string, url: string, description?: string): string {
  const desc = description ? `: ${description}` : "";
  return `- [${title}](${url})${desc}`;
}

/** The public product pages outside the documentation tree. */
function productLines(locale: Locale): string[] {
  const { terms, privacy, refunds } = legalDocuments(locale);
  const lines: [title: string, path: string, description: string][] = [
    [siteConfig.name, "/", site.site_description({}, { locale })],
    [
      m.site_meta_download({}, { locale }),
      "/download",
      m.site_meta_download_summary({}, { locale }),
    ],
    [m.site_meta_pricing({}, { locale }), "/pricing", m.site_meta_pricing_summary({}, { locale })],
    [
      llm.site_llm_integrations_title({}, { locale }),
      "/integrations",
      llm.site_llm_integrations_summary({ providers: BUILTIN_PROVIDER_COUNT }, { locale }),
    ],
    [
      llm.site_llm_compare_title({}, { locale }),
      "/compare",
      llm.site_llm_compare_summary({}, { locale }),
    ],
    [
      llm.site_llm_glossary_title({}, { locale }),
      "/glossary",
      llm.site_llm_glossary_summary({}, { locale }),
    ],
    [
      m.site_meta_marketplace_title({}, { locale }),
      "/marketplace",
      m.site_meta_marketplace({}, { locale }),
    ],
    [m.site_meta_blog({}, { locale }), "/blog", m.site_meta_blog_summary({}, { locale })],
    [
      m.site_meta_changelog({}, { locale }),
      "/changelog",
      m.site_meta_changelog_summary({}, { locale }),
    ],
    [terms.title, terms.route, terms.summary],
    [privacy.title, privacy.route, privacy.summary],
    [refunds.title, refunds.route, refunds.summary],
  ];
  return lines.map(([title, path, description]) =>
    linkLine(title, localizedSitePath(path, locale), description)
  );
}

/** Built-in extensions included with every CompozyOS runtime install. */
function builtinExtensionLines(locale: Locale): string[] {
  const items: [name: string, slug: string, description: string][] = [
    ["Spec Cycle", "spec-cycle", sources.site_marketplace_sources_spec({}, { locale })],
    ["Open Design", "open-design", sources.site_marketplace_sources_design({}, { locale })],
    ["Swarm", "swarm", sources.site_marketplace_sources_swarm({}, { locale })],
    ["GitHub", "forge-github", sources.site_marketplace_sources_github({}, { locale })],
  ];
  return items.map(([name, slug, description]) =>
    linkLine(name, sitePath(`/marketplace/bundled/${slug}`, locale), description)
  );
}

/** Machine-readable discovery files and canonical developer specifications. */
function machineReadableLines(locale: Locale): string[] {
  const otherLocale: Locale = locale === "en" ? "pt-BR" : "en";
  return [
    linkLine(
      llm.site_llm_full_index_title({}, { locale }),
      sitePath("/llms-full.txt", locale),
      llm.site_llm_full_index_summary({}, { locale })
    ),
    linkLine(
      llm.site_llm_pricing_md_title({}, { locale }),
      localizedSitePath("/pricing.md", locale),
      llm.site_llm_pricing_md_summary({}, { locale })
    ),
    linkLine(
      llm.site_llm_other_locale_title({}, { locale }),
      sitePath("/llms.txt", otherLocale),
      llm.site_llm_other_locale_summary({}, { locale })
    ),
    externalLinkLine(
      llm.site_llm_openapi_title({}, { locale }),
      CANONICAL_OPENAPI_URL,
      llm.site_llm_openapi_summary({}, { locale })
    ),
    externalLinkLine(
      llm.site_llm_skill_title({}, { locale }),
      CANONICAL_SKILL_URL,
      llm.site_llm_skill_summary({}, { locale })
    ),
  ];
}

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const { pages, groups, groupOf } = orderedDocsCatalog(locale);
  const posts = allPosts(locale);
  const releases = (await loadReleasesForStoredCopy()) ?? [];
  const currentTag = selectCurrentReleaseTag(releases);
  const currentRelease = releases.find(release => release.version === currentTag);

  const linesByGroup = new Map<string, string[]>();
  const optionalLines: string[] = [];
  for (const page of pages) {
    const line = linkLine(
      page.data.title,
      docsMarkdownPath(page.slugs, locale),
      page.data.description
    );
    if (isOptionalCliLeafPage(page.slugs)) {
      optionalLines.push(line);
      continue;
    }
    const group = groupOf(page);
    const lines = linesByGroup.get(group) ?? [];
    lines.push(line);
    linesByGroup.set(group, lines);
  }

  const blogLines = posts.map(post =>
    linkLine(post.title, sitePath(`/llms.mdx${post.permalink}`, locale), post.description)
  );
  const migrationPage = docsFor(locale).getPage(["migration"]);
  const migrationTitle = migrationPage?.data.title ?? m.site_meta_migration({}, { locale });
  const migrationDescription =
    migrationPage?.data.description ?? m.site_meta_migration_summary({}, { locale });
  const releaseLines = [
    ...(currentRelease
      ? [
          linkLine(
            m.site_meta_current({ version: currentRelease.version }, { locale }),
            sitePath(`/changelog/${encodeURIComponent(currentRelease.version)}`, locale),
            `${currentRelease.channel} — ${currentRelease.summary}`
          ),
        ]
      : []),
    linkLine(migrationTitle, docsMarkdownPath(["migration"], locale), migrationDescription),
  ];

  const body = [
    "# " + m.site_meta_docs_title({}, { locale }),
    "",
    "> " + m.site_meta_docs_summary({}, { locale }),
    "",
    llm.site_llm_key_facts({ providers: BUILTIN_PROVIDER_COUNT }, { locale }),
    "",
    section(m.site_meta_product({}, { locale }), productLines(locale)),
    section(llm.site_llm_builtin_extensions({}, { locale }), builtinExtensionLines(locale)),
    section(llm.site_llm_machine_readable({}, { locale }), machineReadableLines(locale)),
    section(m.site_meta_current_migration({}, { locale }), releaseLines),
    ...groups.map(group => section(group, linesByGroup.get(group) ?? [])),
    section("Blog", blogLines),
    section(llm.site_llm_optional_section({}, { locale }), optionalLines),
  ]
    .filter(Boolean)
    .join("\n");

  return new Response(body, {
    headers: {
      "Content-Type": "text/plain; charset=utf-8",
      "Cache-Control": "public, max-age=3600, must-revalidate",
    },
  });
}
