import { hashKey, type QueryClient } from "@tanstack/react-query";

import type { FilesRootRef } from "../adapters/files-api";
import { filesKeys } from "./query-keys";

/** Why the files are read again: a session ended a turn, or the operator came back. */
export type AutoRefreshTrigger = "turn" | "focus";

/**
 * How long one refresh answers for a trigger. Moving between windows fires focus often, and the
 * disk does not change that fast. Each window sees the end of one turn within the same moment.
 */
const COVERS_MS: Record<AutoRefreshTrigger, number> = { turn: 250, focus: 2_000 };

type RefreshTimes = Record<AutoRefreshTrigger, number>;

const log = new WeakMap<QueryClient, Map<string, RefreshTimes>>();

function rootTimes(client: QueryClient, root: FilesRootRef): RefreshTimes {
  const roots = log.get(client) ?? new Map<string, RefreshTimes>();
  log.set(client, roots);
  const key = hashKey(filesKeys.root(root));
  const times = roots.get(key) ?? { turn: -Infinity, focus: -Infinity };
  roots.set(key, times);
  return times;
}

/**
 * Whether the last automatic refresh of `root` also answers for a trigger that comes now. A refresh
 * reads all that the root has on screen, so one is enough for all windows of the root.
 */
export function isAutoRefreshed(
  client: QueryClient,
  root: FilesRootRef,
  trigger: AutoRefreshTrigger
): boolean {
  return Date.now() - rootTimes(client, root)[trigger] < COVERS_MS[trigger];
}

/** Records a refresh that starts now. */
export function recordAutoRefresh(
  client: QueryClient,
  root: FilesRootRef,
  trigger: AutoRefreshTrigger
): void {
  const times = rootTimes(client, root);
  times.focus = Date.now();
  // A focus refresh can start just before a turn writes its last file, so it covers no turn.
  if (trigger === "turn") times.turn = times.focus;
}

/** Makes the next return read again: a turn ended and no window on screen read its files. */
export function expireAutoRefresh(client: QueryClient, root: FilesRootRef): void {
  rootTimes(client, root).focus = -Infinity;
}
