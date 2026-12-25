import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_ui";
import * as Clipboard from "expo-clipboard";
import { AccessibilityInfo, Alert } from "react-native";

import { openLink } from "@/lib/links";

async function copyLink(url: string): Promise<void> {
  const locale = getLocale();
  // The clipboard answers false when the system refused the text.
  if (await Clipboard.setStringAsync(url).catch(() => false)) {
    AccessibilityInfo.announceForAccessibility(m.mobile_ui_link_copied({}, { locale }));
    return;
  }
  Alert.alert(m.mobile_ui_couldnt_copy_link({}, { locale }));
}

/** Shows where a link of an agent goes, before the user opens or copies it. */
export function showLinkMenu(url: string): void {
  const locale = getLocale();
  Alert.alert(m.mobile_ui_link_address({}, { locale }), url, [
    { text: m.mobile_ui_cancel({}, { locale }), style: "cancel" },
    { text: m.mobile_ui_copy_link({}, { locale }), onPress: () => void copyLink(url) },
    { text: m.mobile_ui_open_link({}, { locale }), onPress: () => openLink(url) },
  ]);
}
