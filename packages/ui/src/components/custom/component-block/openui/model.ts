/**
 * The render model of one `openui` fence (spec "Agent origin", steps 0–2):
 * 0. Replay first: snapshot names parse through permissive definitions, and a node with a
 *    snapshot at its `(fence_index, node_path)` renders that snapshot whatever the library says.
 *    A historical node without a snapshot is re-validated against the current library.
 * 1. The fence parses against the session library; built-in nodes render at once.
 * 2. Each other extension node gets a resolve request once its node path is final.
 * Node paths come from a parse where every name is permissive, so they depend on the text only.
 */
import type { BlockNode } from "../types";
import { convertOpenUITree, extensionProps, type ExtensionPlacement } from "./convert";
import {
  elementsById,
  isStableParse,
  parseCurrentOpenUIFence,
  parseOpenUIFence,
  parseOpenUIStructure,
  structurePaths,
  type ElementNode,
} from "./parse";
import type {
  OpenUIComponentDescriptor,
  OpenUILibrary,
  OpenUIResolveRequest,
  OpenUISnapshot,
} from "./types";

/**
 * At most this many extension nodes per message, in source order. Earlier fences of the message
 * take their share first. The daemon also enforces the limit.
 */
export const OPENUI_RESOLVE_LIMIT = 20;

export type OpenUISlotState =
  | { kind: "snapshot"; snapshot: OpenUISnapshot }
  | { kind: "pending"; componentId: string; title: string }
  | { kind: "inactive"; componentId: string; title: string }
  | { kind: "limit" }
  | { kind: "dropped" }
  | { kind: "resolve"; componentId: string; title: string; requestKey: string | null };

export interface PlacementRequest {
  placementKey: string;
  request: OpenUIResolveRequest;
}

export type OpenUIFenceModel =
  | { kind: "loading" }
  | { kind: "code" }
  | {
      kind: "block";
      root: BlockNode;
      /** Set when the fence root itself is an extension node. */
      rootSlot: string | null;
      slots: ReadonlyMap<string, OpenUISlotState>;
      requests: readonly PlacementRequest[];
    };

export interface FenceModelInput {
  code: string;
  fenceIndex: number;
  /** The message stopped streaming: the fence text is final. */
  complete: boolean;
  library: OpenUILibrary | null | undefined;
  snapshots: readonly OpenUISnapshot[];
  /** Node paths already requested by this fence, by placement key. */
  rememberedPaths: ReadonlyMap<string, string>;
  /** Extension nodes of earlier fences in the message that count toward the limit. */
  rankOffset?: number;
}

export function resolveRequestKey(fenceIndex: number, nodePath: string): string {
  return `${fenceIndex}:${nodePath}`;
}

interface PlacementContext {
  input: FenceModelInput;
  descriptors: ReadonlyMap<string, OpenUIComponentDescriptor>;
  historical: ReadonlySet<string>;
  snapshots: readonly OpenUISnapshot[];
  paths: ReadonlyMap<string, string>;
  stable: boolean;
  current: () => ReadonlyMap<string, ElementNode>;
}

function snapshotAt(
  snapshots: readonly OpenUISnapshot[],
  path: string | undefined,
  name: string
): OpenUISnapshot | undefined {
  if (!path) return undefined;
  return snapshots.find(snapshot => snapshot.nodePath === path && snapshot.openuiName === name);
}

/** The element whose props a resolve sends, or `null` when current validation drops it. */
function currentElement(
  placement: ExtensionPlacement,
  context: PlacementContext
): ElementNode | null {
  const name = placement.element.typeName;
  if (!context.historical.has(name)) return placement.element;
  const element = context.current().get(placement.key);
  return element?.typeName === name ? element : null;
}

