import type { TranscriptBlock, TranscriptNode } from "@compozy/extension-sdk/transcript";

import type { HandlerRegistry } from "../handler-registry.js";
import { isHostNode } from "../host-types.js";
import type { HostChild, HostNode } from "../host-types.js";
import { isRecord, optionalString, requiredString } from "../serialization-utils.js";

const HOST_PREFIX = "transcript-";
const CONTAINER_TYPES = new Set(["card", "stack"]);
const TEXT_TYPES = new Set(["text", "markdown"]);
const NODE_KEYS: ReadonlySet<string> = new Set(["children", "id", "content"]);
const ACTION_KEYS: ReadonlySet<string> = new Set(["children", "id", "onAction", "action"]);

interface WireNode {
  type: string;
  id?: string;
  props: Record<string, unknown>;
  children?: WireNode[];
}

interface SerializeState {
  /** `null` serializes a snapshot: `handler` actions need a live frame and are left out. */
  handlers: HandlerRegistry | null;
  actionCount: number;
}

/**
 * Serializes the committed host tree of a transcript component into a `TranscriptBlock v1`.
 * With a handler registry, `onAction` handlers become `handler` actions of a live frame.
 */
export function serializeTranscript(
  children: HostChild[],
  handlers: HandlerRegistry | null
): TranscriptBlock {
  const roots: HostNode[] = [];
  for (const child of children) {
    if (isHostNode(child) && !child.hidden) roots.push(child);
  }
  const root = roots[0];
  if (!root || roots.length > 1) {
    throw new Error("a transcript component must render one root node");
  }
  const state: SerializeState = { handlers, actionCount: 0 };
  handlers?.beginFrame();
  try {
    const node = serializeNode(root, state);
    if (!node) throw new Error("a transcript component must render one root node");
    return { block: "v1", root: node as unknown as TranscriptNode };
  } finally {
    handlers?.endFrame();
  }
}

function serializeNode(node: HostNode, state: SerializeState): WireNode | undefined {
  const type = nodeType(node);
  if (type === "actions") return serializeActions(node, state);
  const props = definedProps(node.props, NODE_KEYS);
  if (TEXT_TYPES.has(type)) {
    const content = node.props.content;
    props.content = requiredString(
      typeof content === "string" ? content : textContent(node),
      `${type} content`
    );
  }
  const result: WireNode = { type, props };
  const nodeID = optionalString(node.props.id);
  if (nodeID) result.id = nodeID;
  if (CONTAINER_TYPES.has(type)) {
    const nested = containerChildren(node, type, state);
    if (nested.length > 0) result.children = nested;
  }
  return result;
}

function containerChildren(node: HostNode, type: string, state: SerializeState): WireNode[] {
  const result: WireNode[] = [];
  for (const child of node.children) {
    if (!isHostNode(child)) {
      if (child.value.trim() !== "") {
        throw new Error(`${type} text must be wrapped in <Text>`);
      }
      continue;
    }
    if (child.hidden) continue;
    const serialized = serializeNode(child, state);
    if (serialized) result.push(serialized);
  }
  return result;
}

function serializeActions(node: HostNode, state: SerializeState): WireNode | undefined {
  const items: Record<string, unknown>[] = [];
  for (const child of node.children) {
    if (!isHostNode(child) || child.hidden) continue;
    if (child.type !== "transcript-action") {
      throw new Error("actions accept only <Action> children");
    }
    const action = serializeAction(child, state);
    if (action) items.push(action);
  }
  if (items.length === 0) return undefined;
  const result: WireNode = { type: "actions", props: { items } };
  const nodeID = optionalString(node.props.id);
  if (nodeID) result.id = nodeID;
  return result;
}

function serializeAction(
  node: HostNode,
  state: SerializeState
): Record<string, unknown> | undefined {
  const { onAction, action, id } = node.props;
  // Count every action before the snapshot skip: a default id is the same in the snapshot and
  // in each live frame.
  state.actionCount++;
  const actionID = optionalString(id) ?? `action_${state.actionCount}`;
  let target: Record<string, unknown>;
  if (isRecord(action)) {
    target = action;
  } else if (typeof onAction === "function") {
    if (!state.handlers) return undefined;
    const handler = state.handlers.bind(node, "onAction", onAction);
    if (!handler) return undefined;
    target = { kind: "handler", handler };
  } else {
    throw new Error("transcript actions require onAction or a declarative target");
  }
  return {
    ...definedProps(node.props, ACTION_KEYS),
    id: actionID,
    title: requiredString(node.props.title, "action title"),
    ...target,
  };
}

function nodeType(node: HostNode): string {
  if (!node.type.startsWith(HOST_PREFIX) || node.type === "transcript-action") {
    throw new Error(`unsupported transcript node: ${node.type}`);
  }
  return node.type.slice(HOST_PREFIX.length);
}

function textContent(node: HostNode): string {
  let result = "";
  for (const child of node.children) {
    if (isHostNode(child)) throw new Error("text accepts only strings and numbers");
    result += child.value;
  }
  return result;
}

/** The JSON props of a host node, without host-only keys and unset values. */
function definedProps(
  props: Record<string, unknown>,
  hostKeys: ReadonlySet<string>
): Record<string, unknown> {
  const result: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(props)) {
    if (value !== undefined && !hostKeys.has(key)) result[key] = value;
  }
  return result;
}
