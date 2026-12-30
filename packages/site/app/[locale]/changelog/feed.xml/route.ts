import * as changelogMessages from "@compozy/i18n/messages/site_changelog";
import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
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
  const releases = await loadReleasesForStoredCopy();
  if (!releases) {
    return new Response(m.site_meta_release_error({}, { locale }) + "\n", {
      status: 503,
      headers: { "content-type": "text/plain; charset=utf-8", "retry-after": "300" },
    });
  }
  const latestPublishedAt = releases[0]?.publishedAt;
  const lastBuildDate = latestPublishedAt
    ? `<lastBuildDate>${new Date(latestPublishedAt).toUTCString()}</lastBuildDate>`
    : "";
  const items = releases
    .map(release => {
      const link = absoluteUrl(
        sitePath(`/changelog/${encodeURIComponent(release.version)}`, locale)
      );
      return [
        "<item>",
        `<title>${escapeXml(release.version)}</title>`,
        `<link>${escapeXml(link)}</link>`,
        `<guid isPermaLink="true">${escapeXml(link)}</guid>`,
        `<pubDate>${new Date(release.publishedAt).toUTCString()}</pubDate>`,
        `<dc:creator>${escapeXml(siteConfig.name)}</dc:creator>`,
        `<description>${escapeXml(release.body)}</description>`,
        `<category>${escapeXml(release.channel)}</category>`,
        "</item>",
      ].join("");
    })
    .join("");
  const xml = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <title>${escapeXml(changelogMessages.site_changelog_feed_title({}, { locale }))}</title>
    <link>${escapeXml(absoluteUrl(sitePath("/changelog/", locale)))}</link>
    <description>${escapeXml(m.site_meta_changelog_summary({}, { locale }))}</description>
    <language>${locale === "en" ? "en-us" : "pt-BR"}</language>
    ${lastBuildDate}
    <atom:link href="${escapeXml(absoluteUrl(sitePath("/changelog/feed.xml", locale)))}" rel="self" type="application/rss+xml" />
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
