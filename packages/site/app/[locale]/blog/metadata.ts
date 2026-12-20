import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { createPageMetadata } from "@/lib/site-config";

export function blogMetadata(locale: Locale): Metadata {
  return createPageMetadata({
    title: m.site_meta_blog({}, { locale }),
    description: m.site_meta_blog_summary({}, { locale }),
    locale,
    path: "/blog",
  });
}
