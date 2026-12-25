import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { createPageMetadata } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";

export function blogMetadata(locale: Locale): Metadata {
  const baseMetadata = createPageMetadata({
    title: m.site_meta_blog({}, { locale }),
    description: m.site_meta_blog_summary({}, { locale }),
    locale,
    path: "/blog",
  });

  return {
    ...baseMetadata,
    alternates: {
      ...baseMetadata.alternates,
      types: { "application/rss+xml": sitePath("/blog/feed.xml", locale) },
    },
  };
}
