import { loadReleasesForStoredCopy } from "../changelog/stored-releases";
import { selectDesktopRelease, type DesktopRelease } from "./desktop-downloads";

/**
 * Resolves the desktop downloads from the GitHub releases. A build without GitHub links the
 * latest-release page. The deployed site keeps the last good page instead.
 */
export async function getDesktopRelease(): Promise<DesktopRelease> {
  return selectDesktopRelease((await loadReleasesForStoredCopy()) ?? []);
}
