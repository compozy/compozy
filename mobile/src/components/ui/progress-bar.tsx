import { useEffect } from "react";
import { View } from "react-native";
import Animated, {
  Easing,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withTiming,
} from "react-native-reanimated";

import { cn } from "@/lib/cn";

const FILL = {
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
} as const;

// `--duration-slow` and `--ease-out` of the shared tokens.
const MOTION = { duration: 260, easing: Easing.bezier(0.22, 1, 0.36, 1) };

export interface ProgressBarProps {
  /** Share of the whole, 0 to 1. */
  value: number;
  tone?: keyof typeof FILL;
  /** What the bar measures. Without it the text beside the bar has to say the value. */
  label?: string;
}

/** A thin bar for a plan, a context window, or a usage limit. */
export function ProgressBar({ value, tone = "success", label }: ProgressBarProps) {
  const share = Number.isFinite(value) ? Math.min(1, Math.max(0, value)) : 0;
  const reduceMotion = useReducedMotion();
  const drawn = useSharedValue(share);

  useEffect(() => {
    drawn.value = reduceMotion ? share : withTiming(share, MOTION);
  }, [drawn, reduceMotion, share]);

  const width = useAnimatedStyle(() => ({ width: `${drawn.value * 100}%` }));
  const access = label
    ? ({
        accessible: true,
        accessibilityRole: "progressbar",
        accessibilityLabel: label,
        accessibilityValue: { min: 0, max: 100, now: Math.round(share * 100) },
      } as const)
    : ({
        accessibilityElementsHidden: true,
        importantForAccessibility: "no-hide-descendants",
      } as const);
  return (
    <View {...access} className="h-1 w-full overflow-hidden rounded-pill bg-bar-fill">
      <Animated.View style={[{ height: "100%" }, width]}>
        <View className={cn("flex-1 rounded-pill", FILL[tone])} />
      </Animated.View>
    </View>
  );
}
