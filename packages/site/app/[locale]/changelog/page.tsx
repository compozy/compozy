import * as m from "@compozy/i18n/messages/site_meta";
import { connection } from "next/server";
import { Suspense } from "react";

import { ChangelogList, ChangelogListFromUrl } from "@/components/changelog/changelog-list";
import { ChangelogUnavailable } from "@/components/changelog/changelog-unavailable";
import { ChangelogIndexJsonLd } from "@/components/seo/structured-data";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
import { toReleaseView, toTimelineRelease } from "@/lib/changelog/timeline";
import { type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";
import { changelogMetadata } from "./metadata";

export async function generateMetadata({ params }: SitePageProps) {
  return changelogMetadata(siteLocale((await params).locale));
}
export const revalidate = 300;

export default async function ChangelogPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const published = await loadReleasesForStoredCopy();
  if (!published) {
    // A build that cannot read GitHub must not store this state: each visitor then gets a render.
    await connection();
    return <ChangelogUnavailable locale={locale} />;
  }
  const releases = published.map(release => toTimelineRelease(toReleaseView(release), locale));
  const schemaReleases = releases.map(release => ({
    name: `${release.version}: ${release.title}`,
    path: `/changelog/${encodeURIComponent(release.version)}`,
    ...(release.lead ? { description: release.lead } : {}),
  }));
  return (
    <>
      <ChangelogIndexJsonLd
        locale={locale}
        title={m.site_meta_changelog({}, { locale })}
        description={m.site_meta_changelog_summary({}, { locale })}
        releases={schemaReleases}
        totalCount={releases.length}
      />
      {/* The stored page starts with the default list. The browser reads `?betas=`, `?q=` and `?page=`. */}
      <Suspense fallback={<ChangelogList releases={releases} />}>
        <ChangelogListFromUrl releases={releases} />
      </Suspense>
    </>
  );
}
