import { loadChangelogReleases } from "../changelog/github-client";
import { compareReleaseTags } from "../changelog/release-markdown";
import { replacesStoredCopy } from "../changelog/stored-releases";
import { CHANGELOG_REVALIDATE_SECONDS, type ChangelogRelease } from "../changelog/types";
import { LATEST_RELEASE_URL, STABLE_TAG_PATTERN, isStableRelease } from "./desktop-downloads";
import { FALLBACK_RELEASE_TAG } from "./release-fallback";

export interface CurrentRelease {
  tag: string;
  source: "github" | "fallback";
}

/**
 * Picks the highest stable tag of a release list. A prerelease is a candidate only when the list
 * has no stable release, so a new beta never becomes the default installation.
 */
export function selectCurrentReleaseTag(
  releases: ReadonlyArray<Pick<ChangelogRelease, "version" | "prerelease">>
): string | null {
  const stable = releases.filter(isStableRelease);
  let current: string | null = null;
  for (const { version } of stable.length > 0 ? stable : releases) {
    // Self-comparison doubles as a semver validity check for the first candidate.
    const comparison =
      current === null
        ? compareReleaseTags(version, version)
        : compareReleaseTags(version, current);
    if (comparison === null) continue;
    if (current === null || comparison > 0) current = version;
  }
  return current;
}

/** Reads the tag that GitHub's latest-release page redirects to. No token and no API quota. */
async function readLatestStableTag(): Promise<string | null> {
  try {
    const response = await fetch(LATEST_RELEASE_URL, {
      method: "HEAD",
      redirect: "manual",
      next: { revalidate: CHANGELOG_REVALIDATE_SECONDS },
    });
    const tag = /\/releases\/tag\/([^/?#]+)$/.exec(response.headers.get("location") ?? "")?.[1];
    if (tag && STABLE_TAG_PATTERN.test(tag)) return tag;
    console.error(`The latest-release page has no stable tag: GitHub answered ${response.status}`);
  } catch (error) {
    console.error("The latest-release page is unavailable: GitHub request failed", error);
  }
  return null;
}

/**
 * Resolves the newest stable CompozyOS release: from the release list, then from the redirect of
 * the latest-release page. When both fail, the deployed site throws and Next.js keeps the last good
 * installer and page. A build and `next dev` use the version of the checkout.
 */
export async function getCurrentRelease(): Promise<CurrentRelease> {
  const result = await loadChangelogReleases();
  const listed = result.status === "ready" ? selectCurrentReleaseTag(result.releases) : null;
  if (listed !== null) return { tag: listed, source: "github" };
  const reason = result.status === "ready" ? "it has no version tag" : result.error.message;
  console.error(`The GitHub release list gave no current release: ${reason}`);

  const latest = await readLatestStableTag();
  if (latest !== null) return { tag: latest, source: "github" };
  if (replacesStoredCopy()) throw new Error("The current CompozyOS release could not be read");
  return { tag: FALLBACK_RELEASE_TAG, source: "fallback" };
}
