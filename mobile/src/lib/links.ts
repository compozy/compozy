import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_errors";
import * as WebBrowser from "expo-web-browser";
import { Alert, Linking } from "react-native";

export const LINKS = {
  terms: "https://compozy.com/legal/terms",
  privacy: "https://compozy.com/legal/privacy",
  download: "https://compozy.com/download",
} as const;

/** Subscription pages of the stores. Both also open on the other platform, in the browser. */
export const STORE_SUBSCRIPTION_URL = {
  apple: "https://apps.apple.com/account/subscriptions",
  google_play: "https://play.google.com/store/account/subscriptions",
} as const;

export const SUPPORT_EMAIL = "support@compozy.com";

const WEB_PAGE = /^https?:\/\//i;
const EMAIL = /^mailto:/i;

/** True for a web page and for an email address. The phone opens nothing else from a computer. */
export function isOpenableLink(url: string): boolean {
  return WEB_PAGE.test(url) || EMAIL.test(url);
}

/**
 * Opens a web page in the in-app browser sheet, or a new message in the mail app. The URL of a pull
 * request and of a reply comes from the computer, so another kind of URL opens nothing.
 */
export function openLink(url: string): void {
  if (EMAIL.test(url)) {
    Linking.openURL(url).catch(() => {
      const email = url.replace(EMAIL, "").replace(/\?.*$/, "");
      Alert.alert(m.mobile_errors_write_to({ email }, { locale: getLocale() }));
    });
    return;
  }
  if (!WEB_PAGE.test(url)) return;
  void WebBrowser.openBrowserAsync(url).catch(() => {
    // The sheet can fail while another one is open. The system browser still works.
    void Linking.openURL(url).catch(() => undefined);
  });
}

/** Opens the store's subscription page in the store app, which an in-app browser cannot do. */
export function openStoreSubscriptions(url: string): void {
  Linking.openURL(url).catch(() => {
    const locale = getLocale();
    Alert.alert(
      m.mobile_errors_cant_open_store({}, { locale }),
      m.mobile_errors_open_subscriptions({}, { locale })
    );
  });
}

/** Opens a new message to support, or shows the address when the phone has no mail app. */
export function openSupport(): void {
  Linking.openURL(`mailto:${SUPPORT_EMAIL}`).catch(() => {
    const locale = getLocale();
    Alert.alert(
      m.mobile_errors_contact_support({}, { locale }),
      m.mobile_errors_write_to({ email: SUPPORT_EMAIL }, { locale })
    );
  });
}
