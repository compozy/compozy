import type { Rgb } from "@compozy/client-core/identity";

type Cone = [l: number, m: number, s: number];

const toLinear = (channel: number) => {
  const part = channel / 255;
  return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
};
const toGamma = (part: number) =>
  255 * (part <= 0.0031308 ? part * 12.92 : 1.055 * part ** (1 / 2.4) - 0.055);

/** From https://bottosson.github.io/posts/oklab */
function toCone(color: Rgb): Cone {
  const [r, g, b] = [toLinear(color.r), toLinear(color.g), toLinear(color.b)];
  return [
    Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b),
    Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b),
    Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b),
  ];
}

/**
 * `color-mix(in oklab, …)` for two opaque colors: `amount` 0 gives `from`, 1 gives `to`. OKLab is
 * linear in these cone values, so a mix of them is the same mix.
 */
export function mixOklab(from: Rgb, to: Rgb, amount: number): Rgb {
  const start = toCone(from);
  const end = toCone(to);
  const mix = (index: 0 | 1 | 2) => (start[index] + (end[index] - start[index]) * amount) ** 3;
  const [l, m, s] = [mix(0), mix(1), mix(2)];
  return {
    r: toGamma(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s),
    g: toGamma(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s),
    b: toGamma(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s),
  };
}
