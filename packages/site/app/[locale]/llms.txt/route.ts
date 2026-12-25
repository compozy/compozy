import { getDocsShell } from "@/lib/docs-shell";
import * as site from "@compozy/i18n/messages/site";
import * as m from "@compozy/i18n/messages/site_meta";
import { legalDocuments } from "@/components/legal/legal-content";
import type { Locale } from "@compozy/i18n";
import { siteLocale } from "@/lib/site-route";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { allPosts } from "@/lib/blog";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
import { DOCS_GROUP_BY_FOLDER, DOCS_ROOT_GROUP, docsGroupForUrl } from "@/lib/docs-navigation";
import { absoluteUrl, canonicalPath, docsMarkdownPath, siteConfig } from "@/lib/site-config";
import { docsFor } from "@/lib/localized-source";
import { selectCurrentReleaseTag } from "@/lib/release/current-release";

export const revalidate = 300;

function section(title: string, lines: string[]): string {
  if (!lines.length) return "";
  return `## ${title}\n\n${lines.join("\n")}\n`;
}

function linkLine(title: string, path: string, description?: string): string {
  const desc = description ? `: ${description}` : "";
  return `- [${title}](${absoluteUrl(canonicalPath(path))})${desc}`;
}

/** The public pages outside the documentation. */
function productLines(locale: Locale): string[] {
  const { privacy } = legalDocuments(locale);
  const lines: [title: string, path: string, description: string][] = [
    [siteConfig.name, "/", site.site_description({}, { locale })],
    [
      m.site_meta_download({}, { locale }),
      "/download",
      m.site_meta_download_summary({}, { locale }),
    ],
    [m.site_meta_pricing({}, { locale }), "/pricing", m.site_meta_pricing_summary({}, { locale })],
    [
      m.site_meta_marketplace_title({}, { locale }),
      "/marketplace",
      m.site_meta_marketplace({}, { locale }),
    ],
    [
      m.site_meta_changelog({}, { locale }),
      "/changelog",
      m.site_meta_changelog_summary({}, { locale }),
    ],
    [privacy.title, privacy.route, privacy.summary],
  ];
  return lines.map(([title, path, description]) =>
    linkLine(title, sitePath(path, locale), description)
  );
}

function groupOrder(): string[] {
  return Array.from(new Set([DOCS_ROOT_GROUP, ...DOCS_GROUP_BY_FOLDER.values()]));
}

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const pages = docsFor(locale).getPages();
  const shell = locale === "pt-BR" ? getDocsShell(locale) : undefined;
  const rootGroup = m.site_meta_docs({}, { locale });
  const groups = shell ? [rootGroup, ...shell.tabs.map(tab => tab.label)] : groupOrder();
  const posts = allPosts(locale);
  const releases = (await loadReleasesForStoredCopy()) ?? [];
  const currentTag = selectCurrentReleaseTag(releases);
  const currentRelease = releases.find(release => release.version === currentTag);

  const linesByGroup = new Map<string, string[]>();
  for (const page of pages) {
    const group = shell
      ? (shell.byUrl.get(page.url)?.section?.label ?? rootGroup)
      : docsGroupForUrl(page.url);
    const lines = linesByGroup.get(group) ?? [];
    lines.push(
      linkLine(page.data.title, docsMarkdownPath(page.slugs, locale), page.data.description)
    );
    linesByGroup.set(group, lines);
  }

  const blogLines = posts.map(post =>
    linkLine(post.title, sitePath(post.permalink, locale), post.description)
  );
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
    linkLine(
      m.site_meta_migration({}, { locale }),
      docsMarkdownPath(["migration"], locale),
      m.site_meta_migration_summary({}, { locale })
    ),
  ];

  const body = [
    "# " + m.site_meta_docs_title({}, { locale }),
    "",
    "> " + m.site_meta_docs_summary({}, { locale }),
    "",
    section(m.site_meta_product({}, { locale }), productLines(locale)),
    section(m.site_meta_current_migration({}, { locale }), releaseLines),
    ...groups.map(group => section(group, linesByGroup.get(group) ?? [])),
    section("Blog", blogLines),
  ]
    .filter(Boolean)
    .join("\n");

  return new Response(body, {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
