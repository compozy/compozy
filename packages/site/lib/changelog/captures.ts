import * as m from "@compozy/i18n/messages/site_changelog";
import type { Locale } from "@compozy/i18n";
import { ASSET } from "@/components/landing/assets";
import appMarketplace from "@/components/marketplace/assets/app-marketplace.jpg";

/**
 * Product captures for the releases they show. GitHub release notes carry no images, so the
 * site keeps this map by version; a release without an entry shows no image. Each entry reuses
 * the landing or marketplace copy of its capture, so one file serves every page that shows it.
 */
export interface ReleaseCapture {
  src: string;
  alt: string;
}

const captures = (locale: Locale): Record<string, ReleaseCapture> => ({
  "v0.5.5": {
    src: appMarketplace.src,
    alt: m.site_changelog_capture_market({}, { locale }),
  },
  "v0.5.1": {
    src: ASSET.heartbeat,
    alt: m.site_changelog_capture_schedule({}, { locale }),
  },
  "v0.5.0": {
    src: ASSET.agents,
    alt: m.site_changelog_capture_grid({}, { locale }),
  },
  "v0.4.0": {
    src: ASSET.board,
    alt: m.site_changelog_capture_board({}, { locale }),
  },
  "v0.3.0-beta.38": {
    src: ASSET.workspaces,
    alt: m.site_changelog_capture_projects({}, { locale }),
  },
});

export function releaseCapture(version: string, locale: Locale = "en"): ReleaseCapture | undefined {
  return captures(locale)[version];
}
