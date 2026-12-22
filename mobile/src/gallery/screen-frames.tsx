import ChevronLeft from "lucide-react-native/icons/chevron-left";
import type { ReactNode } from "react";
import { Platform, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon, Text } from "@/components/ui";
import { SHELL_FEATURES } from "@/features/shell/start-route";
import type { TabName } from "@/features/shell/tabs";

import { TabBarPreview } from "./tab-bar-preview";

/**
 * Stands in for the native header and tab bar around a tab screen. Expo Router draws
 * the real ones, and it cannot run inside Storybook.
 */
export function TabScreenFrame({
  title,
  tab,
  needsYouCount,
  actions,
  children,
}: {
  title: string;
  tab: TabName;
  /** Badge of the "Needs you" tab. */
  needsYouCount?: number;
  /** Buttons that the native header shows at its end. */
  actions?: ReactNode;
  children: ReactNode;
}) {
  const insets = useSafeAreaInsets();
  return (
    <View className="flex-1" style={{ paddingTop: insets.top }}>
      <View className="flex-row items-center justify-between pb-2 pl-4 pr-2 pt-2">
        <Text variant="display" tone="strong" accessibilityRole="header">
          {title}
        </Text>
        {actions}
      </View>
      <View className="flex-1">{children}</View>
      <TabBarPreview features={SHELL_FEATURES} selected={tab} needsYouCount={needsYouCount} />
    </View>
  );
}

/** Stands in for the native header of a screen that opens over another one. */
export function StackScreenFrame({
  title,
  back,
  children,
}: {
  title: string;
  /** Title of the screen that the back button returns to. */
  back: string;
  children: ReactNode;
}) {
  const insets = useSafeAreaInsets();
  return (
    <View className="flex-1" style={{ paddingTop: insets.top }}>
      <View className="min-h-11 flex-row items-center px-2">
        <View className="flex-1 flex-row items-center">
          <Icon icon={ChevronLeft} size={24} />
          <Text variant="body" numberOfLines={1}>
            {back}
          </Text>
        </View>
        <Text variant="body" weight="semibold" accessibilityRole="header">
          {title}
        </Text>
        <View className="flex-1" />
      </View>
      <View className="flex-1">{children}</View>
    </View>
  );
}

/**
 * Shows the content of a sheet at the bottom of a dimmed screen. It is a plain view, not the native
 * `formSheet`: the height, the scroll, the keyboard, and the background of the real sheet need a
 * check in the app.
 */
export function SheetFrame({ children }: { children: ReactNode }) {
  const insets = useSafeAreaInsets();
  return (
    <View className="flex-1 justify-end bg-overlay-scrim">
      <View
        className="overflow-hidden rounded-t-sheet border-t border-line bg-background"
        // The iOS sheet keeps this space, so `Sheet` leaves it out there.
        style={{ paddingBottom: Platform.OS === "ios" ? insets.bottom : 0 }}
      >
        <View className="absolute inset-x-0 top-2 z-10 items-center">
          <View className="h-1.25 w-9.5 rounded-pill bg-line" />
        </View>
        {children}
      </View>
    </View>
  );
}
