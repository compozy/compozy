import type { MermaidConfig } from "mermaid";

/**
 * Mermaid measures a diagram in the live page, so whatever the browser loads for its nodes, styles
 * and labels is a real request before the diagram becomes a passive image. A diagram can come from
 * a hostile page or file, and an address can carry private data. Everything here closes a way in.
 */

/** Text, math and icon shapes only: a label cannot carry an image, a stylesheet or a reference. */
export const MERMAID_LABEL_MARKUP = {
  USE_PROFILES: { mathMl: true, svg: true },
  ADD_TAGS: [
    "b",
    "br",
    "code",
    "div",
    "em",
    "i",
    "p",
    "pre",
    "small",
    "span",
    "strong",
    "sub",
    "sup",
  ],
  FORBID_TAGS: ["image", "style"],
  FORBID_ATTR: ["href", "xlink:href"],
} satisfies MermaidConfig["dompurifyConfig"];

/** The parts of a parsed Mermaid diagram that name what the renderer loads. */
interface ParsedMermaidDiagram {
  /** Diagram text after Mermaid removed its comments, directives and frontmatter. */
  text: string;
  db: unknown;
}

/** The parsed records that hold an address: flowchart nodes and sequence actors. */
interface AddressedDiagramDb {
  getVertices?: () => ReadonlyMap<string, { img?: unknown }>;
  getActors?: () => ReadonlyMap<string, { properties?: { icon?: unknown } }>;
}

// Mermaid keeps `#35;` entities under these marks until it draws a label.
const ENTITY_MARKS: readonly (readonly [string, string])[] = [
  ["ﬂ°°", "&#"],
  ["ﬂ°", "&"],
  ["¶ß", ";"],
];
// The URL parser drops the control characters before an address, so it can hide behind one.
const CONTROL_CHARACTER = /\p{Cc}/gu;
const CSS_ESCAPE = /\\(?:([0-9a-f]{1,6})\s?|(\D))/gi;
// Some diagrams drop `;` from a style, and the CSS compiler drops comments, so both can sit inside a
// word. The URL parser drops a tab or line break inside an address and reads `\` as `/`.
const REMOTE_CSS_FUNCTION =
  /(?<![\w-])(?:u;*r;*l|s;*r;*c|i;*m;*a;*g;*e);*\([\s;"']*(?:h[\s;]*t[\s;]*t[\s;]*p[\s;]*s?[\s;]*:|[\\/][\s;]*[\\/])/i;
// This function also takes an address in a plain string, at any position.
const CSS_IMAGE_SET = /i;*m;*a;*g;*e;*-;*s;*e;*t;*\(/i;

function decodeEntities(text: string): string {
  let html = text.replaceAll("<", "&lt;");
  for (const [mark, entity] of ENTITY_MARKS) html = html.replaceAll(mark, entity);
  return new DOMParser().parseFromString(html, "text/html").documentElement.textContent ?? "";
}

function decodeCssEscapes(text: string): string {
  return text.replace(CSS_ESCAPE, (_escape, hex: string | undefined, literal: string) => {
    if (hex === undefined) return literal;
    const code = Number.parseInt(hex, 16);
    // A control character inside an address disappears; an invalid one ends it.
    if (code <= 0x20) return " ";
    return code > 0x10ffff ? "\uFFFD" : String.fromCodePoint(code);
  });
}

/** Leaves `;` where a comment was, because the comment joins the text around it. */
function withoutCssComments(text: string): string {
  const parts = text.split("*/").map(part => {
    const start = part.indexOf("/*");
    return start < 0 ? part : part.slice(0, start);
  });
  return parts.join(";");
}

/** Any style, color or label markup that sends a request to another host. Plain text can say `url(x)`. */
function loadsRemoteStyle(text: string): boolean {
  for (const source of [text, decodeEntities(text)]) {
    for (const reading of [source, withoutCssComments(source)]) {
      const css = decodeCssEscapes(reading).replace(CONTROL_CHARACTER, " ");
      if (REMOTE_CSS_FUNCTION.test(css) || CSS_IMAGE_SET.test(css)) return true;
    }
  }
  return false;
}

function configLoadsRemoteStyle(value: unknown, seen = new Set<object>()): boolean {
  if (typeof value === "string") return loadsRemoteStyle(value);
  if (typeof value !== "object" || value === null || seen.has(value)) return false;
  seen.add(value);
  return Object.values(value).some(entry => configLoadsRemoteStyle(entry, seen));
}

function dbLoadsImage(db: unknown): boolean {
  const { getVertices, getActors } = db as AddressedDiagramDb;
  const vertices = getVertices?.call(db).values() ?? [];
  const actors = getActors?.call(db).values() ?? [];
  // An `@name` icon draws a symbol that the diagram itself defines.
  return (
    Array.from(vertices).some(vertex => Boolean(vertex.img)) ||
    Array.from(actors).some(actor => {
      const icon = actor.properties?.icon;
      return Boolean(icon) && !String(icon).trimStart().startsWith("@");
    })
  );
}

/** Whether the browser would load anything from another host while Mermaid draws this diagram. */
export function mermaidLoadsExternalResources(
  diagram: ParsedMermaidDiagram,
  config: MermaidConfig
): boolean {
  return (
    dbLoadsImage(diagram.db) || loadsRemoteStyle(diagram.text) || configLoadsRemoteStyle(config)
  );
}
