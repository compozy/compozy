import { Skia, type SkRuntimeEffect } from "@shopify/react-native-skia";

import { AMPLITUDE, CAMERA, FOCAL, HORIZON } from "./scene-math";

const float = (value: number) => (Number.isInteger(value) ? `${value}.0` : `${value}`);

/**
 * The wave as 64 rows of dots, and the light of the symbol above it. The colors are the art itself,
 * so they are not theme tokens. SkSL gets its position in points from the top left.
 */
export const WAVE_SOURCE = `
uniform float t;
uniform float rise;
uniform float fade;
uniform float glow;
uniform float2 mark;
uniform float width;
uniform float scale;
uniform float top;

float wave(float x, float z) {
  return 0.5 * sin(x * 0.95 + t * 0.42 + z * 0.55)
    + 0.32 * sin(x * 1.9 - t * 0.31 + z * 0.9)
    + 0.18 * sin(z * 1.7 + t * 0.55 - x * 0.6);
}

half4 main(float2 xy) {
  // The design space: x from the centre, y from its top.
  float2 p = float2((xy.x - width * 0.5) / scale, (xy.y - top) / scale);
  float side = min(xy.x, width - xy.x) / scale;
  float edgeFade = smoothstep(0.0, 70.0, side) * 0.55 + 0.45;
  float3 color = float3(0.0);
  float z = 1.15;
  for (int i = 0; i < 64; i++) {
    z *= 1.0365;
    float s = ${float(FOCAL)} / z;
    float xw = p.x / s + sin(z * 3.0) * 0.02;
    float height = wave(xw, z) * rise;
    float dy = p.y - ${float(HORIZON)} - (${float(CAMERA)} - height * ${float(AMPLITUDE)}) * s;
    if (abs(dy) > 16.0) { continue; }
    float cell = 0.052;
    float dx = (fract(xw / cell + 0.5 * mod(float(i), 2.0)) - 0.5) * cell * s;
    float r = 0.55 + 1.35 / z;
    float dotLight = 1.0 - smoothstep(r - 0.45, r + 0.55, length(float2(dx, dy)));
    float lineLight = exp(-dy * dy * 0.9) * 0.17;
    float haloLight = exp(-abs(dy) * 0.42) * 0.075;
    float k = clamp(height * 0.62 + 0.5, 0.0, 1.0);
    float3 ink = mix(float3(0.05, 0.13, 0.62), float3(0.12, 0.36, 1.0), smoothstep(0.1, 0.55, k));
    ink = mix(ink, float3(0.16, 0.86, 1.0), smoothstep(0.55, 0.86, k));
    ink = mix(ink, float3(0.93, 0.99, 1.0), smoothstep(0.84, 1.05, k));
    float farFade = 1.0 - smoothstep(4.5, 11.0, z);
    float nearFade = smoothstep(1.15, 1.7, z);
    color += ink * (dotLight * (0.35 + 0.95 * k) + lineLight + haloLight * k)
      * farFade * nearFade * edgeFade;
  }
  float g = length((xy - mark) * float2(1.0, 1.05)) / scale;
  color += float3(0.05, 0.2, 0.75) * exp(-g * 0.0135) * 0.62 * rise * glow;
  color += float3(0.05, 0.5, 0.9) * exp(-g * 0.03) * 0.28 * glow;
  float hy = (p.y - ${float(HORIZON)} - 46.0) * 0.02;
  float hx = p.x * 0.0052;
  color += float3(0.03, 0.16, 0.6) * exp(-hy * hy) * exp(-hx * hx) * 0.34 * rise;
  color *= smoothstep(0.0, 0.5, rise + 0.25) * fade;
  return half4(half3(clamp(color, 0.0, 1.0)), 1.0);
}
`;

let effect: SkRuntimeEffect | null | undefined;

/** The compiled shader. It compiles once, for the first scene. Null when the phone refuses it. */
export function waveEffect(): SkRuntimeEffect | null {
  if (effect === undefined) effect = Skia.RuntimeEffect.Make(WAVE_SOURCE);
  return effect;
}
