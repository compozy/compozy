import { useEffect } from "react";
import { View } from "react-native";
import Animated, {
  cancelAnimation,
  Easing,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withRepeat,
  withTiming,
} from "react-native-reanimated";

import { cn } from "@/lib/cn";

export interface SkeletonProps {
  className?: string;
}

/**
 * A loading placeholder block. It pulses unless the system asks for reduced motion.
 * Screen readers skip it: the owning list announces the loading state. The fill is stronger than on
 * the web, because `surface-2` disappears on a card in the dark theme.
 */
export function Skeleton({ className }: SkeletonProps) {
  const reduceMotion = useReducedMotion();
  const opacity = useSharedValue(1);

  useEffect(() => {
    if (reduceMotion) {
      opacity.value = 0.7;
      return;
    }
    opacity.value = withRepeat(
      withTiming(0.45, { duration: 900, easing: Easing.inOut(Easing.quad) }),
      -1,
      true
    );
    return () => cancelAnimation(opacity);
  }, [reduceMotion, opacity]);

  const pulse = useAnimatedStyle(() => ({ opacity: opacity.value }));

  return (
    <Animated.View
      style={pulse}
      importantForAccessibility="no-hide-descendants"
      accessibilityElementsHidden
    >
      <View className={cn("rounded-md bg-line-strong", className)} />
    </Animated.View>
  );
}

/** A skeleton with the geometry of a session row: glyph column, title and time, face and meta. */
export function SkeletonRow() {
  return (
    <View className="flex-row py-2.25 pr-4">
      <View className="w-10.5 items-center pt-1.25">
        <Skeleton className="size-3.5 rounded-pill" />
      </View>
      <View className="flex-1 gap-2.5 pt-1">
        <View className="flex-row items-center justify-between gap-6">
          <View className="flex-1">
            <Skeleton className="h-3.75 w-3/5" />
          </View>
          <Skeleton className="h-3 w-6" />
        </View>
        <View className="flex-row items-center gap-1.75">
          <Skeleton className="size-4.75 rounded-pill" />
          <View className="flex-1">
            <Skeleton className="h-3 w-2/5" />
          </View>
        </View>
      </View>
    </View>
  );
}
