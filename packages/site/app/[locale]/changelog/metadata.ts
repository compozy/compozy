import { sitePath } from "@/lib/site-locale";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { createPageMetadata } from "@/lib/site-config";

export function changelogMetadata(locale: Locale): Metadata {
  const baseMetadata = createPageMetadata({
    title: m.site_meta_changelog({}, { locale }),
    description: m.site_meta_changelog_summary({}, { locale }),
    locale,
    path: "/changelog",
  });

  return {
    ...baseMetadata,
    alternates: {
      ...baseMetadata.alternates,
      types: { "application/rss+xml": sitePath("/changelog/feed.xml", locale) },
    },
  };
}
