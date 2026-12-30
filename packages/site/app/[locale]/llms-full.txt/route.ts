import type { Locale } from "@compozy/i18n";
import * as llm from "@compozy/i18n/messages/site_llm";
import * as m from "@compozy/i18n/messages/site_meta";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
import { getLLMText } from "@/lib/get-llm-text";
import { isOptionalCliLeafPage, orderedDocsCatalog } from "@/lib/llm-docs-order";
import { buildPricingSummaryLines } from "@/lib/pricing-markdown";
import { selectCurrentReleaseTag } from "@/lib/release/current-release";
import {
  FIRST_RUN_COMMANDS,
  HOMEBREW_INSTALL_COMMAND,
  NPM_INSTALL_COMMAND,
  VERIFIED_INSTALLER_COMMAND,
} from "@/lib/release/install-commands";
import { FALLBACK_RELEASE_TAG } from "@/lib/release/release-fallback";
import { absoluteUrl, siteConfig } from "@/lib/site-config";
import { siteLocales, sitePath, type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export const revalidate = 300;

function overviewSection(locale: Locale): string {
  const lines = [
    `# ${siteConfig.name}`,
    `URL: ${absoluteUrl(sitePath("/", locale))}`,
    "",
    `> ${m.site_meta_docs_summary({}, { locale })}`,
    "",
    llm.site_llm_key_facts({ providers: BUILTIN_PROVIDER_COUNT }, { locale }),
    "",
    `## ${llm.site_llm_quick_install({}, { locale })}`,
    "",
    "```bash",
    VERIFIED_INSTALLER_COMMAND,
    HOMEBREW_INSTALL_COMMAND,
    NPM_INSTALL_COMMAND,
    "```",
    "",
    "```bash",
    ...FIRST_RUN_COMMANDS,
    "```",
    "",
    ...buildPricingSummaryLines(locale),
  ];
  return lines.join("\n");
}

export function generateStaticParams() {
  return siteLocales.map(locale => ({ locale }));
}

export async function GET(_request: Request, { params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const { pages } = orderedDocsCatalog(locale);
  // Front-load guides, concepts, and primary references ahead of deep CLI leaf subcommands.
  const primaryPages: typeof pages = [];
  const optionalPages: typeof pages = [];
  for (const page of pages) {
    if (isOptionalCliLeafPage(page.slugs)) optionalPages.push(page);
    else primaryPages.push(page);
  }
  const orderedPages = [...primaryPages, ...optionalPages];

  const releases = await loadReleasesForStoredCopy();
  const releaseTag = selectCurrentReleaseTag(releases ?? []) ?? FALLBACK_RELEASE_TAG;
  const sections = await Promise.all(
    orderedPages.map(page => getLLMText(page, locale, { releaseTag }))
  );

  const releaseSections = (releases ?? []).map(release => {
    const path = sitePath(`/changelog/${encodeURIComponent(release.version)}`, locale);
    return [
      `# ${m.site_meta_changelog({}, { locale })} ${release.version}`,
      `URL: ${absoluteUrl(path)}`,
      "",
      m.site_meta_published({ date: release.publishedAt }, { locale }),
      "",
      release.body,
    ].join("\n");
  });

  return new Response(
    [overviewSection(locale), ...sections, ...releaseSections].join("\n\n---\n\n"),
    {
      headers: {
        "Content-Type": "text/plain; charset=utf-8",
        "Cache-Control": "public, max-age=3600, must-revalidate",
      },
    }
  );
}
