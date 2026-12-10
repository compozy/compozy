/**
 * Per-fence store of resolve calls. Each `(fence_index, node_path)` resolves at most once for the
 * life of the fence: later renders read the stored result, and a streaming fence keeps the node
 * path it already requested so the render does not flicker while more text arrives.
 */
import { resolveRequestKey } from "./model";
import type {
  OpenUIResolveExtensionNode,
  OpenUIResolveRequest,
  OpenUIResolveResult,
} from "./types";

export type ResolveEntry = OpenUIResolveResult | "pending";

export interface ResolveStoreSnapshot {
  /** Results by `resolveRequestKey(fence_index, node_path)`. */
  results: ReadonlyMap<string, ResolveEntry>;
  /** Requested node path by placement key. */
  paths: ReadonlyMap<string, string>;
}

export interface ResolveStore {
  subscribe: (listener: () => void) => () => void;
  getSnapshot: () => ResolveStoreSnapshot;
  /** Starts one resolve. A key that was already requested is ignored. */
  start: (
    placementKey: string,
    request: OpenUIResolveRequest,
    resolve: OpenUIResolveExtensionNode
  ) => void;
}

/** A resolver that throws reads as an extension that did not answer. */
const UNAVAILABLE: OpenUIResolveResult = {
  kind: "notice",
  code: "component_extension_unavailable",
};

const EMPTY_SNAPSHOT: ResolveStoreSnapshot = { results: new Map(), paths: new Map() };

export function createResolveStore(): ResolveStore {
  let snapshot = EMPTY_SNAPSHOT;
  const listeners = new Set<() => void>();
  const emit = () => {
    for (const listener of listeners) listener();
  };
  const settle = (key: string, result: OpenUIResolveResult) => {
    const results = new Map(snapshot.results);
    results.set(key, result);
    snapshot = { ...snapshot, results };
    emit();
  };
  return {
    subscribe: listener => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    getSnapshot: () => snapshot,
    start: (placementKey, request, resolve) => {
      const key = resolveRequestKey(request.fenceIndex, request.nodePath);
      if (snapshot.results.has(key)) return;
      const results = new Map(snapshot.results);
      results.set(key, "pending");
      const paths = new Map(snapshot.paths);
      paths.set(placementKey, request.nodePath);
      snapshot = { results, paths };
      emit();
      resolve(request).then(
        result => settle(key, result),
        () => settle(key, UNAVAILABLE)
      );
    },
  };
}
