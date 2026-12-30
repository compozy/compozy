import * as m from "@compozy/i18n/messages/site_changelog";
import type { Locale } from "@compozy/i18n";

/**
 * Product captures for the releases they show. GitHub release notes carry no images, so the
 * site keeps this map by version. Archived images stay in the changelog when product pages change.
 * A release without an entry shows no image.
 */
export interface ReleaseCapture {
  src: string;
  alt: string;
  width: number;
  height: number;
}

const captures = (locale: Locale): Record<string, ReleaseCapture> => ({
  "v0.5.5": {
    src: "/images/changelog/app-marketplace.jpg",
    alt: m.site_changelog_capture_market({}, { locale }),
    width: 3200,
    height: 2000,
  },
  "v0.5.1": {
    src: "/images/changelog/s-heartbeat.jpg",
    alt: m.site_changelog_capture_schedule({}, { locale }),
    width: 3200,
    height: 2000,
  },
  "v0.5.0": {
    src: "/images/changelog/s-agents.jpg",
    alt: m.site_changelog_capture_grid({}, { locale }),
    width: 2400,
    height: 1500,
  },
  "v0.4.0": {
    src: "/images/changelog/board.jpg",
    alt: m.site_changelog_capture_board({}, { locale }),
    width: 2400,
    height: 1500,
  },
  "v0.3.0-beta.38": {
    src: "/images/changelog/s-workspaces.jpg",
    alt: m.site_changelog_capture_projects({}, { locale }),
    width: 2400,
    height: 1500,
  },
});

export function releaseCapture(version: string, locale: Locale = "en"): ReleaseCapture | undefined {
  return captures(locale)[version];
}
