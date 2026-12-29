import {
  BARE_SYMBOL_GROWTH,
  BODY_FILL,
  EMOJI_SCALE,
  FALLBACK_SYMBOL_COLOR,
  ICON_SCALE,
  agentAvatarAppearance,
  defaultedAgentAppearance,
  humanizeAgentSlug,
  identityColorsFor,
  identityInkOn,
  identitySurfaceFor,
  identitySurfaceRgb,
  type AgentAppearance,
  type AgentAvatarAppearance,
  type AgentAvatarState,
  type IdentityTheme,
} from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_ui";
import { useLocale } from "@compozy/i18n/react";
import { memo, useEffect, type ReactNode } from "react";
import { Text as NativeText, View } from "react-native";
import Animated, {
  cancelAnimation,
  Easing,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withRepeat,
  withTiming,
} from "react-native-reanimated";
import { useUniwind } from "uniwind";

import { faceMarks, type GeneratedAppearance } from "./agent-face-marks";
import { FaceFigure } from "./face-figure";
import { HeadFigure } from "./head-figure";
import { LucideSymbol } from "./lucide-symbol";

/** The spoken state. An unknown state adds no word. */
function stateLabel(state: AgentAvatarState, locale: Locale): string {
  switch (state) {
    case "working":
      return m.mobile_ui_face_working({}, { locale });
    case "needs-you":
      return m.mobile_ui_face_needs_you({}, { locale });
    case "failed":
      return m.mobile_ui_face_failed({}, { locale });
    case "paused":
      return m.mobile_ui_face_paused({}, { locale });
    case "idle":
      return m.mobile_ui_face_idle({}, { locale });
    case "starting":
      return m.mobile_ui_face_starting({}, { locale });
    case "unknown":
      return "";
  }
}

/** Below this size a face stays still: a list row already spins its state glyph. */
const BREATH_MIN_SIZE = 28;
const BREATH = { duration: 1400, easing: Easing.inOut(Easing.quad) };

export type AgentFaceState = AgentAvatarState;

export interface AgentFaceAgent {
  name: string;
  /** The daemon's `resolved_appearance`. `parseAgentAppearance` reads the wire object. */
  appearance?: AgentAppearance | null;
}

export interface AgentFaceProps {
  agent: AgentFaceAgent;
  /** Width and height in points. */
  size: number;
  /** The face shows the state with its expression. */
  state?: AgentFaceState;
  /** Hides the face from screen readers. Use it when the text beside it names the agent. */
  decorative?: boolean;
}

function GeneratedFace({
  appearance,
  size,
  state,
  theme,
}: {
  appearance: GeneratedAppearance;
  size: number;
  state: AgentAvatarState;
  theme: IdentityTheme;
}) {
  const drawn = Math.round(size * BODY_FILL);
  const offset = (size - drawn) / 2;
  return (
    <FaceFigure
      face={faceMarks(appearance, state, theme)}
      size={drawn}
      style={{ position: "absolute", left: offset, top: offset }}
    />
  );
}

/** A slow, small breath for an agent that works. It stands still under Reduce Motion. */
function Breathing({ children }: { children: ReactNode }) {
  const reduceMotion = useReducedMotion();
  const scale = useSharedValue(1);

  useEffect(() => {
    if (reduceMotion) return;
    scale.value = withRepeat(withTiming(1.05, BREATH), -1, true);
    return () => cancelAnimation(scale);
  }, [reduceMotion, scale]);

  const breath = useAnimatedStyle(() => ({ transform: [{ scale: scale.value }] }));
  return (
    <Animated.View style={[{ width: "100%", height: "100%" }, breath]}>{children}</Animated.View>
  );
}

function SymbolFace({
  appearance,
  size,
  theme,
}: {
  appearance: Extract<AgentAvatarAppearance, { avatar: "icon" | "emoji" }>;
  size: number;
  theme: IdentityTheme;
}) {
  const color = appearance.color ?? FALLBACK_SYMBOL_COLOR;
  const surface = identitySurfaceFor(theme);
  const bare = appearance.background === "none";
  const plate = bare ? null : identityColorsFor(color, surface);
  const ink = plate?.fg ?? identityInkOn(color, identitySurfaceRgb(surface)).fg;
  // Without its plate the symbol fills more of the box.
  const scale =
    (appearance.avatar === "icon" ? ICON_SCALE : EMOJI_SCALE) * (bare ? BARE_SYMBOL_GROWTH : 1);
  const drawn = size * scale;
  return (
    <View
      className="size-full items-center justify-center"
      style={{ borderRadius: size * 0.28, backgroundColor: plate?.bg }}
    >
      {appearance.avatar === "icon" ? (
        <LucideSymbol name={appearance.icon} size={drawn} color={ink} />
      ) : (
        <NativeText
          allowFontScaling={false}
          style={{ fontSize: drawn, lineHeight: Math.ceil(drawn * 1.25), textAlign: "center" }}
        >
          {appearance.emoji}
        </NativeText>
      )}
    </View>
  );
}

/**
 * The face of an agent: the same character, generated blob, icon, or emoji that the web app draws.
 * A face without a saved appearance comes from the agent name, so it is stable on every device.
 */
export const AgentFace = memo(function AgentFace({
  agent,
  size,
  state = "idle",
  decorative = false,
}: AgentFaceProps) {
  const locale = useLocale();
  const theme: IdentityTheme = useUniwind().theme === "dark" ? "dark" : "light";
  const appearance = agentAvatarAppearance(
    defaultedAgentAppearance(agent.appearance, agent.name),
    agent.name
  );
  const label = [humanizeAgentSlug(agent.name), stateLabel(state, locale)]
    .filter(Boolean)
    .join(", ");
  const access = decorative
    ? ({
        accessibilityElementsHidden: true,
        importantForAccessibility: "no-hide-descendants",
      } as const)
    : ({ accessible: true, accessibilityRole: "image", accessibilityLabel: label } as const);
  let face: ReactNode;
  if (appearance.avatar === "character")
    face = <HeadFigure look={appearance} size={size} state={state} theme={theme} />;
  else if (appearance.avatar === "generated")
    face = <GeneratedFace appearance={appearance} size={size} state={state} theme={theme} />;
  else face = <SymbolFace appearance={appearance} size={size} theme={theme} />;
  const hasExpression = appearance.avatar === "character" || appearance.avatar === "generated";
  const breathes = hasExpression && state === "working" && size >= BREATH_MIN_SIZE;
  return (
    <View {...access} style={{ width: size, height: size }}>
      {breathes ? <Breathing>{face}</Breathing> : face}
    </View>
  );
});
