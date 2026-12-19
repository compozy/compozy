import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { loadChangelogReleases } from "@/lib/changelog/github-client";
import { CHANGELOG_REVALIDATE_SECONDS } from "@/lib/changelog/types";
import { absoluteUrl, siteConfig } from "@/lib/site-config";

export const revalidate = 300;

function escapeXml(input: string): string {
  return input
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const changelog = await loadChangelogReleases();
  if (changelog.status === "unavailable") {
    return new Response(m.site_meta_release_error({}, { locale }) + "\n", {
      status: 503,
      headers: { "content-type": "text/plain; charset=utf-8", "retry-after": "300" },
    });
  }
  const items = changelog.releases
    .map(release => {
      const link = absoluteUrl(
        sitePath(`/changelog/${encodeURIComponent(release.version)}`, locale)
      );
      return [
        "<item>",
        `<title>${escapeXml(release.version)}</title>`,
        `<link>${link}</link>`,
        `<guid isPermaLink="true">${link}</guid>`,
        `<pubDate>${new Date(release.publishedAt).toUTCString()}</pubDate>`,
        `<description>${escapeXml(release.body)}</description>`,
        `<category>${escapeXml(release.channel)}</category>`,
        "</item>",
      ].join("");
    })
    .join("");
  const xml = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>${escapeXml(siteConfig.name)} ${m.site_meta_changelog({}, { locale }).toLowerCase()}</title>
    <link>${absoluteUrl(sitePath("/changelog", locale))}</link>
    <description>${m.site_meta_release_summary({}, { locale })}</description>
    <language>${locale === "en" ? "en-us" : "pt-BR"}</language>
    <atom:link href="${absoluteUrl(sitePath("/changelog/feed.xml", locale))}" rel="self" type="application/rss+xml" />
    ${items}
  </channel>
</rss>`;
  return new Response(xml, {
    headers: {
      "content-type": "application/rss+xml; charset=utf-8",
      "cache-control": `s-maxage=${CHANGELOG_REVALIDATE_SECONDS}, stale-while-revalidate=86400`,
    },
  });
}
