/** Which cached session reads a change on the catalog stream reaches. */
import type { QueryKey } from "@tanstack/react-query";

import type { SessionListFilters } from "../types";
import { sessionKeys } from "./query-keys";
import { isWholeCatalogKey } from "./session-catalog-changes";
import { isLabeledCatalogQuery } from "./session-labeled-catalog-gate-keys";
import { queryKeyHasScope } from "./session-query-policy";

type ComputerSessionKeys = ReturnType<typeof sessionKeys.forComputer>;

export interface CatalogChange {
  workspace_id: string;
  profile_name?: string;
  kind?: string;
  session_id?: string;
  name_changed?: boolean;
  execution_location_changed?: boolean;
}

type CatalogReadScope = SessionListFilters & {
  profile?: string;
  all_profiles?: boolean;
  workspace_ids?: string[];
};

/**
 * A label catalog change (rename, recolor, archive) names a profile but no workspace. It reaches
 * that profile's label-bearing reads in every workspace: rows that project labels and
 * label-constrained reads. Plain facets and folders carry no label data, so they keep their reads.
 */
function labelCatalogReadAffected(family: unknown, scope: CatalogReadScope | undefined) {
  if (family === "folders" || !scope || typeof scope !== "object") return false;
  return scope.include_labels === true || isLabeledCatalogQuery(scope);
}

export function catalogReadAffected(
  key: QueryKey,
  change: CatalogChange | undefined,
  keys: ComputerSessionKeys
): boolean {
  if (!change || !queryKeyHasScope(key, keys.lists())) return true;
  // Folders and the manual order move no session in or out, and a whole catalog shows neither.
  if (change.kind === "layout" && !change.execution_location_changed && isWholeCatalogKey(key))
    return false;
  const listsBase = keys.lists().length;
  const labelCatalog = change.kind === "label_catalog";
  const workspace = change.workspace_id || "@user";
  const keyedWorkspace = typeof key[listsBase] === "string" ? key[listsBase] : "";
  if (!labelCatalog && keyedWorkspace && keyedWorkspace !== workspace) return false;
  const family = key[listsBase + 1];
  if (family === "folders" && !labelCatalog)
    return (
      !change.profile_name || !key[listsBase + 2] || key[listsBase + 2] === change.profile_name
    );
  const scope = (typeof family === "object" ? family : key[listsBase + 2]) as
    | CatalogReadScope
    | undefined;
  if (labelCatalog && !labelCatalogReadAffected(family, scope)) return false;
  if (!scope || typeof scope !== "object") return true;
  if (
    change.profile_name &&
    scope.profile &&
    !scope.all_profiles &&
    scope.profile !== change.profile_name
  )
    return false;
  if (labelCatalog) return true;
  return (
    !scope.workspace_ids?.length ||
    scope.workspace_ids.includes(workspace) !== (scope.workspace_match === "is_not")
  );
}

/**
 * Interaction reads whose every change upserts a session on the catalog stream: a main
 * session's relayed asks (the asking descendant upserts) and its restart-expired asks
 * (the expiring session upserts, and the reconnect after a restart wakes every scope).
 * While the stream is live these reads keep only a safety cadence, so its wake re-reads them.
 */
const STREAM_COVERED_INTERACTIONS: ReadonlySet<unknown> = new Set(["descendants", "settled"]);

export function isStreamCoveredInteractionRead(
  key: QueryKey,
  keys: ComputerSessionKeys,
  workspaces: ReadonlySet<string>,
  everyWorkspace: boolean
): boolean {
  const base = keys.all.length;
  const workspaceKey = key[base + 1];
  return (
    queryKeyHasScope(key, keys.all) &&
    key[base] === "workspace" &&
    key[base + 2] === "detail" &&
    key[base + 4] === "interactions" &&
    STREAM_COVERED_INTERACTIONS.has(key[base + 5]) &&
    // The User scope reaches the wake as `@user`; its reads may key it either way.
    (everyWorkspace ||
      (typeof workspaceKey === "string" && workspaces.has(workspaceKey || "@user")))
  );
}

/**
 * The live questions of a session. Only a `clarify` event of its open stream rereads them, and a
 * restart ends that stream with no event. Without a reread, a question of the lost turn stays in the
 * cache, and the dock shows it again after the daemon closes its stored record.
 */
export function isLiveQuestionRead(key: QueryKey, keys: ComputerSessionKeys): boolean {
  const base = keys.all.length;
  return (
    queryKeyHasScope(key, keys.all) &&
    key[base] === "workspace" &&
    key[base + 2] === "detail" &&
    key[base + 4] === "clarifications"
  );
}
