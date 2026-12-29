// Makes the markup of one drawing small, without a visible change. It works on what React writes:
// an open and a close tag for each element, and every value in double quotes.

const TAG = /<(\/?)([a-zA-Z]+)((?: [a-zA-Z-]+="[^"]*")*)>/g;
const ATTRIBUTE = / ([a-zA-Z-]+)="([^"]*)"/g;

const SHAPES = new Set(["path", "rect", "circle", "ellipse"]);
const FORM_ATTRIBUTES = new Set(["d", "cx", "cy", "r", "rx", "ry", "x", "y", "width", "height"]);
const PAINT_ATTRIBUTES = new Set([
  "transform",
  "clip-path",
  "opacity",
  "fill",
  "stroke",
  "stroke-width",
  "stroke-linejoin",
  "stroke-linecap",
]);
/** A circle has no corner and no end, so it does not need a join or a cap. */
const ROUND_SHAPES = new Set(["circle", "ellipse"]);

const COLOR = /^(#[0-9a-f]{3}|#[0-9a-f]{6}|none|\$[a-z])$/i;
const CLIP = /^url\(#([^)]+)\)$/;

export type HeadTag =
  | { kind: "element"; form: string; paint: string }
  | { kind: "group"; paint: string }
  | { kind: "end" }
  | { kind: "clip"; form: string };

/** The box has 120 units, so two decimals are sufficient. */
function shortNumbers(value: string): string {
  return value
    .replace(/\d+(?:\.\d+)?e-\d+/g, "0")
    .replace(/\d+\.\d{3,}/g, number => String(Math.round(Number(number) * 100) / 100));
}

function readAttributes(source: string): Map<string, string> {
  return new Map(Array.from(source.matchAll(ATTRIBUTE), match => [match[1]!, match[2]!]));
}

/**
 * Removes a line that does not show, and round joins and caps: `agent-head-art.ts` gives those to
 * the full head.
 */
function tidyLine(tag: string, attributes: Map<string, string>) {
  const stroke = attributes.get("stroke") ?? "none";
  const drawn = stroke !== "none" && attributes.get("stroke-width") !== "0";
  if (!drawn) for (const name of ["stroke", "stroke-width"]) attributes.delete(name);
  for (const [name, plain] of [
    ["stroke-linejoin", "miter"],
    ["stroke-linecap", "butt"],
  ] as const) {
    const value = attributes.get(name) ?? plain;
    attributes.delete(name);
    if (drawn && value !== "round" && !ROUND_SHAPES.has(tag)) attributes.set(name, value);
  }
}

function write(attributes: Iterable<readonly [string, string]>): string {
  const text = Array.from(attributes, ([name, value]) => ` ${name}='${value}'`).join("");
  return shortNumbers(text);
}

/** The one shape of a clip, as an element without its colors. */
function clipForm(content: string): string {
  const shape = /^<([a-z]+)((?: [a-zA-Z-]+="[^"]*")*)><\/\1>$/.exec(content);
  if (!shape) return fail(`A clip needs exactly one shape: ${content}`);
  const [, tag = "", source = ""] = shape;
  const attributes = readAttributes(source);
  if (!SHAPES.has(tag)) return fail(`The phone cannot clip with <${tag}>.`);
  for (const name of attributes.keys())
    if (!FORM_ATTRIBUTES.has(name)) return fail(`A clip has the attribute ${name}.`);
  return tag + write(attributes);
}

/**
 * The elements of one drawing. `clipId` gives the ID of a clip from its form, so equal clips of all
 * heads are one string. A drawing that the phone cannot show stops the generator.
 */
export function headTags(markup: string, clipId: (form: string) => string): HeadTag[] {
  const clips = new Map<string, string>();
  const plain = markup.replace(
    /<clipPath id="([^"]+)">(.*?)<\/clipPath>/g,
    (_match, id: string, content: string) => {
      clips.set(id, clipForm(content));
      return `<clipPath id="${id}"></clipPath>`;
    }
  );
  if (plain.replace(TAG, "") !== "") fail(`Cannot read the drawing: ${plain}`);
  const clipOf = (id = "") => clips.get(id) ?? fail(`The drawing has no clip #${id}.`);

  const tags: HeadTag[] = [];
  const defined = new Set<string>();
  /** One entry for each open group: does it give its line to the elements in it? */
  const lined: boolean[] = [];
  for (const [, slash, tag = "", source = ""] of plain.matchAll(TAG)) {
    if (slash) {
      if (tag !== "g") continue;
      lined.pop();
      tags.push({ kind: "end" });
      continue;
    }
    const attributes = readAttributes(source);
    if (tag === "clipPath") {
      const form = clipOf(attributes.get("id"));
      if (!defined.has(form)) tags.push({ kind: "clip", form });
      defined.add(form);
      continue;
    }
    const clip = attributes.get("clip-path");
    if (clip) attributes.set("clip-path", `url(#${clipId(clipOf(CLIP.exec(clip)?.[1]))})`);
    for (const name of ["fill", "stroke"]) {
      const color = attributes.get(name);
      if (color !== undefined && !COLOR.test(color)) fail(`Unknown color: ${color}`);
    }
    // Inside a group with a line, an absent value has a meaning. Those elements stay as they are.
    if (!lined.includes(true)) tidyLine(tag, attributes);
    const all = [...attributes].sort(([a], [b]) => a.localeCompare(b));
    const paint = all.filter(([name]) => !FORM_ATTRIBUTES.has(name));
    for (const [name] of paint)
      if (!PAINT_ATTRIBUTES.has(name)) fail(`<${tag}> has the attribute ${name}.`);
    if (tag === "g") {
      lined.push(attributes.has("stroke"));
      tags.push({ kind: "group", paint: write(paint) });
      continue;
    }
    if (!SHAPES.has(tag)) fail(`The phone cannot draw <${tag}>.`);
    const form = all.filter(([name]) => FORM_ATTRIBUTES.has(name));
    tags.push({ kind: "element", form: tag + write(form), paint: write(paint) });
  }
  return tags;
}

function fail(message: string): never {
  throw new Error(message);
}