function placementState(
  placement: ExtensionPlacement,
  rank: number,
  context: PlacementContext
): { state: OpenUISlotState; request?: PlacementRequest } {
  const name = placement.element.typeName;
  const path =
    (context.stable ? context.paths.get(placement.key) : undefined) ??
    context.input.rememberedPaths.get(placement.key);
  const snapshot = snapshotAt(context.snapshots, path, name);
  if (snapshot?.status === "pending") {
    return {
      state: { kind: "pending", componentId: snapshot.componentId, title: snapshot.title },
    };
  }
  if (snapshot) return { state: { kind: "snapshot", snapshot } };

  const descriptor = context.descriptors.get(name);
  if (!descriptor) return { state: { kind: "dropped" } };
  const base = { componentId: descriptor.id, title: descriptor.title };
  if (descriptor.status === "extension_inactive") return { state: { kind: "inactive", ...base } };
  const element = currentElement(placement, context);
  if (!element) return { state: { kind: "dropped" } };
  if (rank >= OPENUI_RESOLVE_LIMIT) return { state: { kind: "limit" } };

  const requestKey = path ? resolveRequestKey(context.input.fenceIndex, path) : null;
  const state: OpenUISlotState = { kind: "resolve", ...base, requestKey };
  if (!path || !context.stable || element.partial) return { state };
  const request: OpenUIResolveRequest = {
    fenceIndex: context.input.fenceIndex,
    nodePath: path,
    openuiName: name,
    component: descriptor.id,
    props: extensionProps(element),
  };
  return { state, request: { placementKey: placement.key, request } };
}

/** A slot that renders nothing does not count toward the limit. */
function isDroppedPlacement(placement: ExtensionPlacement, context: PlacementContext): boolean {
  const name = placement.element.typeName;
  const path = context.paths.get(placement.key) ?? context.input.rememberedPaths.get(placement.key);
  if (snapshotAt(context.snapshots, path, name)) return false;
  const descriptor = context.descriptors.get(name);
  if (!descriptor) return true;
  if (descriptor.status === "extension_inactive") return false;
  return currentElement(placement, context) === null;
}

function placementStates(placements: readonly ExtensionPlacement[], context: PlacementContext) {
  const slots = new Map<string, OpenUISlotState>();
  const requests: PlacementRequest[] = [];
  let rank = context.input.rankOffset ?? 0;
  for (const placement of placements) {
    if (isDroppedPlacement(placement, context)) {
      slots.set(placement.key, { kind: "dropped" });
      continue;
    }
    const { state, request } = placementState(placement, rank, context);
    rank += 1;
    slots.set(placement.key, state);
    if (request) requests.push(request);
  }
  return { slots, requests };
}

/**
 * One descriptor per OpenUI name. An active descriptor wins over an inactive one with the same
 * name, so a disabled extension never shadows the component the daemon advertises.
 */
function descriptorsByName(library: OpenUILibrary): ReadonlyMap<string, OpenUIComponentDescriptor> {
  const descriptors = new Map<string, OpenUIComponentDescriptor>();
  for (const component of library.components) {
    const existing = descriptors.get(component.openuiName);
    if (!existing || existing.status === "extension_inactive") {
      descriptors.set(component.openuiName, component);
    }
  }
  return descriptors;
}

/** Names that parse without a schema: historical snapshots and inactive-only components. */
function permissiveNames(
  descriptors: ReadonlyMap<string, OpenUIComponentDescriptor>,
  historical: ReadonlySet<string>
): readonly string[] {
  const names = new Set(historical);
  for (const [name, descriptor] of descriptors) {
    if (descriptor.status === "extension_inactive") names.add(name);
  }
  return [...names].sort();
}

function definitionOf(library: OpenUILibrary, name: string) {
  const definition = library.schema.$defs?.[name];
  return typeof definition === "object" && definition !== null ? definition : undefined;
}

type FencePlacements =
  | { kind: "model"; model: OpenUIFenceModel }
  | {
      kind: "placements";
      root: BlockNode;
      parsedRoot: ElementNode | null;
      placements: readonly ExtensionPlacement[];
      context: PlacementContext;
    };

