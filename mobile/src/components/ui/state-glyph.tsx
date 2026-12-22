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
import Svg, { Circle, Path, Rect } from "react-native-svg";

import { useThemeColor, type ThemeColorToken } from "@/theme/use-theme-color";

export type StateGlyphState =
  | "running"
  | "queued"
  | "delegated"
  | "monitoring"
  | "done"
  | "attention"
  | "failed"
  | "stopped"
  | "idle";

const STATE_COLOR: Record<StateGlyphState, ThemeColorToken> = {
  running: "success",
  queued: "indicator",
  delegated: "info",
  monitoring: "warning",
  done: "success",
  attention: "attn",
  failed: "destructive",
  stopped: "subtle",
  idle: "subtle",
};

// The geometry of `StateGlyph` in packages/ui. Every state shares one 16-unit box, so the labels
// beside the glyphs align from row to row.
const RING_RADIUS = 6.25;
const RING_LENGTH = 2 * Math.PI * RING_RADIUS;
const SPIN_MS = 1000;

function Mark({ state, canvas, color }: { state: StateGlyphState; canvas: string; color: string }) {
  const ring = <Circle cx={8} cy={8} r={RING_RADIUS} />;
  switch (state) {
    case "running":
      return (
        <>
          <Circle cx={8} cy={8} r={RING_RADIUS} strokeOpacity={0.22} />
          <Circle
            cx={8}
            cy={8}
            r={RING_RADIUS}
            strokeDasharray={[RING_LENGTH / 4, RING_LENGTH]}
            strokeLinecap="round"
          />
        </>
      );
    case "queued":
      return <Circle cx={8} cy={8} r={RING_RADIUS} strokeDasharray={[2.2, 2.2]} />;
    case "delegated":
      return (
        <>
          {ring}
          <Circle cx={8} cy={8} r={2.25} fill={color} stroke="none" />
        </>
      );
    case "monitoring":
      return (
        <>
          {ring}
          <Path d="M8 8l3.25-3.25" strokeLinecap="round" />
          <Circle cx={8} cy={8} r={1.5} fill={color} stroke="none" />
        </>
      );
    case "done":
      return (
        <>
          <Circle cx={8} cy={8} r={7} fill={color} stroke="none" />
          <Path
            d="M5 8.25l2 2 4-4.25"
            stroke={canvas}
            strokeWidth={1.75}
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </>
      );
    case "failed":
      return (
        <>
          {ring}
          <Path d="M6 6l4 4M10 6l-4 4" strokeLinecap="round" />
        </>
      );
    case "stopped":
      return <Rect x={4.5} y={4.5} width={7} height={7} rx={1.5} fill={color} stroke="none" />;
    case "attention":
    case "idle":
      return <Circle cx={8} cy={8} r={4} fill={color} stroke="none" />;
  }
}

export interface StateGlyphProps {
  state: StateGlyphState;
  size?: number;
  /** Name for screen readers. Omit it when a visible label beside the glyph says the state. */
  label?: string;
  /** A soft ring around the glyph, for the one row that waits for the user. */
  halo?: boolean;
}

/** One small mark for the state of a session. The running arc stands still under Reduce Motion. */
export function StateGlyph({ state, size = 14, label, halo = false }: StateGlyphProps) {
  const color = useThemeColor(STATE_COLOR[state]);
  const canvas = useThemeColor("background");
  const reduceMotion = useReducedMotion();
  const turn = useSharedValue(0);
  const spins = state === "running" && !reduceMotion;

  useEffect(() => {
    if (!spins) return;
    turn.value = 0;
    turn.value = withRepeat(withTiming(360, { duration: SPIN_MS, easing: Easing.linear }), -1);
    return () => cancelAnimation(turn);
  }, [spins, turn]);

  const spin = useAnimatedStyle(() => ({
    transform: [{ rotate: `${spins ? turn.value : 0}deg` }],
  }));

  const access = label
    ? ({ accessible: true, accessibilityRole: "image", accessibilityLabel: label } as const)
    : ({
        accessibilityElementsHidden: true,
        importantForAccessibility: "no-hide-descendants",
      } as const);
  return (
    <View {...access} className="items-center justify-center" style={{ width: size, height: size }}>
      {halo && <View className="absolute -inset-1 rounded-pill bg-attn-tint" />}
      <Animated.View style={spin}>
        <Svg
          width={size}
          height={size}
          viewBox="0 0 16 16"
          fill="none"
          stroke={color}
          strokeWidth={1.5}
        >
          <Mark state={state} canvas={canvas} color={color} />
        </Svg>
      </Animated.View>
    </View>
  );
}
