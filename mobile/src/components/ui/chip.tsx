import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { cn } from "@/lib/cn";

import { Icon, type IconComponent } from "./icon";
import { Text } from "./text";

// The chip draws at 36 pt. The slop keeps its touch target at 44 pt.
const HIT_SLOP = { top: 4, bottom: 4, left: 2, right: 2 };

export interface ChipProps {
  label: string;
  icon?: IconComponent;
  /** A face or a mark before the label. It takes the place of `icon`. */
  leading?: ReactNode;
  /** A count or a chevron after the label. */
  trailing?: ReactNode;
  /** The chip is on: an active filter, the picked option. */
  selected?: boolean;
  onPress?: () => void;
  /** Says more than the label, for example what a press opens. */
  accessibilityLabel?: string;
  testID?: string;
}

/** A compact pill for a choice or a filter. It is plain content without `onPress`. */
export function Chip({
  label,
  icon,
  leading,
  trailing,
  selected = false,
  onPress,
  accessibilityLabel,
  testID,
}: ChipProps) {
  const content = (
    <>
      {leading ?? (icon && <Icon icon={icon} size={15} color={selected ? "background" : "fg-2"} />)}
      <Text
        variant="meta"
        weight="medium"
        tone={selected ? "inverse" : "default"}
        numberOfLines={1}
        className="shrink"
      >
        {label}
      </Text>
      {trailing}
    </>
  );
  const shape = cn(
    "min-h-9 max-w-full shrink flex-row items-center gap-1.75 rounded-pill px-3.25 py-1",
    selected ? "bg-fg-strong" : "bg-surface-2"
  );
  if (!onPress) {
    return (
      <View testID={testID} className={shape}>
        {content}
      </View>
    );
  }
  return (
    <Pressable
      testID={testID}
      hitSlop={HIT_SLOP}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? label}
      accessibilityState={{ selected }}
      onPress={onPress}
      className={cn(shape, selected ? "active:opacity-85" : "active:bg-selected")}
    >
      {content}
    </Pressable>
  );
}
