import type { ReactNode } from "react";
import { Pressable } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

const SIZE = 28;
const EDGE = 12;
const GAP = 8;

/**
 * A round control of the gallery. It sits in the corner beside the home indicator, where a screen
 * shows no content. `slot` is its place from the edge.
 */
export function GallerySwitch({
  slot,
  label,
  onPress,
  children,
}: {
  slot: number;
  label: string;
  onPress(): void;
  children: ReactNode;
}) {
  const insets = useSafeAreaInsets();
  return (
    <Pressable
      className="absolute items-center justify-center rounded-pill border border-line bg-elevated active:bg-surface-2"
      style={{
        width: SIZE,
        height: SIZE,
        left: EDGE + slot * (SIZE + GAP),
        bottom: Math.max(4, (insets.bottom - SIZE) / 2),
      }}
      hitSlop={{ top: 6, bottom: 6, left: GAP / 2, right: GAP / 2 }}
      accessibilityRole="button"
      accessibilityLabel={label}
      onPress={onPress}
    >
      {children}
    </Pressable>
  );
}
