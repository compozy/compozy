export interface PhoneAppLink {
  store: "apple" | "google_play";
  label: string;
  href: string;
}

/**
 * Numeric ID of the CompozyOS listing in the App Store. App Store Connect assigns it.
 * The App Store link stays hidden until the ID is set, because no other address opens the listing.
 */
const APP_STORE_ID: string | null = null;

const GOOGLE_PLAY_PACKAGE = "com.compozy.app";

/** Store pages of the phone app. Store names are brand names and stay the same in every locale. */
export function phoneAppLinks(appStoreId: string | null = APP_STORE_ID): PhoneAppLink[] {
  const googlePlay: PhoneAppLink = {
    store: "google_play",
    label: /* i18n-keep: store brand name */ "Google Play",
    href: `https://play.google.com/store/apps/details?id=${GOOGLE_PLAY_PACKAGE}`,
  };
  if (!appStoreId) return [googlePlay];
  return [
    {
      store: "apple",
      label: /* i18n-keep: store brand name */ "App Store",
      href: `https://apps.apple.com/app/id${appStoreId}`,
    },
    googlePlay,
  ];
}
