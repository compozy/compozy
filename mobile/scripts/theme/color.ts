// Color math for the mobile theme generator. React Native reads hex and rgb()
// colors, so every token color resolves to sRGB hex here: `oklch()`, `oklab()`
// and `color-mix()` included (CSS Color 4 and 5 semantics, premultiplied alpha).

export type Rgba = { r: number; g: number; b: number; a: number };

type Vec3 = [number, number, number];
type Space = "srgb" | "srgb-linear" | "oklab" | "oklch";

const NAMED: Record<string, Rgba> = {
  transparent: { r: 0, g: 0, b: 0, a: 0 },
  black: { r: 0, g: 0, b: 0, a: 1 },
  white: { r: 1, g: 1, b: 1, a: 1 },
};

const clamp01 = (value: number) => Math.min(1, Math.max(0, value));

function toLinear(channel: number): number {
  const abs = Math.abs(channel);
  const linear = abs <= 0.04045 ? abs / 12.92 : ((abs + 0.055) / 1.055) ** 2.4;
  return Math.sign(channel) * linear;
}

function fromLinear(channel: number): number {
  const abs = Math.abs(channel);
  const encoded = abs <= 0.0031308 ? abs * 12.92 : 1.055 * abs ** (1 / 2.4) - 0.055;
  return Math.sign(channel) * encoded;
}

function linearToOklab([r, g, b]: Vec3): Vec3 {
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ];
}

