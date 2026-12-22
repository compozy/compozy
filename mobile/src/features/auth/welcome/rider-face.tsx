import { formatHexColor, parseHexColor } from "@compozy/client-core/identity";
import { happy, idle } from "blobatar/expression";
import { _marks as drawMarks } from "blobatar/internal";
import { StyleSheet } from "react-native";
import Animated, {
  useAnimatedStyle,
  useDerivedValue,
  type SharedValue,
} from "react-native-reanimated";
import Svg, { Defs, RadialGradient, Rect, Stop } from "react-native-svg";

import { FaceFigure } from "@/components/ui";

import {
  faceBrightness,
  faceSize,
  HAPPY_HOP,
  riderPose,
  RIDERS,
  type Rider,
  type SceneFrame,
} from "./scene-math";

const LIGHT = { opacity: 0.55, width: 1.6, height: 0.52, left: -0.3, top: 0.68 };

/** Colors change here, not with a `filter`: on iOS a filter also darkens what is behind the face. */
function dimmed(color: string, brightness: number): string {
  const rgb = parseHexColor(color);
  if (!rgb) return color;
  return formatHexColor({
    r: rgb.r * brightness,
    g: rgb.g * brightness,
    b: rgb.b * brightness,
  });
}

function drawFace(rider: Rider, expression: typeof idle) {
  const { marks, transform } = drawMarks(rider.seed, { expression });
  const brightness = faceBrightness(rider);
  return {
    transform,
    marks: marks.map(mark => ({ ...mark, fill: dimmed(mark.fill, brightness) })),
  };
}

const FACES = new Map(
  RIDERS.map(rider => [
    rider.seed,
    {
      idle: drawFace(rider, idle),
      happy: drawFace(rider, happy),
      light: dimmed(rider.light, faceBrightness(rider)),
    },
  ])
);

/** One agent on the wave, with its light below it. It hops with a happy face. */
export function RiderFace({
  rider,
  frame,
  ms,
}: {
  rider: Rider;
  frame: SceneFrame;
  ms: SharedValue<number>;
}) {
  const size = faceSize(rider, frame);
  const pose = useDerivedValue(() => riderPose(rider, frame, ms.value));
  const body = useAnimatedStyle(() => ({
    opacity: pose.value.opacity,
    transform: pose.value.transform,
  }));
  const light = useAnimatedStyle(() => ({ opacity: LIGHT.opacity * (1 - pose.value.hop * 0.6) }));
  const calm = useAnimatedStyle(() => ({ opacity: pose.value.hop > HAPPY_HOP ? 0 : 1 }));
  const glad = useAnimatedStyle(() => ({ opacity: pose.value.hop > HAPPY_HOP ? 1 : 0 }));
  const face = FACES.get(rider.seed);
  if (!face) return null;
  return (
    <Animated.View
      style={[
        {
          position: "absolute",
          left: 0,
          top: 0,
          width: size,
          height: size,
          transformOrigin: "50% 100%",
        },
        body,
      ]}
    >
      <Animated.View
        style={[{ position: "absolute", left: LIGHT.left * size, top: LIGHT.top * size }, light]}
      >
        <Svg width={LIGHT.width * size} height={LIGHT.height * size}>
          <Defs>
            <RadialGradient id="light" cx="50%" cy="50%" rx="50%" ry="50%">
              <Stop offset="0" stopColor={face.light} stopOpacity={1} />
              <Stop offset="1" stopColor={face.light} stopOpacity={0} />
            </RadialGradient>
          </Defs>
          <Rect width="100%" height="100%" fill="url(#light)" />
        </Svg>
      </Animated.View>
      <Animated.View style={[StyleSheet.absoluteFill, calm]}>
        <FaceFigure face={face.idle} size={size} />
      </Animated.View>
      <Animated.View style={[StyleSheet.absoluteFill, glad]}>
        <FaceFigure face={face.happy} size={size} />
      </Animated.View>
    </Animated.View>
  );
}
