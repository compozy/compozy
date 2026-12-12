/**
 * `parseOpenUIFence`: the one wrapper around `@openuidev/lang-core`. Only the parser export is
 * imported. The Web never gives it a tool provider, query manager, or store, so `Query`,
 * `Mutation`, `@` actions, and `$` state stay inert (Business Rule 7).
 *
 * `createParser(schema).parse(text)` returns the same tree as the streaming parser for every
 * prefix of the text, and it keeps rendering pure, so each render parses the current text.
 */
import {
  createParser,
  type ElementNode,
  type LibraryJSONSchema,
  type ParseResult,
  type Parser,
} from "@openuidev/lang-core";

import type { OpenUILibrary } from "./types";

export type { ElementNode, ParseResult };

/** Positional slots of a permissive definition. Manifests allow at most 12 `args`. */
const PERMISSIVE_ARITY = 16;

/** Accepts any positional arguments of any type (replay and structure parses). */
const PERMISSIVE_DEFINITION = {
  type: "object",
  properties: Object.fromEntries(
    Array.from({ length: PERMISSIVE_ARITY }, (_, index) => [`p${index}`, {}])
  ),
};

/** Statement calls the parser reserves; they never become elements. */
const RESERVED_CALLS = new Set(["Query", "Mutation"]);

/** A component call: an uppercase identifier followed by `(`, never an `@` step or builtin. */
const COMPONENT_CALL = /(?<![@\w$])([A-Z]\w*)\s*\(/g;

const MAX_CACHED_SCHEMAS = 64;

const parsers = new WeakMap<object, Parser>();
const replaySchemas = new WeakMap<OpenUILibrary, Map<string, LibraryJSONSchema>>();
const structureSchemas = new Map<string, LibraryJSONSchema>();

function parserFor(schema: LibraryJSONSchema, rootName: string): Parser {
  let parser = parsers.get(schema);
  if (!parser) {
    parser = createParser(schema, rootName);
    parsers.set(schema, parser);
  }
  return parser;
}

function withPermissive(
  defs: Record<string, unknown>,
  names: readonly string[]
): LibraryJSONSchema {
  const merged: Record<string, unknown> = { ...defs };
  for (const name of names) merged[name] = PERMISSIVE_DEFINITION;
  return { $defs: merged } as LibraryJSONSchema;
}

/** Every component name the source calls, sorted. Names inside strings are harmless extras. */
export function componentNamesIn(code: string): string[] {
  const names = new Set<string>();
  for (const match of code.matchAll(COMPONENT_CALL)) {
    const name = match[1];
    if (name && !RESERVED_CALLS.has(name)) names.add(name);
  }
  return [...names].sort();
}

/**
 * The current library with each name in `permissive` replaced (or added) by a permissive
 * definition: historical snapshot names and disabled extension components.
 */
function replaySchema(library: OpenUILibrary, permissive: readonly string[]): LibraryJSONSchema {
  let byNames = replaySchemas.get(library);
  if (!byNames) {
    byNames = new Map();
    replaySchemas.set(library, byNames);
  }
  const key = permissive.join(",");
  let schema = byNames.get(key);
  if (!schema) {
    schema = withPermissive(library.schema.$defs ?? {}, permissive);
    byNames.set(key, schema);
  }
  return schema;
}

/** A schema where every called name is permissive: the tree depends on the text only. */
function structureSchema(names: readonly string[]): LibraryJSONSchema {
  const key = names.join(",");
  let schema = structureSchemas.get(key);
  if (!schema) {
    if (structureSchemas.size >= MAX_CACHED_SCHEMAS) {
      const oldest = structureSchemas.keys().next().value;
      if (oldest !== undefined) structureSchemas.delete(oldest);
    }
    schema = withPermissive({}, names);
    structureSchemas.set(key, schema);
  }
  return schema;
}

/** Parses the fence against the replay schema. */
export function parseOpenUIFence(
  code: string,
  library: OpenUILibrary,
  permissive: readonly string[]
): ParseResult {
  return parserFor(replaySchema(library, permissive), library.root).parse(code);
}

/** Parses the fence against the current library only (re-validation of historical names). */
export function parseCurrentOpenUIFence(code: string, library: OpenUILibrary): ParseResult {
  return parseOpenUIFence(code, library, []);
}

/** Parses the fence with every name permissive, for library-independent node paths. */
export function parseOpenUIStructure(code: string, rootName: string): ParseResult {
  return parserFor(structureSchema(componentNamesIn(code)), rootName).parse(code);
}

export function isElementNode(value: unknown): value is ElementNode {
  if (typeof value !== "object" || value === null) return false;
  const { type, typeName, props, componentId } = value as Record<string, unknown>;
  return (
    type === "element" &&
    typeof typeName === "string" &&
    (componentId === undefined || typeof componentId === "string") &&
    typeof props === "object" &&
    props !== null &&
    !Array.isArray(props)
  );
}

/** Element children of a prop value: the element itself, or the elements of an array. */
export function elementsIn(value: unknown): ElementNode[] {
  if (isElementNode(value)) return [value];
  if (!Array.isArray(value)) return [];
  return value.filter(isElementNode);
}

/** `componentId` → node path (`root/1/0`) by element position in the structure tree. */
export function structurePaths(root: ElementNode | null): Map<string, string> {
  const paths = new Map<string, string>();
  const visit = (node: ElementNode, path: string) => {
    if (node.componentId && !paths.has(node.componentId)) paths.set(node.componentId, path);
    let index = 0;
    for (const value of Object.values(node.props)) {
      for (const child of elementsIn(value)) {
        visit(child, `${path}/${index}`);
        index += 1;
      }
    }
  };
  if (root) visit(root, "root");
  return paths;
}

/** Elements by `componentId`, depth first. */
export function elementsById(root: ElementNode | null): Map<string, ElementNode> {
  const byId = new Map<string, ElementNode>();
  const visit = (node: ElementNode) => {
    if (node.componentId && !byId.has(node.componentId)) byId.set(node.componentId, node);
    for (const value of Object.values(node.props)) {
      for (const child of elementsIn(value)) visit(child);
    }
  };
  if (root) visit(root);
  return byId;
}

/** `true` when the node paths of this parse can no longer shift as more text arrives. */
export function isStableParse(result: ParseResult): boolean {
  return !result.meta.incomplete && result.meta.unresolved.length === 0;
}