function oklabToLinear([lightness, a, b]: Vec3): Vec3 {
  const l = (lightness + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (lightness - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (lightness - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ];
}

function oklabToOklch([l, a, b]: Vec3): Vec3 {
  const chroma = Math.hypot(a, b);
  const hue = chroma < 1e-7 ? Number.NaN : ((Math.atan2(b, a) * 180) / Math.PI + 360) % 360;
  return [l, chroma, hue];
}

function oklchToOklab([l, c, h]: Vec3): Vec3 {
  if (Number.isNaN(h)) return [l, 0, 0];
  const radians = (h * Math.PI) / 180;
  return [l, c * Math.cos(radians), c * Math.sin(radians)];
}

function toSpace(color: Rgba, space: Space): Vec3 {
  const srgb: Vec3 = [color.r, color.g, color.b];
  if (space === "srgb") return srgb;
  const linear: Vec3 = [toLinear(color.r), toLinear(color.g), toLinear(color.b)];
  if (space === "srgb-linear") return linear;
  const lab = linearToOklab(linear);
  return space === "oklab" ? lab : oklabToOklch(lab);
}

function fromSpace(coords: Vec3, space: Space, alpha: number): Rgba {
  let srgb: Vec3;
  if (space === "srgb") srgb = coords;
  else if (space === "srgb-linear") srgb = coords.map(fromLinear) as Vec3;
  else {
    const lab = space === "oklab" ? coords : oklchToOklab(coords);
    srgb = oklabToLinear(lab).map(fromLinear) as Vec3;
  }
  return { r: srgb[0], g: srgb[1], b: srgb[2], a: alpha };
}

function parseNumber(token: string, percentScale: number): number {
  const trimmed = token.trim();
  if (trimmed === "none") return Number.NaN;
  if (trimmed.endsWith("%")) return (Number.parseFloat(trimmed) / 100) * percentScale;
  if (trimmed.endsWith("deg")) return Number.parseFloat(trimmed);
  const value = Number(trimmed);
  if (Number.isNaN(value)) throw new Error(`Unsupported color component "${token}"`);
  return value;
}

function splitArgs(inner: string): { channels: string[]; alpha: string | null } {
  const [main, alpha] = inner.split("/").map(part => part.trim());
  const channels = (main ?? "").split(/[\s,]+/).filter(Boolean);
  if (alpha === undefined && channels.length === 4) {
    return { channels: channels.slice(0, 3), alpha: channels[3] ?? null };
  }
  return { channels, alpha: alpha ?? null };
}

function parseHex(hex: string): Rgba {
  const body = hex.slice(1);
  const full =
    body.length === 3 || body.length === 4
      ? body
          .split("")
          .map(char => char + char)
          .join("")
      : body;
  if (!/^[0-9a-f]{6}([0-9a-f]{2})?$/i.test(full)) throw new Error(`Invalid hex color "${hex}"`);
  const channel = (index: number) => Number.parseInt(full.slice(index, index + 2), 16) / 255;
  return { r: channel(0), g: channel(2), b: channel(4), a: full.length === 8 ? channel(6) : 1 };
}

function functionParts(input: string): { name: string; inner: string } | null {
  const match = /^([a-z-]+)\((.*)\)$/is.exec(input.trim());
  if (!match) return null;
  return { name: (match[1] ?? "").toLowerCase(), inner: match[2] ?? "" };
}

/** Splits on commas at parenthesis depth zero. */
export function splitTopLevel(input: string, separator = ","): string[] {
  const parts: string[] = [];
  let depth = 0;
  let quote: string | null = null;
  let current = "";
  for (const char of input) {
    if (quote) {
      if (char === quote) quote = null;
    } else if (char === '"' || char === "'") quote = char;
    else if (char === "(") depth += 1;
    else if (char === ")") depth -= 1;
    else if (char === separator && depth === 0) {
      parts.push(current.trim());
      current = "";
      continue;
    }
    current += char;
  }
  if (current.trim()) parts.push(current.trim());
  return parts;
}

function parseMixStop(stop: string): { color: Rgba; percent: number | null } {
  const match = /^(.*?)(?:\s+(-?[\d.]+)%)?$/s.exec(stop.trim());
  const colorText = match?.[1] ?? stop;
  const percent = match?.[2] === undefined ? null : Number.parseFloat(match[2]) / 100;
  return { color: parseColor(colorText), percent };
}

function mixHue(a: number, b: number, t: number): number {
  if (Number.isNaN(a)) return b;
  if (Number.isNaN(b)) return a;
  let delta = b - a;
  if (delta > 180) delta -= 360;
  if (delta < -180) delta += 360;
  return (a + delta * t + 360) % 360;
}

function colorMix(inner: string): Rgba {
  const [method, first, second] = splitTopLevel(inner);
  if (!method || !first || !second) throw new Error(`Invalid color-mix(${inner})`);
  const space = method.replace(/^in\s+/, "").trim() as Space;
  if (!["srgb", "srgb-linear", "oklab", "oklch"].includes(space)) {
    throw new Error(`Unsupported color-mix space "${space}"`);
  }
  const a = parseMixStop(first);
  const b = parseMixStop(second);
  let pa = a.percent;
  let pb = b.percent;
  if (pa === null && pb === null) [pa, pb] = [0.5, 0.5];
  else if (pa === null) pa = 1 - (pb ?? 0);
  else if (pb === null) pb = 1 - pa;
  const sum = (pa ?? 0) + (pb ?? 0);
  if (sum <= 0) throw new Error(`color-mix(${inner}) has a zero total`);
  const t = (pb ?? 0) / sum;
  const alphaScale = Math.min(sum, 1);

  const ca = toSpace(a.color, space);
  const cb = toSpace(b.color, space);
  const alpha = a.color.a * (1 - t) + b.color.a * t;
  const coords: Vec3 = [0, 0, 0];
  for (let index = 0; index < 3; index += 1) {
    const isHue = space === "oklch" && index === 2;
    if (isHue) {
      // A fully transparent stop carries no hue: take the other stop's hue.
      const hueA = a.color.a === 0 ? Number.NaN : (ca[2] ?? Number.NaN);
      const hueB = b.color.a === 0 ? Number.NaN : (cb[2] ?? Number.NaN);
      coords[2] = mixHue(hueA, hueB, t);
      continue;
    }
    const premultiplied = (ca[index] ?? 0) * a.color.a * (1 - t) + (cb[index] ?? 0) * b.color.a * t;
    coords[index] = alpha === 0 ? 0 : premultiplied / alpha;
  }
  return fromSpace(coords, space, alpha * alphaScale);
}

/** Parses one CSS color with every `var()` already resolved. */
export function parseColor(input: string): Rgba {
  const text = input.trim();
  const named = NAMED[text.toLowerCase()];
  if (named) return { ...named };
  if (text.startsWith("#")) return parseHex(text);
  const fn = functionParts(text);
  if (!fn) throw new Error(`Unsupported color "${input}"`);
  if (fn.name === "color-mix") return colorMix(fn.inner);
  const { channels, alpha } = splitArgs(fn.inner);
  const a = alpha === null ? 1 : parseNumber(alpha, 1);
  const [c0 = "0", c1 = "0", c2 = "0"] = channels;
  switch (fn.name) {
    case "rgb":
    case "rgba":
      return {
        r: parseNumber(c0, 255) / 255,
        g: parseNumber(c1, 255) / 255,
        b: parseNumber(c2, 255) / 255,
        a,
      };
    case "oklab":
      return fromSpace(
        [parseNumber(c0, 1), parseNumber(c1, 0.4), parseNumber(c2, 0.4)],
        "oklab",
        a
      );
    case "oklch":
      return fromSpace([parseNumber(c0, 1), parseNumber(c1, 0.4), parseNumber(c2, 1)], "oklch", a);
    default:
      throw new Error(`Unsupported color function "${fn.name}"`);
  }
}

const byte = (channel: number) =>
  Math.round(clamp01(channel) * 255)
    .toString(16)
    .padStart(2, "0");

/** Formats a color as `#rrggbb`, or `#rrggbbaa` when it is not opaque. */
export function toHex(color: Rgba): string {
  const rgb = `#${byte(color.r)}${byte(color.g)}${byte(color.b)}`;
  return color.a >= 1 ? rgb : `${rgb}${byte(color.a)}`;
}

const COLOR_FUNCTION = /\b(?:color-mix|oklch|oklab|rgba?)\(/i;

/** Replaces every color function inside a value (shadows, gradients) with hex. */
export function replaceColorFunctions(value: string): string {
  let output = "";
  let index = 0;
  while (index < value.length) {
    const rest = value.slice(index);
    const match = COLOR_FUNCTION.exec(rest);
    if (!match || match.index === undefined) {
      output += rest;
      break;
    }
    output += rest.slice(0, match.index);
    const start = index + match.index;
    let depth = 0;
    let end = start;
    for (; end < value.length; end += 1) {
      if (value[end] === "(") depth += 1;
      if (value[end] === ")") {
        depth -= 1;
        if (depth === 0) break;
      }
    }
    output += toHex(parseColor(value.slice(start, end + 1)));
    index = end + 1;
  }
  return output;
}

/** True when the whole value is one color. */
export function isColorValue(value: string): boolean {
  const text = value.trim();
  if (text.toLowerCase() in NAMED || /^#[0-9a-f]{3,8}$/i.test(text)) return true;
  const fn = functionParts(text);
  return fn !== null && ["rgb", "rgba", "oklch", "oklab", "color-mix"].includes(fn.name);
}
