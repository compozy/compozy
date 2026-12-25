import { PHASE_PRODUCTION_BUILD } from "next/constants";

import { loadChangelogReleases } from "./github-client";
import type { ChangelogRelease } from "./types";

/**
 * True on the deployed site, where the next render replaces the stored copy of a page. A build and
 * `next dev` have no copy to keep, and an error in a build stops the deployment.
 */
export function replacesStoredCopy(): boolean {
  return process.env.NODE_ENV === "production" && process.env.NEXT_PHASE !== PHASE_PRODUCTION_BUILD;
}

/**
 * The published releases for a page or a file that Next.js stores. When GitHub does not answer, the
 * deployed site throws: Next.js then keeps the last good copy and tries again. A build and
 * `next dev` get `null`, and the caller renders without the releases.
 */
export async function loadReleasesForStoredCopy(): Promise<ChangelogRelease[] | null> {
  const result = await loadChangelogReleases();
  if (result.status === "ready") return result.releases;
  const message = `GitHub releases are unavailable: ${result.error.message}`;
  if (replacesStoredCopy()) throw new Error(message);
  console.warn(message);
  return null;
}
