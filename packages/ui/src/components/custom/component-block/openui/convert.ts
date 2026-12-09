/**
 * Maps a parsed OpenUI element tree onto `TranscriptBlock v1` nodes. Built-in props already use
 * the block prop names (the library route declares them). Runtime expressions (`$state`,
 * `Query` refs, `@` steps) are removed; a node that loses a required prop is dropped. Agents
 * write only `Link` and `Copy` actions. Extension nodes become slot nodes the fence fills in.
 */
import { BLOCK_SLOT_TYPE } from "../block-context";
import { isHttpsUrl } from "../block-utils";
import type { ActionsNode, BlockAction, BlockNode, BlockNodeType } from "../types";
import { elementsIn, isElementNode, type ElementNode } from "./parse";

/** An extension node inside the converted tree. `ComponentBlock` renders the host's slot. */
export interface OpenUISlotNode {
  type: typeof BLOCK_SLOT_TYPE;
  id: string;
  slot: string;
}

/** One extension node of the fence, keyed by its stable OpenUI `componentId`. */
export interface ExtensionPlacement {
  key: string;
  element: ElementNode;
}

const BUILTIN_TYPES: Record<string, BlockNodeType> = {
  Card: "card",
  Stack: "stack",
  Text: "text",
  Markdown: "markdown",
  Badge: "badge",
  Metadata: "metadata",
  Table: "table",
  Stat: "stat",
  Progress: "progress",
  Image: "image",
  Actions: "actions",
  Chart: "chart",
  Breakdown: "breakdown",
  List: "list",
  Timeline: "timeline",
  Gallery: "gallery",
  Draft: "draft",
  Sources: "sources",
  Choice: "choice",
};

const ACTION_BUILDERS = new Set(["Link", "Copy"]);

/** Expression kinds of the OpenUI AST. A prop value of one of these is a runtime feature. */
const AST_KINDS = new Set([
  "Arr",
  "Assign",
  "BinOp",
  "Bool",
  "Comp",
  "Index",
  "Member",
  "Null",
  "Num",
  "Obj",
  "Ph",
  "Ref",
  "RuntimeRef",
  "StateRef",
  "Str",
  "Ternary",
  "UnaryOp",
]);

interface SchemaDefinition {
  required?: unknown;
  properties?: Record<string, { default?: unknown } | undefined>;
}

export interface ConvertContext {
  isExtension: (name: string) => boolean;
  /** The current library definition of a built-in name. */
  definition: (name: string) => SchemaDefinition | undefined;
}

function isAstNode(value: object): boolean {
  const kind = (value as { k?: unknown }).k;
  return typeof kind === "string" && AST_KINDS.has(kind);
}

/**
 * A sanitized array. A numeric array keeps every position, because chart series mark missing
 * data with `null`: a literal `null` stays and a removed entry becomes `null`. Other arrays drop
 * removed and `null` entries, because the block schema allows `null` only in numeric series.
 */
function sanitizeArray(value: readonly unknown[]): unknown[] {
  const items = value.map(item => sanitize(item) ?? null);
  const present = items.filter(item => item !== null);
  const numeric = present.length > 0 && present.every(item => typeof item === "number");
  return numeric ? items : present;
}

/**
 * Plain JSON only: runtime expressions and nested elements are removed. A `null` prop is removed,
 * because the parser reads an explicit `null` argument as an omitted one. A `null` object key is
 * removed, because the block schema has no nullable object key. Arrays follow `sanitizeArray`.
 */
function sanitize(value: unknown): unknown {
  if (value === null || value === undefined) return undefined;
  if (typeof value !== "object") return value;
  if (isElementNode(value) || isAstNode(value)) return undefined;
  if (Array.isArray(value)) return sanitizeArray(value);
  const record: Record<string, unknown> = {};
  for (const [key, item] of Object.entries(value)) {
    const clean = sanitize(item);
    if (clean !== undefined) record[key] = clean;
  }
  return record;
}

/** Sanitized props, or `null` when a required prop is gone. Schema defaults fill gaps. */
function sanitizedProps(
  element: ElementNode,
  definition: SchemaDefinition | undefined,
  skip: ReadonlySet<string>
): Record<string, unknown> | null {
  const props: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(element.props)) {
    if (skip.has(key)) continue;
    const clean = sanitize(value);
    if (clean !== undefined) props[key] = clean;
  }
  const required = Array.isArray(definition?.required) ? (definition.required as string[]) : [];
  for (const key of required) {
    if (skip.has(key) || props[key] !== undefined) continue;
    const schema = definition?.properties?.[key];
    if (!schema || !("default" in schema)) return null;
    props[key] = schema.default;
  }
  return props;
}

