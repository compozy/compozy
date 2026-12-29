/** The four tones of a character, from one color. */
import { formatHexColor, parseHexColor, type Rgb } from "@compozy/client-core/identity";
import type { CharacterTones } from "../contract";

interface Oklch {
  l: number;
  c: number;
  h: number;
}

const FALLBACK: Rgb = { r: 124, g: 92, b: 255 };
const CHANNEL = 255;

/** The fill stays between these, so the dark eyes and the outline are clear on each color. */
const LIGHTEST = 0.88;
const DARKEST = 0.6;
const SHADE_STEP = 0.105;
const LIGHT_STEP = 0.09;
const LIGHT_LIMIT = 0.96;
/** Shades go a little to red below yellow, and to blue above it, as in the art of the map. */
const SHADE_TURN = 9;
const YELLOW = 95;
const GREEN = 200;
const INK = { l: 0.245, share: 0.3, most: 0.045 };
/** A color without a hue has a warm ink, as the art of the map. */
const GRAY = 0.02;
const WARM: Oklch = { l: INK.l, c: 0.025, h: 20 };

const toLinear = (value: number) => {
  const part = value / CHANNEL;
  return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
};
const toGamma = (part: number) =>
  part <= 0.0031308 ? part * 12.92 : 1.055 * part ** (1 / 2.4) - 0.055;

/** OKLab matrices, from https://bottosson.github.io/posts/oklab */
function toOklch(color: Rgb): Oklch {
  const [r, g, b] = [toLinear(color.r), toLinear(color.g), toLinear(color.b)];
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const bb = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return {
    l: 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    c: Math.hypot(a, bb),
    h: ((Math.atan2(bb, a) * 180) / Math.PI + 360) % 360,
  };
}

function channels({ l, c, h }: Oklch): readonly [number, number, number] {
  const a = c * Math.cos((h * Math.PI) / 180);
  const b = c * Math.sin((h * Math.PI) / 180);
  const x = (l + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const y = (l - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const z = (l - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [
    4.0767416621 * x - 3.3077115913 * y + 0.2309699292 * z,
    -1.2684380046 * x + 2.6097574011 * y - 0.3413193965 * z,
    -0.0041960863 * x - 0.7034186147 * y + 1.707614701 * z,
  ];
}

const FITS = 0.0005;
const CHROMA_STEP = 0.94;

/** Less chroma until the screen can show the color. The hue and the lightness stay. */
function toHex(color: Oklch): string {
  let { c } = color;
  let parts = channels(color);
  while (c > 0.001 && parts.some(part => part < -FITS || part > 1 + FITS)) {
    c *= CHROMA_STEP;
    parts = channels({ ...color, c });
  }
  const [r, g, b] = parts.map(part =>
    Math.round(toGamma(Math.min(1, Math.max(0, part))) * CHANNEL)
  ) as [number, number, number];
  return formatHexColor({ r, g, b });
}

function shadeHue(h: number): number {
  if (h > 20 && h <= YELLOW + 15) return h - SHADE_TURN;
  return h > YELLOW + 15 && h < GREEN ? h + SHADE_TURN : h;
}

export function tonesOf(color: string): CharacterTones {
  const own = toOklch(parseHexColor(color) ?? FALLBACK);
  const l = Math.min(LIGHTEST, Math.max(DARKEST, own.l));
  const base = { ...own, l };
  const gray = own.c < GRAY;
  return {
    base: toHex(base),
    light: toHex({ ...base, l: Math.min(LIGHT_LIMIT, l + LIGHT_STEP), c: own.c * 0.75 }),
    dark: toHex({ l: l - SHADE_STEP, c: own.c, h: gray ? own.h : shadeHue(own.h) }),
    ink: toHex(gray ? WARM : { l: INK.l, c: Math.min(INK.most, own.c * INK.share), h: own.h }),
  };
}

/** The outline on a dark page: lighter and with more color, so the shape does not get smaller. */
const PAGE_INK = { l: 0.43, share: 0.62, most: 0.1, gray: { l: 0.43, c: 0.012, h: 60 } };

export function darkPageInk(color: string): string {
  const { c, h } = toOklch(parseHexColor(color) ?? FALLBACK);
  if (c < GRAY) return toHex(PAGE_INK.gray);
  return toHex({ l: PAGE_INK.l, c: Math.min(PAGE_INK.most, c * PAGE_INK.share), h: shadeHue(h) });
}
