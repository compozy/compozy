import { View } from "react-native";
import Animated, { useAnimatedStyle, type SharedValue } from "react-native-reanimated";
import Svg, { Defs, LinearGradient, Rect, Stop } from "react-native-svg";

import { BrandMark } from "../brand";
import { DESIGN_WIDTH, SYMBOL_SIZE, symbolPose, type SceneFrame } from "./scene-math";
import { SCENE_BACKGROUND, WaveScene } from "./wave-scene";

/** The headline starts here in the design space. The art ends a little below it. */
const HEADLINE_TOP = 628;
/** The wave goes to black between these two lines, so the headline stays easy to read. */
const SHADE = { from: 486, to: 749, dark: { at: 0.68, opacity: 0.87 } };

/** The art keeps this height on a small phone and with large text. The screen scrolls then. */
export const MIN_ART_HEIGHT = 250;

export interface WelcomeStage {
  width: number;
  /** Height of the screen. The native splash centres the symbol in it. */
  screenHeight: number;
  /** Height above the headline. */
  artHeight: number;
}

/** The art fits above the headline and never grows. The wave takes the full width of the screen. */
export function welcomeFrame({ width, artHeight }: WelcomeStage): SceneFrame {
  const scale = Math.min(1, width / DESIGN_WIDTH, artHeight / HEADLINE_TOP);
  const top = artHeight - HEADLINE_TOP * scale;
  return { width, scale, top, height: Math.ceil(top + SHADE.to * scale) };
}

/** The symbol over the wave with six agents. Decorative: the headline says what the app does. */
export function WelcomeArt({
  stage,
  ms,
  onShown,
}: {
  stage: WelcomeStage;
  ms: SharedValue<number>;
  /** The symbol is on the screen, so the native splash can go. */
  onShown(): void;
}) {
  const frame = welcomeFrame(stage);
  const { screenHeight } = stage;
  const symbol = useAnimatedStyle(() => {
    const { y, scale } = symbolPose(frame, screenHeight, ms.value);
    return { transform: [{ translateY: y - SYMBOL_SIZE / 2 }, { scale }] };
  });
  const shadeTop = frame.top + SHADE.from * frame.scale;
  return (
    <View
      style={{ position: "absolute", left: 0, top: 0, width: stage.width, height: screenHeight }}
      pointerEvents="none"
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
    >
      <WaveScene frame={frame} ms={ms} screenHeight={screenHeight} />
      <Svg
        width={frame.width}
        height={frame.height - shadeTop}
        style={{ position: "absolute", left: 0, top: shadeTop }}
      >
        <Defs>
          <LinearGradient id="shade" x1="0" y1="0" x2="0" y2="1">
            <Stop offset={0} stopColor={SCENE_BACKGROUND} stopOpacity={0} />
            <Stop
              offset={SHADE.dark.at}
              stopColor={SCENE_BACKGROUND}
              stopOpacity={SHADE.dark.opacity}
            />
            <Stop offset={1} stopColor={SCENE_BACKGROUND} stopOpacity={1} />
          </LinearGradient>
        </Defs>
        <Rect width="100%" height="100%" fill="url(#shade)" />
      </Svg>
      <Animated.View
        style={[{ position: "absolute", left: (frame.width - SYMBOL_SIZE) / 2, top: 0 }, symbol]}
      >
        <BrandMark size={SYMBOL_SIZE} onShown={onShown} />
      </Animated.View>
    </View>
  );
}
