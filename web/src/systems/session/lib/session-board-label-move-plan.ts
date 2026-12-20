import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "./session-board-label-columns";
import type { BoardStatusLabelLane } from "./session-board-status-label-lanes";
import type {
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionRootLabelsPatchRequest,
} from "./session-labels-types";
import type { SessionPayload } from "../types";

/** A Multiple-group move that still adds the target value after it removes `removeLabelIds`. */
export interface MultipleGroupAddStep {
  kind: "add";
  removeLabelIds: string[];
  sourceName?: string;
}

/**
 * Plans the removal half of a Multiple-group move (`_uiux.md` §F). A root shows once per
 * assigned value, so a move removes only the value of the column or lane it leaves. Sibling
 * values and labels of other groups stay. Returns `add` when the target value still needs
 * assignment; otherwise returns the final plan.
 */
export function planMultipleGroupMove(
  input: {
    card: SessionPayload;
    sk: string;
    sourceCatalog: SessionLabelSourceCatalog;
    groupId: string;
    groupName: string;
    targetColumn: SessionBoardLabelColumnIdentity;
    sourceColumn?: SessionBoardLabelColumnIdentity;
  },
  locale: Locale = getLocale()
): BoardLabelDropPlan | MultipleGroupAddStep {
  const { card, sk, sourceCatalog, groupId, groupName, targetColumn, sourceColumn } = input;
  const assigned = (card.session_labels ?? []).filter(label => label.group_id === groupId);
  const sourceId =
    sourceColumn && sourceColumn.bucketId !== null
      ? (sourceColumn.sourceLabelId.get(sk) ?? null)
      : null;
  const source = sourceId ? assigned.find(label => label.id === sourceId) : undefined;
  const invalidSource =
    !sourceColumn || (sourceColumn.bucketId === null ? assigned.length > 0 : !source);
  if (invalidSource) {
    return {
      kind: "refuse",
      reason: m.session_list_this_session_no_longer_has_value_reload_and(
        {
          value: sourceColumn?.label ?? m.session_list_this_value({}, { locale }),
        },
        { locale }
      ),
    };
  }
  const removeLabelIds = source ? [source.id] : [];

  if (targetColumn.bucketId === null) {
    if (!source) return { kind: "noop" };
    return {
      kind: "clear",
      groupId,
      groupName,
      catalogRevision: sourceCatalog.revision,
      preview: m.session_list_remove_name({ name: source.name }, { locale }),
      removeLabelIds,
    };
  }

  const targetId = targetColumn.sourceLabelId.get(sk) ?? null;
  if (targetId !== null && targetId === source?.id) return { kind: "noop" };
  const assignedTarget = targetId ? assigned.find(label => label.id === targetId) : undefined;
  if (assignedTarget) {
    // The root already shows in the target: drop only the source occurrence.
    if (!source) return { kind: "noop" };
    return {
      kind: "set",
      groupId,
      labelId: assignedTarget.id,
      labelName: assignedTarget.name,
      catalogRevision: sourceCatalog.revision,
      preview: m.session_list_remove_name({ name: source.name }, { locale }),
      removeLabelIds,
      skipAdd: true,
    };
  }
  return { kind: "add", removeLabelIds, ...(source ? { sourceName: source.name } : {}) };
}

/**
 * Builds the compare-and-swap root label patch for a direct board move. Single groups keep the
 * `clear_group` and `add` writes. Multiple groups send `add` and `remove` so siblings stay.
 */
export function boardLabelMovePatch(
  plan: Extract<BoardLabelDropPlan, { kind: "set" | "clear" }>,
  expectedRevision: string
): SessionRootLabelsPatchRequest {
  const base = { expected_revision: expectedRevision, catalog_revision: plan.catalogRevision };
  if (plan.kind === "clear") {
    return plan.removeLabelIds
      ? { ...base, remove: plan.removeLabelIds }
      : { ...base, clear_group: plan.groupId };
  }
  return {
    ...base,
    ...(plan.skipAdd ? {} : { add: [plan.labelId] }),
    ...(plan.removeLabelIds && plan.removeLabelIds.length > 0
      ? { remove: plan.removeLabelIds }
      : {}),
  };
}

/**
 * Projects a Kanban Status label swimlane into the drop identity the board move planner reads.
 * Lane moves and column moves therefore share one planner and one source guard set.
 */
export function boardStatusLaneMoveTarget(
  lane: BoardStatusLabelLane,
  groupRef: SessionLabelRef
): SessionBoardLabelColumnIdentity {
  return {
    kind: "label",
    groupRef,
    key: lane.key,
    bucketId: lane.bucket.isMissing ? null : lane.key,
    label: lane.name,
    color: lane.color,
    archived: lane.archived,
    count: lane.count,
    sourceLabelId: lane.bucket.labelIdBySource,
  };
}

export type BoardLabelMoveOption = {
  column: SessionBoardLabelColumnIdentity;
  plan: BoardLabelDropPlan;
};

export function collectBoardLabelMoveOptions(
  columns: readonly SessionBoardLabelColumnIdentity[],
  planMoveToColumn: (column: SessionBoardLabelColumnIdentity) => BoardLabelDropPlan
): BoardLabelMoveOption[] {
  const moveOptions: BoardLabelMoveOption[] = [];
  for (const column of columns) {
    const plan = planMoveToColumn(column);
    if (plan.kind !== "noop" && plan.kind !== "refuse") {
      moveOptions.push({ column, plan });
    }
  }
  return moveOptions;
}
