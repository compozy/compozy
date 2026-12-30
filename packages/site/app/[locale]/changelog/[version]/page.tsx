import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { ReleaseDetail, type ReleaseRecord } from "@/components/changelog/release-detail";
import { ChangelogReleaseJsonLd } from "@/components/seo/structured-data";
import { releaseCapture } from "@/lib/changelog/captures";
import {
  loadChangelogReleaseByTag,
  loadChangelogReleases,
  loadReleasePullRequests,
} from "@/lib/changelog/github-client";
import { compareReleaseTags, releaseSummary } from "@/lib/changelog/release-markdown";
import { listHref, title as releaseTitle, toReleaseView } from "@/lib/changelog/timeline";
import {
  COMPOZY_REPOSITORY,
  type ChangelogRelease,
  type ChangelogReleaseLookup,
  type ChangelogReleasesResult,
} from "@/lib/changelog/types";
import { createPageMetadata } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export const revalidate = 300;

/** Leave room for the root ` | CompozyOS` title suffix (+12 chars) within 60 chars. */
const MAX_RELEASE_TITLE_LENGTH = 48;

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

function releaseMetaTitle(version: string, headline: string | null, locale: Locale): string {
  const trimmed = headline?.trim();
  if (!trimmed) return m.site_meta_release({ version }, { locale });
  const combined = `${version}: ${trimmed}`;
  if (combined.length <= MAX_RELEASE_TITLE_LENGTH) return combined;
  const budget = MAX_RELEASE_TITLE_LENGTH - version.length - 3;
  if (budget < 12) return m.site_meta_release({ version }, { locale });
  const candidate = trimmed.slice(0, budget + 1);
  const boundary = candidate.lastIndexOf(" ");
  const clipped = (boundary > 8 ? candidate.slice(0, boundary) : trimmed.slice(0, budget)).trim();
  return `${version}: ${clipped}…`;
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const [{ version, locale: segment }, result] = await Promise.all([
    params,
    loadChangelogReleases(),
  ]);
  const lookup = await resolveRelease(result, version);
  if (lookup.status === "unavailable") throwUnavailable(lookup.error);
  const locale = siteLocale(segment);
  if (lookup.status === "missing") {
    return {
      title: m.site_meta_release_missing({}, { locale }),
      description: m.site_meta_release_summary({}, { locale }),
      robots: { index: false, follow: false },
    };
  }

  const release = lookup.release;
  const view = toReleaseView(release);
  const metadata = createPageMetadata({
    locale,
    title: releaseMetaTitle(release.version, view.headline, locale),
    description: releaseSummary(release.body, release.name, release.version, locale),
    path: `/changelog/${encodeURIComponent(release.version)}`,
    type: "article",
  });
  return {
    ...metadata,
    alternates: {
      ...metadata.alternates,
      types: { "application/rss+xml": sitePath("/changelog/feed.xml", locale) },
    },
  };
}

export default async function ChangelogReleasePage({ params }: PageProps) {
  const [{ version, locale: segment }, result] = await Promise.all([
    params,
    loadChangelogReleases(),
  ]);
  const lookup = await resolveRelease(result, version);
  if (lookup.status === "unavailable") throwUnavailable(lookup.error);
  if (lookup.status === "missing") notFound();
  const locale = siteLocale(segment);
  const release = lookup.release;
  const view = toReleaseView(release);
  const capture = releaseCapture(release.version, locale);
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
    <>
      <ChangelogReleaseJsonLd
        locale={locale}
        version={release.version}
        title={releaseTitle(view, locale)}
        description={releaseSummary(release.body, release.name, release.version, locale)}
        datePublished={release.publishedAt}
        releaseUrl={release.url}
        image={
          capture
            ? {
                url: capture.src,
                width: capture.width,
                height: capture.height,
                alt: capture.alt,
              }
            : undefined
        }
        contributors={record.contributors.map(person => ({
          name: person.login,
          url: person.url,
        }))}
      />
      <ReleaseDetail locale={locale} release={view} line={line} record={record} back={back} />
    </>
  );
}
