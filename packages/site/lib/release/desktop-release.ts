import { loadChangelogReleases } from "../changelog/github-client";
import { LATEST_RELEASE_URL, selectDesktopRelease, type DesktopRelease } from "./desktop-downloads";

/**
 * Resolves desktop downloads from the GitHub Releases API (cached with the
 * changelog's revalidation window). When GitHub is unavailable, every link
 * falls back to the always-current latest release page.
 */
export async function getDesktopRelease(): Promise<DesktopRelease> {
  const result = await loadChangelogReleases();
  if (result.status !== "ready") return { status: "fallback", releaseUrl: LATEST_RELEASE_URL };
  return selectDesktopRelease(result.releases);
}
