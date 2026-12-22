import type { ReactNode } from "react";
import { Pressable, ScrollView, View } from "react-native";
import Animated, { FadeInDown, ReduceMotion } from "react-native-reanimated";

import { Text } from "@/components/ui";
import { cn } from "@/lib/cn";

const ENTER = FadeInDown.duration(120).reduceMotion(ReduceMotion.System);

/**
 * The panel above the field. It stays in the layout and not in a native menu, so the keyboard stays
 * open. It scrolls when the choices do not fit.
 */
export function ComposerMenu({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Animated.View entering={ENTER} accessibilityRole="menu" accessibilityLabel={label}>
      <View className="overflow-hidden rounded-xl border border-line bg-card shadow-card">
        <ScrollView
          className="max-h-64 grow-0"
          keyboardShouldPersistTaps="always"
          alwaysBounceVertical={false}
          contentContainerClassName="p-1.5"
        >
          {children}
        </ScrollView>
      </View>
    </Animated.View>
  );
}

export interface ComposerMenuItemProps {
  title: string;
  description: string;
  leading?: ReactNode;
  /** A command name reads as code. */
  code?: boolean;
  /** The best match. */
  active?: boolean;
  onPress(): void;
}

export function ComposerMenuItem({
  title,
  description,
  leading,
  code = false,
  active = false,
  onPress,
}: ComposerMenuItemProps) {
  return (
    <Pressable
      className={cn(
        "min-h-11 flex-row items-center gap-3 rounded-lg px-3 py-2 active:bg-selected",
        active && "bg-selected"
      )}
      accessibilityRole="menuitem"
      accessibilityLabel={description ? `${title}, ${description}` : title}
      onPress={onPress}
    >
      {leading}
      <View className="flex-1">
        <Text variant={code ? "mono" : "callout"} weight="medium" numberOfLines={1}>
          {title}
        </Text>
        {description !== "" && (
          <Text variant="meta" tone="muted" numberOfLines={1}>
            {description}
          </Text>
        )}
      </View>
    </Pressable>
  );
}
