export interface PhoneAppLink {
  store: "apple" | "google_play";
  label: string;
  href: string;
}

export interface PhoneAppListings {
  /** Numeric ID that App Store Connect assigns to the listing. */
  appStoreId: string | null;
  /** Android package name of the listing. */
  googlePlayPackage: string | null;
}

/**
 * Public store listings of the phone app. A value stays null until its listing is public, because
 * the store address opens an error page before that. The Google Play package is `com.compozy.app`.
 */
const PUBLISHED_LISTINGS: PhoneAppListings = { appStoreId: null, googlePlayPackage: null };

/** Store pages of the phone app. Store names are brand names and stay the same in every locale. */
export function phoneAppLinks(listings: PhoneAppListings = PUBLISHED_LISTINGS): PhoneAppLink[] {
  const links: PhoneAppLink[] = [];
  if (listings.appStoreId) {
    links.push({
      store: "apple",
      label: /* i18n-keep: store brand name */ "App Store",
      href: `https://apps.apple.com/app/id${listings.appStoreId}`,
    });
  }
  if (listings.googlePlayPackage) {
    links.push({
      store: "google_play",
      label: /* i18n-keep: store brand name */ "Google Play",
      href: `https://play.google.com/store/apps/details?id=${listings.googlePlayPackage}`,
    });
  }
  return links;
}