/** Props safe for a block, for an extension node's resolve request. */
export function extensionProps(element: ElementNode): Record<string, unknown> {
  return (sanitize(element.props) as Record<string, unknown> | undefined) ?? {};
}

function actionOf(element: ElementNode, index: number): BlockAction | null {
  const id = element.componentId ?? `action-${index}`;
  const title = sanitize(element.props.title);
  if (typeof title !== "string" || title === "") return null;
  if (element.typeName === "Link") {
    const url = sanitize(element.props.url);
    return isHttpsUrl(url) ? { id, title, kind: "url", url } : null;
  }
  const text = sanitize(element.props.text);
  return typeof text === "string" ? { id, title, kind: "copy", content: text } : null;
}

function actionsNode(items: BlockAction[]): ActionsNode {
  return { type: "actions", props: { items } };
}

const CHILDREN_KEY = new Set(["children"]);
const NO_KEYS = new Set<string>();

class TreeConverter {
  readonly placements: ExtensionPlacement[] = [];
  /** Occurrences of each placement; a statement may be referenced more than once. */
  private readonly seen = new Map<string, number>();
  private actionIndex = 0;
  private readonly context: ConvertContext;

  constructor(context: ConvertContext) {
    this.context = context;
  }

  convert(element: ElementNode): BlockNode | null {
    if (this.context.isExtension(element.typeName)) return this.slot(element);
    if (ACTION_BUILDERS.has(element.typeName)) {
      const action = actionOf(element, this.actionIndex++);
      return action ? actionsNode([action]) : null;
    }
    const type = BUILTIN_TYPES[element.typeName];
    if (!type) return null;
    const definition = this.context.definition(element.typeName);
    if (type === "card" || type === "stack") {
      const props = sanitizedProps(element, definition, CHILDREN_KEY);
      if (!props) return null;
      return { type, props, children: this.children(element.props.children) } as BlockNode;
    }
    if (type === "actions") {
      const items = this.actions(element.props.items);
      return items.length > 0 ? actionsNode(items) : null;
    }
    const props = sanitizedProps(element, definition, NO_KEYS);
    if (!props) return null;
    if (type === "image" && !isHttpsUrl(props.url)) return null;
    return { type, props } as BlockNode;
  }

  private slot(element: ElementNode): BlockNode {
    const key = element.componentId ?? `${element.typeName}:${this.placements.length}`;
    const occurrence = this.seen.get(key) ?? 0;
    if (occurrence === 0) this.placements.push({ key, element });
    this.seen.set(key, occurrence + 1);
    const id = `slot:${key}:${occurrence}`;
    const slot: OpenUISlotNode = { type: BLOCK_SLOT_TYPE, id, slot: key };
    return slot as unknown as BlockNode;
  }

  /** Children in order. A run of sibling `Link`/`Copy` calls becomes one actions row. */
  private children(value: unknown): BlockNode[] {
    const nodes: BlockNode[] = [];
    let run: BlockAction[] | null = null;
    for (const element of elementsIn(value)) {
      if (ACTION_BUILDERS.has(element.typeName)) {
        const action = actionOf(element, this.actionIndex++);
        if (!action) continue;
        if (run) run.push(action);
        else {
          run = [action];
          nodes.push(actionsNode(run));
        }
        continue;
      }
      run = null;
      const node = this.convert(element);
      if (node) nodes.push(node);
    }
    return nodes;
  }

  private actions(value: unknown): BlockAction[] {
    const items: BlockAction[] = [];
    for (const element of elementsIn(value)) {
      if (!ACTION_BUILDERS.has(element.typeName)) continue;
      const action = actionOf(element, this.actionIndex++);
      if (action) items.push(action);
    }
    return items;
  }
}

export interface ConvertedTree {
  root: BlockNode | null;
  placements: ExtensionPlacement[];
}

/** Converts the parsed root. Extension placements are listed once each, in reading order. */
export function convertOpenUITree(root: ElementNode, context: ConvertContext): ConvertedTree {
  const converter = new TreeConverter(context);
  const node = converter.convert(root);
  return { root: node, placements: converter.placements };
}
