import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { ReleaseDetail, type ReleaseRecord } from "@/components/changelog/release-detail";
import {
  loadChangelogReleaseByTag,
  loadChangelogReleases,
  loadReleasePullRequests,
} from "@/lib/changelog/github-client";
import { compareReleaseTags } from "@/lib/changelog/release-markdown";
import { listHref, toReleaseView } from "@/lib/changelog/timeline";
import {
  COMPOZY_REPOSITORY,
  type ChangelogRelease,
  type ChangelogReleaseLookup,
  type ChangelogReleasesResult,
} from "@/lib/changelog/types";
import { createPageMetadata } from "@/lib/site-config";

export const revalidate = 300;

/** Without this function, Next.js renders the page for each request and stores no copy. */
export function generateStaticParams(): Array<{ version: string }> {
  return [];
}

type PageProps = { params: Promise<{ version: string; locale?: string }> };

function findPredecessor(
  releases: readonly ChangelogRelease[],
  currentVersion: string
): ChangelogRelease | undefined {
  return releases.reduce<ChangelogRelease | undefined>((predecessor, candidate) => {
    const candidateToCurrent = compareReleaseTags(candidate.version, currentVersion);
    if (candidateToCurrent === null || candidateToCurrent >= 0) return predecessor;
    if (!predecessor) return candidate;

    const candidateToPredecessor = compareReleaseTags(candidate.version, predecessor.version);
    return candidateToPredecessor !== null && candidateToPredecessor > 0 ? candidate : predecessor;
  }, undefined);
}

/** The list can be some minutes old, so a release that it does not have gets its own lookup. */
async function resolveRelease(
  list: ChangelogReleasesResult,
  version: string
): Promise<ChangelogReleaseLookup> {
  if (list.status === "unavailable") return list;
  const release = list.releases.find(candidate => candidate.version === version);
  if (release) return { status: "found", release, releases: list.releases };
  return loadChangelogReleaseByTag(version);
}

function throwUnavailable(error: { message: string }): never {
  throw new Error(`GitHub changelog is unavailable: ${error.message}`);
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const [{ version, locale: segment }, result] = await Promise.all([
    params,
    loadChangelogReleases(),
  ]);
  const lookup = await resolveRelease(result, version);
  if (lookup.status === "unavailable") throwUnavailable(lookup.error);
  const release = lookup.status === "found" ? lookup.release : undefined;
  const locale = siteLocale(segment);
  return createPageMetadata({
    locale,
    title: release
      ? m.site_meta_release({ version: release.version }, { locale })
      : m.site_meta_release_missing({}, { locale }),
    description: release?.summary ?? m.site_meta_release_summary({}, { locale }),
    path: `/changelog/${encodeURIComponent(version)}`,
  });
}

export default async function ChangelogReleasePage({ params }: PageProps) {
  const [{ version, locale }, result] = await Promise.all([params, loadChangelogReleases()]);
  const lookup = await resolveRelease(result, version);
  if (lookup.status === "unavailable") throwUnavailable(lookup.error);
  if (lookup.status === "missing") notFound();
  const release = lookup.release;
  const view = toReleaseView(release);
  const predecessor = findPredecessor(lookup.releases, release.version);
  const evidence = await loadReleasePullRequests(release.pullRequestNumbers);
  const named = new Set(
    Object.values(view.commits).flatMap(lines => lines.flatMap(line => line.prs))
  );
  const record: ReleaseRecord = {
    assets: release.assets,
    sourceArchiveUrl: release.sourceArchiveUrl,
    sourceZipUrl: release.sourceZipUrl,
    contributors: evidence.status === "ready" ? evidence.contributors : [],
    otherPullRequests:
      evidence.status === "ready"
        ? evidence.pullRequests.filter(pullRequest => !named.has(String(pullRequest.number)))
        : [],
    comparison: predecessor
      ? {
          version: predecessor.version,
          url: `${COMPOZY_REPOSITORY.url}/compare/${encodeURIComponent(predecessor.version)}...${encodeURIComponent(release.version)}`,
        }
      : null,
  };
  const line = lookup.releases.flatMap(item =>
    item.prerelease === release.prerelease ? [{ version: item.version, pre: item.prerelease }] : []
  );

  const back = listHref(
    lookup.releases.map(item => ({ version: item.version, pre: item.prerelease })),
    release.version
  );

  return (
    <ReleaseDetail
      locale={siteLocale(locale)}
      release={view}
      line={line}
      record={record}
      back={back}
    />
  );
}
