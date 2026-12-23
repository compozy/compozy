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

/**
 * Opens a web page in the in-app browser sheet. The URL of a pull request comes from the computer, so
 * a URL that is not `http` or `https` opens nothing.
 */
export function openLink(url: string): void {
  if (!/^https?:\/\//i.test(url)) return;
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
