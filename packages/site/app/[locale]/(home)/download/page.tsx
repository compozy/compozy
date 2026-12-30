import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import type { Metadata } from "next";
import { downloadFaq } from "@/components/download/content";
import { DownloadPage } from "@/components/download/download-page";
import { DownloadPageJsonLd } from "@/components/seo/structured-data";
import { formatDate } from "@/lib/changelog/timeline";
import { getDesktopRelease } from "@/lib/release/desktop-release";
import { createPageMetadata } from "@/lib/site-config";

export const revalidate = 300;

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const title = m.site_meta_download({}, { locale });
  return {
    ...createPageMetadata({
      locale,
      title,
      description: m.site_meta_download_summary({}, { locale }),
      path: "/download",
      keywords:
        locale === "pt-BR"
          ? [
              "baixar o CompozyOS",
              "CompozyOS para desktop",
              "CLI compozy",
              "macOS",
              "Linux",
              "Windows",
              "Homebrew",
              "npm",
              "AppImage",
              "DMG",
              "EXE",
            ]
          : [
              "CompozyOS download",
              "CompozyOS desktop app",
              "compozy CLI",
              "macOS",
              "Linux",
              "Windows",
              "Homebrew",
              "npm",
              "AppImage",
              "DMG",
              "EXE",
            ],
    }),
    title: {
      absolute: title,
    },
  };
}

export default async function Page({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const release = await getDesktopRelease();
  const releaseDate = release.status === "ready" ? formatDate(release.publishedAt, locale) : null;
  return (
    <>
      <DownloadPageJsonLd
        locale={locale}
        releaseVersion={release.status === "ready" ? release.tag : undefined}
        datePublished={release.status === "ready" ? release.publishedAt : undefined}
        releaseUrl={release.releaseUrl}
        faqItems={downloadFaq(locale)}
      />
      <DownloadPage release={release} releaseDate={releaseDate} />
    </>
  );
}
