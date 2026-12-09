import { useEffect, useState, useSyncExternalStore } from "react";

import { buildFenceModel, type OpenUIFenceModel, type PlacementRequest } from "../openui/model";
import { createResolveStore, type ResolveEntry } from "../openui/resolve-store";
import type { OpenUIFenceHost, OpenUISnapshot } from "../openui/types";

const NO_SNAPSHOTS: readonly OpenUISnapshot[] = [];

export interface OpenUIFenceState {
  model: OpenUIFenceModel;
  /** Resolve results by `resolveRequestKey(fence_index, node_path)`. */
  results: ReadonlyMap<string, ResolveEntry>;
}

function pendingRequests(model: OpenUIFenceModel): readonly PlacementRequest[] {
  return model.kind === "block" ? model.requests : [];
}

/**
 * The render model of one `openui` fence and its resolve results. Each extension node whose node
 * path is final resolves once through the host; a snapshot of the node skips the call.
 */
export function useOpenUIFence(
  code: string,
  fenceIndex: number,
  complete: boolean,
  host: OpenUIFenceHost
): OpenUIFenceState {
  const [store] = useState(createResolveStore);
  const state = useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
  const model = buildFenceModel({
    code,
    fenceIndex,
    complete,
    library: host.library,
    snapshots: host.snapshots ?? NO_SNAPSHOTS,
    rememberedPaths: state.paths,
  });
  const resolve = host.resolveExtensionNode;
  // A string key keeps the effect from running again for an equal request list.
  const requestsKey = JSON.stringify(pendingRequests(model));
  useEffect(() => {
    if (!resolve) return;
    const requests = JSON.parse(requestsKey) as PlacementRequest[];
    for (const { placementKey, request } of requests) store.start(placementKey, request, resolve);
  }, [requestsKey, resolve, store]);
  return { model, results: state.results };
}
