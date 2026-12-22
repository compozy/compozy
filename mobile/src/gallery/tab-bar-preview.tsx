import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon, Text } from "@/components/ui";
import type { ShellFeatures } from "@/features/shell/start-route";
import { needsYouBadge, visibleTabs, type TabName } from "@/features/shell/tabs";

export interface TabBarPreviewProps {
  features: Pick<ShellFeatures, "needsYou">;
  selected: TabName;
  /** Items that wait for an answer. The badge hides at 0. */
  needsYouCount?: number;
}

/**
 * The tabs of M3 as a drawing. The app renders `NativeTabs`, which the system draws.
 * Labels, order, and badge come from the same model as the app.
 */
export function TabBarPreview({ features, selected, needsYouCount = 0 }: TabBarPreviewProps) {
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const badge = needsYouBadge(needsYouCount);
  return (
    <View
      className="flex-row border-t border-line-soft bg-background pt-2"
      style={{ paddingBottom: Math.max(insets.bottom, 8) }}
      accessibilityRole="tablist"
    >
      {visibleTabs(features, locale).map(tab => {
        const active = tab.name === selected;
        const tabBadge = tab.name === "needs-you" ? badge : undefined;
        return (
          <View
            key={tab.name}
            className="flex-1 items-center gap-1"
            accessible
            accessibilityRole="tab"
            accessibilityState={{ selected: active }}
            accessibilityLabel={tabBadge ? `${tab.label}, ${tabBadge}` : tab.label}
          >
            <View>
              <Icon icon={tab.icon} size={23} color={active ? "fg-strong" : "muted-foreground"} />
              {tabBadge && (
                <View className="absolute -top-1 left-3.5 min-h-4.25 min-w-4.25 items-center justify-center rounded-pill bg-attn px-1">
                  <Text variant="count" weight="semibold" tone="inverse">
                    {tabBadge}
                  </Text>
                </View>
              )}
            </View>
            <Text variant="count" tone={active ? "strong" : "muted"}>
              {tab.label}
            </Text>
          </View>
        );
      })}
    </View>
  );
}
