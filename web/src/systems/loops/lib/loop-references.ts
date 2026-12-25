import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import type { EditorEdge, EditorNode } from "./codec";
import type { LoopDefinition } from "../types";

export type LoopReferenceKind =
  | "input"
  | "node-output"
  | "node-status"
  | "fanout"
  | "trigger"
  | "generation";

export interface LoopReferenceSuggestion {
  /** The dotted path as it appears after `{{ .` or in a CEL identifier. */
  path: string;
  kind: LoopReferenceKind;
  detail: string;
}

function inputNames(definition: Pick<LoopDefinition, "inputs">): string[] {
  const inputs = definition.inputs;
  return inputs ? Object.keys(inputs) : [];
}

/** Topological ancestors of `nodeId` (nodes reachable by walking edges backwards). */
function upstreamNodeIds(nodeId: string, edges: readonly EditorEdge[]): Set<string> {
  const incoming = new Map<string, string[]>();
  for (const edge of edges) {
    const list = incoming.get(edge.target) ?? [];
    list.push(edge.source);
    incoming.set(edge.target, list);
  }
  const ancestors = new Set<string>();
  const queue = [...(incoming.get(nodeId) ?? [])];
  for (let head = 0; head < queue.length; head += 1) {
    const current = queue[head]!;
    if (ancestors.has(current)) continue;
    ancestors.add(current);
    for (const parent of incoming.get(current) ?? []) queue.push(parent);
  }
  return ancestors;
}

/**
 * Enumerates the reference paths reachable from a node. When `edges` are supplied, node
 * outputs are restricted to the current node's topological ancestors — the only nodes it
 * can legally reference (a forward reference is `unknown_reference` at publish). Without
 * edges, all-but-current nodes are offered. `item`/`index` appear only inside a fan-out
 * branch body; `trigger.*` only when a start binding can deliver a payload. Ordering is
 * stable for deterministic autocomplete. The linter still owns final resolution.
 */
export function buildReferenceNamespace(
  definition: Pick<LoopDefinition, "inputs" | "start">,
  options: {
    nodes: readonly EditorNode[];
    edges?: readonly EditorEdge[];
    currentNodeId?: string;
    inFanoutBranch?: boolean;
  } = { nodes: [] },
  locale = getLocale()
): LoopReferenceSuggestion[] {
  const suggestions: LoopReferenceSuggestion[] = [];
  for (const name of inputNames(definition)) {
    suggestions.push({
      path: `inputs.${name}`,
      kind: "input",
      detail: m.loops_declared_loop_input({}, { locale }),
    });
  }
  const ancestors =
    options.edges && options.currentNodeId
      ? upstreamNodeIds(options.currentNodeId, options.edges)
      : null;
  for (const node of options.nodes) {
    if (node.id === options.currentNodeId) continue;
    // With topology, offer only ancestors (the nodes this one can legally reference).
    if (ancestors && !ancestors.has(node.id)) continue;
    suggestions.push({
      path: `nodes.${node.id}.output`,
      kind: "node-output",
      detail: m.loops_value_output(
        { value: node.data.kind || node.data.nodeClass || "node" },
        { locale }
      ),
    });
    suggestions.push({
      path: `nodes.${node.id}.status`,
      kind: "node-status",
      detail: m.loops_per_node_terminal_status({}, { locale }),
    });
  }
  if (options.inFanoutBranch) {
    suggestions.push({
      path: "item",
      kind: "fanout",
      detail: m.loops_the_fanned_unit_fan_out_branch({}, { locale }),
    });
    suggestions.push({
      path: "index",
      kind: "fanout",
      detail: m.loops_the_fanned_index_fan_out_branch({}, { locale }),
    });
  }
  const TRIGGER_START_KINDS = new Set(["trigger", "webhook", "schedule"]);
  const hasTriggerStart = (definition.start ?? []).some(binding =>
    TRIGGER_START_KINDS.has(binding.kind)
  );
  if (hasTriggerStart) {
    suggestions.push({
      path: "trigger",
      kind: "trigger",
      detail: m.loops_the_activation_payload({}, { locale }),
    });
  }
  suggestions.push({
    path: "generation",
    kind: "generation",
    detail: m.loops_current_generation_number({}, { locale }),
  });
  return suggestions;
}

/**
 * Filters the namespace for a `{{ .`-triggered or CEL query. `query` is the partial
 * path already typed after the trigger (e.g. `inp`); an empty query returns all.
 */
export function filterReferences(
  suggestions: readonly LoopReferenceSuggestion[],
  query: string
): LoopReferenceSuggestion[] {
  const needle = foldSearchText(query.trim());
  if (needle === "") return [...suggestions];
  return suggestions.filter(suggestion => searchTextIncludes(suggestion.path, needle));
}

const CEL_ROOTS = ["inputs", "nodes", "item", "index", "trigger", "generation"];

function activeTemplateQuery(value: string, caret: number): string | null {
  const upToCaret = value.slice(0, caret);
  const open = upToCaret.lastIndexOf("{{");
  if (open === -1) return null;
  const close = upToCaret.lastIndexOf("}}");
  if (close > open) return null;
  const fragment = upToCaret.slice(open + 2).replace(/^\s*\.?/, "");
  // A space after the reference path means the author moved on to a function/pipe.
  if (/\s/.test(fragment)) return null;
  return fragment;
}

function activeCelQuery(value: string, caret: number): string | null {
  const match = value.slice(0, caret).match(/[A-Za-z_][A-Za-z0-9_.]*$/);
  if (!match) return null;
  const token = match[0];
  const firstSegment = token.split(".")[0];
  // Only offer the picker on a token that could be a namespace path, not on a CEL
  // function/operator identifier — so `size(` or `matches` never pops the list.
  const rootish = CEL_ROOTS.some(
    root => root.startsWith(firstSegment) || firstSegment.startsWith(root)
  );
  return rootish ? token : null;
}

/**
 * The active reference fragment under the caret, or `null` when not in a reference.
 * `template` mode reads a `{{ .partial` fragment; `cel` mode reads a trailing namespace
 * identifier (`nodes.`, `inputs.`, `item`, …) since CEL conditions have no braces.
 */
export function activeReferenceQuery(
  value: string,
  caret: number,
  mode: "template" | "cel" = "template"
): string | null {
  return mode === "cel" ? activeCelQuery(value, caret) : activeTemplateQuery(value, caret);
}
