import { use, useEffect, useMemo } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { SubagentRowVerbs } from "../components/session-list/session-list-subagent-menu";
import type { SubagentRowSelection } from "./use-subagent-row-selection";
import type { SubagentView } from "../components/subagents/types";
import { SessionSubagentActionsContext } from "../contexts/session-subagent-actions-context-value";
import {
  isSubagentSelectable,
  subagentParentRowKey,
  subagentSelectionKey,
  type SubagentActionScope,
  type SubagentSelectionEntry,
} from "../lib/subagent-selection";
import type { SessionRowSelection } from "./use-session-selection";

/**
 * One open subagent branch's verbs and selection: each row's menu verbs in the parent's scope,
 * and its place in the list's bulk selection. While the branch shows them, its delegated rows are
 * published to the list's subagent registry, so ranges, Select all and the selection's verbs
 * reach them; folding the branch withdraws its order but keeps selected rows' verbs.
 */
export function useSubagentBranchVerbs(input: {
  workspaceId: string;
  sessionId: string;
  profile?: string;
  /** Present only for a remote parent. */
  computerId?: ComputerId;
  canOperate: boolean;
  /** The parent is archived: its subagents cannot unarchive until it does. */
  parentArchived?: boolean;
  rows: readonly SubagentView[];
  /** The parent's whole roster once its read is complete; null while pages remain. */
  roster?: readonly SubagentView[] | null;
  selection?: SessionRowSelection;
}) {
  const { workspaceId, sessionId, profile, computerId, canOperate, rows, selection } = input;
  const parentArchived = input.parentArchived === true;
  const actions = use(SessionSubagentActionsContext);
  const scope = useMemo<SubagentActionScope>(
    () => ({
      workspaceId,
      sessionId,
      profile: profile ?? "",
      ...(computerId ? { computerId } : {}),
      ...(parentArchived ? { parentArchived } : {}),
    }),
    [workspaceId, sessionId, profile, computerId, parentArchived]
  );
  const registry = canOperate && actions ? selection?.subagentRegistry : undefined;
  const parentKey = subagentParentRowKey(scope);
  const selectable = useMemo(
    () =>
      rows.flatMap<SubagentSelectionEntry>(subagent =>
        isSubagentSelectable(subagent)
          ? [{ key: subagentSelectionKey(scope, subagent.id), subagent, scope }]
          : []
      ),
    [rows, scope]
  );
  const rosterComplete = input.roster != null;
  useEffect(() => {
    if (registry)
      registry.trigger.published({ parentKey, entries: selectable, complete: rosterComplete });
  }, [registry, parentKey, selectable, rosterComplete]);
  useEffect(() => {
    if (!registry) return;
    return () => registry.trigger.left({ parentKey });
  }, [registry, parentKey]);
  // A complete read is authoritative: selected rows it no longer names are gone. The key list is
  // serialized so a new copy of the same roster does not run the effect again. Selection keys
  // hold the U+0001 separator themselves, so only JSON keeps each key whole.
  const rosterKeys =
    input.roster &&
    JSON.stringify(
      input.roster.flatMap(subagent =>
        isSubagentSelectable(subagent) ? [subagentSelectionKey(scope, subagent.id)] : []
      )
    );
  useEffect(() => {
    if (registry && rosterKeys)
      registry.trigger.rosterRead({ parentKey, keys: JSON.parse(rosterKeys) as string[] });
  }, [registry, parentKey, rosterKeys]);

  const verbsOf = (subagent: SubagentView): SubagentRowVerbs | undefined =>
    actions && canOperate
      ? {
          onRename: () => actions.openRename(subagent, scope),
          onMarkSeen: () => actions.act("mark-seen", subagent, scope),
          onStop: () => actions.stop(subagent, scope),
          onArchive: () => actions.act("archive", subagent, scope),
          // Unarchive can only fail under an archived parent, so the row does not offer it.
          ...(parentArchived
            ? {}
            : { onUnarchive: () => actions.act("unarchive", subagent, scope) }),
          onDelete: () => actions.openDelete(subagent, scope),
        }
      : undefined;
  const bulkOf = (subagent: SubagentView): SubagentRowSelection | undefined =>
    registry && selection && isSubagentSelectable(subagent)
      ? { key: subagentSelectionKey(scope, subagent.id), selection }
      : undefined;
  return { verbsOf, bulkOf };
}
