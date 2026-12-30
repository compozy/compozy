import { existsSync, statSync } from "node:fs";
import { join } from "node:path";
import * as m from "@compozy/i18n/messages/site";
import * as blogMessages from "@compozy/i18n/messages/site_blog";
import * as metaMessages from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { allPosts, authorByHandle } from "@/lib/blog";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";

export const dynamic = "force-static";

function escapeXml(input: string): string {
  return input
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

const PUBLIC_ROOT_SEGMENTS = ["public", "packages/site/public"] as const;

function coverByteLength(src: string): number {
  const relative = src.replace(/^\/+/, "");
  const cwd = process.cwd();
  for (const segment of PUBLIC_ROOT_SEGMENTS) {
    const candidate = join(cwd, segment, relative);
    if (!existsSync(candidate)) continue;
    try {
      return statSync(candidate).size;
    } catch {
      return 0;
    }
  }
  return 0;
}

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const posts = allPosts(locale);
  const latestTimestamp = posts.reduce(
    (latest, post) => Math.max(latest, Date.parse(post.updated ?? post.date)),
    0
  );
  const lastBuildDate =
    latestTimestamp > 0
      ? `<lastBuildDate>${new Date(latestTimestamp).toUTCString()}</lastBuildDate>`
      : "";
  const channelDescription =
    locale === "en"
      ? m.site_description({}, { locale })
      : metaMessages.site_meta_blog_summary({}, { locale });
  const items = posts
    .map(post => {
      const link = absoluteUrl(sitePath(canonicalPath(post.permalink), locale));
      // Keep existing item IDs stable when normalizing the destination link.
      const guid = absoluteUrl(sitePath(post.permalink, locale));
      const author = authorByHandle(post.author, locale);
      const tagCategories = post.tags.flatMap(tag =>
        tag === post.category ? [] : [`<category>${escapeXml(tag)}</category>`]
      );
      const coverUrl = absoluteUrl(post.cover.src);
      return [
        "<item>",
        `<title>${escapeXml(post.title)}</title>`,
        `<link>${escapeXml(link)}</link>`,
        `<guid isPermaLink="true">${escapeXml(guid)}</guid>`,
        `<pubDate>${new Date(post.date).toUTCString()}</pubDate>`,
        `<dc:creator>${escapeXml(author?.name ?? post.author)}</dc:creator>`,
        `<description>${escapeXml(post.description)}</description>`,
        `<category>${escapeXml(post.category)}</category>`,
        ...tagCategories,
        `<enclosure url="${escapeXml(coverUrl)}" length="${coverByteLength(post.cover.src)}" type="image/webp" />`,
        "</item>",
      ].join("");
    })
    .join("");

  const xml = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <title>${escapeXml(blogMessages.site_blog_feed_title({}, { locale }))}</title>
    <link>${escapeXml(absoluteUrl(sitePath("/blog/", locale)))}</link>
    <description>${escapeXml(channelDescription)}</description>
    <language>${locale === "en" ? "en-us" : "pt-BR"}</language>
    ${lastBuildDate}
    <atom:link href="${escapeXml(absoluteUrl(sitePath("/blog/feed.xml", locale)))}" rel="self" type="application/rss+xml" />
    ${items}
  </channel>
</rss>`;

  return new Response(xml, {
    headers: {
      "content-type": "application/rss+xml; charset=utf-8",
      "cache-control": "s-maxage=3600, stale-while-revalidate=86400",
    },
  });
}
