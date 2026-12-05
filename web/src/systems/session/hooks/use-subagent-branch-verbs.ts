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
  useEffect(() => {
    if (registry) registry.trigger.published({ parentKey, entries: selectable });
  }, [registry, parentKey, selectable]);
  useEffect(() => {
    if (!registry) return;
    return () => registry.trigger.left({ parentKey });
  }, [registry, parentKey]);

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
