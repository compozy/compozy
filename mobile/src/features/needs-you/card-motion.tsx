import type { ReactNode } from "react";
import type { LayoutChangeEvent } from "react-native";
import Animated, { FadeOut, LinearTransition, ReduceMotion } from "react-native-reanimated";

/** `--duration-slow` and `--duration-fast`. */
const CARD_MOVE = LinearTransition.duration(260).reduceMotion(ReduceMotion.System);
const CARD_LEAVE = FadeOut.duration(120).reduceMotion(ReduceMotion.System);

/** Moves a card of the queue when a card above it leaves. `onLayout` reports each move. */
export function CardMotion({
  onLayout,
  children,
}: {
  onLayout?(event: LayoutChangeEvent): void;
  children: ReactNode;
}) {
  return (
    <Animated.View layout={CARD_MOVE} exiting={CARD_LEAVE} onLayout={onLayout}>
      {children}
    </Animated.View>
  );
}