/** Parses a fence and classifies its extension placements against the library. */
function fencePlacements(input: FenceModelInput): FencePlacements {
  const { library } = input;
  if (library === null) return { kind: "model", model: { kind: "code" } };
  // The library is loading: a skeleton, so a settled fence does not flash its source first.
  if (library === undefined) return { kind: "model", model: { kind: "loading" } };

  const unresolved: OpenUIFenceModel = { kind: input.complete ? "code" : "loading" };
  const snapshots = input.snapshots.filter(snapshot => snapshot.fenceIndex === input.fenceIndex);
  const historical = new Set(snapshots.map(snapshot => snapshot.openuiName));
  const descriptors = descriptorsByName(library);
  const parsed = parseOpenUIFence(input.code, library, permissiveNames(descriptors, historical));
  if (!parsed.root || (input.complete && parsed.meta.incomplete)) {
    return { kind: "model", model: unresolved };
  }

  const tree = convertOpenUITree(parsed.root as ElementNode, {
    isExtension: name => descriptors.has(name) || historical.has(name),
    definition: name => definitionOf(library, name),
  });
  if (!tree.root) return { kind: "model", model: unresolved };
  if (tree.placements.length === 0) {
    return {
      kind: "model",
      model: { kind: "block", root: tree.root, rootSlot: null, slots: new Map(), requests: [] },
    };
  }

  const structure = parseOpenUIStructure(input.code, library.root);
  let current: ReadonlyMap<string, ElementNode> | null = null;
  const context: PlacementContext = {
    input,
    descriptors,
    historical,
    snapshots,
    paths: structurePaths(structure.root),
    stable: input.complete || isStableParse(structure),
    current: () => {
      current ??= elementsById(parseCurrentOpenUIFence(input.code, library).root);
      return current;
    },
  };
  return {
    kind: "placements",
    root: tree.root,
    parsedRoot: parsed.root as ElementNode,
    placements: tree.placements,
    context,
  };
}

/** Builds the fence model. Pure: the same input always gives the same model. */
export function buildFenceModel(input: FenceModelInput): OpenUIFenceModel {
  const fence = fencePlacements(input);
  if (fence.kind === "model") return fence.model;
  const { slots, requests } = placementStates(fence.placements, fence.context);
  const rootKey = fence.parsedRoot?.componentId;
  const rootSlot = fence.placements.some(placement => placement.element === fence.parsedRoot)
    ? (rootKey ?? fence.placements[0]?.key ?? null)
    : null;
  return { kind: "block", root: fence.root, rootSlot, slots, requests };
}

const rankedCounts = new WeakMap<OpenUILibrary, Map<string, number>>();

/** Extension nodes of one complete fence that count toward the message limit. */
function rankedPlacementCount(
  code: string,
  fenceIndex: number,
  library: OpenUILibrary,
  snapshots: readonly OpenUISnapshot[]
): number {
  const own = snapshots.filter(snapshot => snapshot.fenceIndex === fenceIndex);
  const key = JSON.stringify([
    fenceIndex,
    code,
    own.map(snapshot => [snapshot.nodePath, snapshot.openuiName]),
  ]);
  let counts = rankedCounts.get(library);
  if (!counts) {
    counts = new Map();
    rankedCounts.set(library, counts);
  }
  const cached = counts.get(key);
  if (cached !== undefined) return cached;
  let count = 0;
  try {
    const fence = fencePlacements({
      code,
      fenceIndex,
      complete: true,
      library,
      snapshots: own,
      rememberedPaths: new Map(),
    });
    if (fence.kind === "placements") {
      count = fence.placements.filter(
        placement => !isDroppedPlacement(placement, fence.context)
      ).length;
    }
  } catch (error) {
    // The failing fence has its own fallback. Its count must not fail a later fence.
    console.error("Could not count OpenUI placements.", error);
  }
  counts.set(key, count);
  return count;
}

/**
 * The extension nodes of the fences before `fenceIndex` that count toward the message limit, so
 * the limit keeps the first 20 nodes of the message in source order. A fence before this one is
 * closed, so its count is final.
 */
export function messageRankOffset(
  fenceCodes: readonly string[] | undefined,
  fenceIndex: number,
  library: OpenUILibrary | null | undefined,
  snapshots: readonly OpenUISnapshot[]
): number {
  if (!fenceCodes || !library) return 0;
  let offset = 0;
  for (let index = 0; index < fenceIndex && index < fenceCodes.length; index += 1) {
    offset += rankedPlacementCount(fenceCodes[index] ?? "", index, library, snapshots);
  }
  return offset;
}
