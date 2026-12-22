import { useState } from "react";
import { View } from "react-native";

import type { SceneFrame } from "./scene-math";
import { useSceneClock } from "./use-scene-clock";
import { SCENE_BACKGROUND, WaveScene } from "./wave-scene";

const HEIGHT = 240;
/** The part of the design space that the slot shows, from above the wave to below the near agents. */
const VIEW = { from: 300, to: 640 };

function paywallFrame(width: number): SceneFrame {
  const scale = HEIGHT / (VIEW.to - VIEW.from);
  return { width, height: HEIGHT, scale, top: -VIEW.from * scale };
}

/** The wave and the agents of the welcome screen, without its symbol and its entrance. */
export function PaywallArt({
  time,
  paused = false,
}: {
  /** A fixed time in ms, so a capture is repeatable. */
  time?: number;
  /** Another screen is over this one. */
  paused?: boolean;
}) {
  const [width, setWidth] = useState(0);
  const ms = useSceneClock({ time, running: width > 0 && !paused });
  return (
    <View
      className="overflow-hidden rounded-xl"
      style={{ height: HEIGHT, backgroundColor: SCENE_BACKGROUND }}
      onLayout={event => setWidth(event.nativeEvent.layout.width)}
      pointerEvents="none"
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
    >
      {width > 0 && <WaveScene frame={paywallFrame(width)} ms={ms} />}
    </View>
  );
}
