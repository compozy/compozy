import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { siteLocales, type SitePageProps } from "@/lib/site-locale";
import { getLLMText } from "@/lib/get-llm-text";
import { docsFor } from "@/lib/localized-source";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";

export const revalidate = 300;

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const [sections, releases] = await Promise.all([
    Promise.all(
      docsFor(locale)
        .getPages()
        .map(page => getLLMText(page, locale))
    ),
    loadReleasesForStoredCopy(),
  ]);
  const releaseSections = (releases ?? []).map(
    release =>
      `# ${m.site_meta_changelog({}, { locale })} ${release.version}\n\n${m.site_meta_published({ date: release.publishedAt }, { locale })}\n\n${release.body}`
  );
  return new Response([...sections, ...releaseSections].join("\n\n---\n\n"), {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
