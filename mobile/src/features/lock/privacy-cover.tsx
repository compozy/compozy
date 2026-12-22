import { StyleSheet, View } from "react-native";

import { BrandMark } from "@/features/auth/brand";

/**
 * Covers the app while it is inactive, so the app switcher snapshot shows no
 * content (`_uiux.md` app lock rule). The cover is opaque: a blur would still show
 * the shape and color of what is behind it. Android also needs FLAG_SECURE on the
 * window, which the app lock sets (`setSecureRecents`).
 */
export function PrivacyCover() {
  return (
    <View
      testID="privacy-cover"
      style={StyleSheet.absoluteFill}
      className="items-center justify-center bg-background"
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
    >
      <BrandMark size={72} />
    </View>
  );
}
