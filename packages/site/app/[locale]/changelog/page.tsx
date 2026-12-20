import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import { connection } from "next/server";
import { Suspense } from "react";

import { ChangelogList, ChangelogListFromUrl } from "@/components/changelog/changelog-list";
import { ChangelogUnavailable } from "@/components/changelog/changelog-unavailable";
import { loadChangelogReleases } from "@/lib/changelog/github-client";
import { toReleaseView, toTimelineRelease } from "@/lib/changelog/timeline";
import { changelogMetadata } from "./metadata";

export async function generateMetadata({ params }: SitePageProps) {
  return changelogMetadata(siteLocale((await params).locale));
}
export const revalidate = 300;

export default async function ChangelogPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  await connection();
  const result = await loadChangelogReleases();
  if (result.status === "unavailable") return <ChangelogUnavailable locale={locale} />;
  const releases = result.releases.map(release =>
    toTimelineRelease(toReleaseView(release), locale)
  );
  return (
    // The page renders per request, so the URL's view is known on the server and the fallback only
    // stands in when that is not the case.
    <Suspense fallback={<ChangelogList releases={releases} />}>
      <ChangelogListFromUrl releases={releases} />
    </Suspense>
  );
}
