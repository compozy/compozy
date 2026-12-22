import { Canvas, Fill, Shader } from "@shopify/react-native-skia";
import { useDerivedValue, type SharedValue } from "react-native-reanimated";

import { RiderFace } from "./rider-face";
import { ENTRANCE_MS, RIDERS, symbolPose, waveRise, waveTime, type SceneFrame } from "./scene-math";
import { waveEffect } from "./wave-shader";

/** The background of the art. The native splash has the same color (`app.config.ts`). */
export const SCENE_BACKGROUND = "#000000";

/** 30 frames per second after the entrance. The wave is slow, and the shader costs the most. */
const SHADER_FRAME_MS = 1000 / 30;
/** The native splash has no light, so the light of the first frame comes in. */
const FADE_MS = 250;

/** The wave of light and the agents on it. It fills `frame`, and it does nothing on touch. */
export function WaveScene({
  frame,
  ms,
  screenHeight = null,
}: {
  frame: SceneFrame;
  ms: SharedValue<number>;
  /** Set it for a scene with the symbol. The symbol gives light from its place on the screen. */
  screenHeight?: number | null;
}) {
  const effect = waveEffect();
  const drawnMs = useDerivedValue(() =>
    ms.value < ENTRANCE_MS ? ms.value : Math.floor(ms.value / SHADER_FRAME_MS) * SHADER_FRAME_MS
  );
  const uniforms = useDerivedValue(() => {
    const now = drawnMs.value;
    return {
      t: waveTime(now),
      rise: waveRise(now),
      fade: Math.min(1, now / FADE_MS),
      glow: screenHeight === null ? 0 : 1,
      mark: [frame.width / 2, screenHeight === null ? 0 : symbolPose(frame, screenHeight, now).y],
      width: frame.width,
      scale: frame.scale,
      top: frame.top,
    };
  });
  return (
    <>
      {effect && (
        <Canvas
          style={{
            position: "absolute",
            left: 0,
            top: 0,
            width: frame.width,
            height: frame.height,
          }}
        >
          <Fill dither>
            <Shader source={effect} uniforms={uniforms} />
          </Fill>
        </Canvas>
      )}
      {RIDERS.map(rider => (
        <RiderFace key={rider.seed} rider={rider} frame={frame} ms={ms} />
      ))}
    </>
  );
}
