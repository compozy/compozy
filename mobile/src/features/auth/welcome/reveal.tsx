import type { ReactNode } from "react";
import type { StyleProp, ViewStyle } from "react-native";
import Animated, { useAnimatedStyle, type SharedValue } from "react-native-reanimated";

import { revealPose } from "./scene-math";

/** Brings its content in at `delay` ms of the scene. A scene without an entrance shows it at once. */
export function Reveal({
  ms,
  delay,
  style,
  children,
}: {
  ms: SharedValue<number>;
  delay: number;
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
}) {
  const shown = useAnimatedStyle(() => revealPose(ms.value, delay));
  return <Animated.View style={[style, shown]}>{children}</Animated.View>;
}
