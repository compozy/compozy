import { useLocale } from "@compozy/i18n/react";
import { NativeTabs } from "expo-router/native-tabs";
import type { ImageSourcePropType } from "react-native";

import { usePasswordCount } from "@/features/credentials/credentials-context";
import { useNeedsYouCount } from "@/features/needs-you/needs-you-context";
import { SHELL_FEATURES } from "@/features/shell/start-route";
import { needsYouBadge, visibleTabs, type TabName } from "@/features/shell/tabs";
import { SANS_FONT } from "@/theme/fonts";
import { useThemeColor } from "@/theme/use-theme-color";

// The Lucide glyphs of the web rail as template images, so the system tints them on both platforms.
// `TabBarPreview` draws the same four from `visibleTabs`.
const TAB_ICONS = {
  sessions: require("../../../assets/tabs/messages-square.png"),
  "needs-you": require("../../../assets/tabs/hand.png"),
  computers: require("../../../assets/tabs/monitor.png"),
  settings: require("../../../assets/tabs/settings.png"),
} as const satisfies Record<TabName, ImageSourcePropType>;

const LABEL = { fontFamily: SANS_FONT, fontSize: 11.5, fontWeight: "500" } as const;

/** US-001.AC-1: after a sign-in or a purchase, `RootStack` opens the tabs on the computers. */
export const unstable_settings = { anchor: "computers" };

/** M3 tab bar. The badge counts the requests that wait on every computer (US-017.AC-2). */
export default function TabsLayout() {
  const locale = useLocale();
  const tint = useThemeColor("fg-strong");
  const idle = useThemeColor("muted-foreground");
  const background = useThemeColor("background");
  const line = useThemeColor("line-soft");
  const indicator = useThemeColor("surface-2");
  const attention = useThemeColor("attn");
  const badge = needsYouBadge(useNeedsYouCount() + usePasswordCount());
  return (
    <NativeTabs
      tintColor={tint}
      iconColor={{ default: idle, selected: tint }}
      labelStyle={{ default: { ...LABEL, color: idle }, selected: { ...LABEL, color: tint } }}
      indicatorColor={indicator}
      badgeBackgroundColor={attention}
      badgeTextColor={background}
      shadowColor={line}
      labelVisibilityMode="labeled"
      backgroundColor={process.env.EXPO_OS === "android" ? background : undefined}
    >
      {visibleTabs(SHELL_FEATURES, locale).map(tab => (
        <NativeTabs.Trigger key={tab.name} name={tab.name}>
          <NativeTabs.Trigger.Icon src={TAB_ICONS[tab.name]} renderingMode="template" />
          <NativeTabs.Trigger.Label>{tab.label}</NativeTabs.Trigger.Label>
          {tab.name === "needs-you" && badge && (
            <NativeTabs.Trigger.Badge>{badge}</NativeTabs.Trigger.Badge>
          )}
        </NativeTabs.Trigger>
      ))}
    </NativeTabs>
  );
}
