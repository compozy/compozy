import { baseLocale, isLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_error";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

export async function generateMetadata({
  params,
}: {
  params: Promise<{ locale: string }>;
}): Promise<Metadata> {
  const segment = (await params).locale;
  const locale = isLocale(segment) ? segment : baseLocale;
  return {
    title: m.site_error_not_found_title({}, { locale }),
    description: m.site_error_moved({}, { locale }),
    // Clear RootLayout's homepage canonical and hreflang alternates on 404 boundaries.
    alternates: {},
    robots: {
      index: false,
      follow: true,
    },
  };
}

// Route unknown paths through the localized shell and its not-found boundary.
export default function MissingPage() {
  notFound();
}
