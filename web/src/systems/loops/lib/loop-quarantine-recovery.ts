import type {
  LoopBulkNodeResponse,
  LoopBulkNodeResultItem,
  LoopWatchEventOverride,
} from "../types";
import type { LoopNodeLifecycle } from "./loop-node-lifecycle";
import { humanizeLoopNodeId } from "./loop-node-labels";
import { isWatchQuarantineReason, quarantineEntryNeedsWatchAmend } from "./loop-quarantine-entry";

export {
  composeWatchFilter,
  extractNodeWatchContext,
  findRetiredWatchField,
  isRetiredWatchEvent,
  plainWaitEventLabel,
  prefillWatchFilter,
  RETIRED_WATCH_EVENT_REPLACEMENTS,
  RETIRED_WATCH_FIELD_REPLACEMENTS,
  validateWatchAmendDraft,
  WAIT_EVENT_OPTIONS,
  type NodeWatchContext,
  type WaitEventOption,
  type WatchAmendValidationInput,
  type WatchAmendValidationResult,
  type WatchFilterPrefill,
} from "./loop-quarantine-watch";

export const UPGRADE_QUARANTINE_REASONS = [
  "upgrade_unclassified",
  "retired_task_gate",
  "retired_watch_event",
  "retired_watch_field",
] as const;

export type UpgradeQuarantineReason = (typeof UPGRADE_QUARANTINE_REASONS)[number];

export type BulkQuarantineAction = "requeue" | "cancel" | "amend";

export interface QuarantineCauseGroup {
  reason: string;
  isUpgradeReason: boolean;
  isWatchReason: boolean;
  nodes: LoopNodeLifecycle[];
  changedCount: number;
  leftCount: number;
  singleNode: LoopNodeLifecycle | null;
}

export interface QuarantinePartition {
  groups: QuarantineCauseGroup[];
  genericNodes: LoopNodeLifecycle[];
}

const UPGRADE_REASON_ORDER = new Map<string, number>(
  UPGRADE_QUARANTINE_REASONS.map((reason, index) => [reason, index])
);

/**
 * Partitions quarantined nodes into grouped cause rows (one row per non-empty `reason`,
 * matching backend bulk endpoints) and ungrouped generic failure-chain nodes.
 */
export function partitionQuarantinedNodes(
  nodes: readonly LoopNodeLifecycle[]
): QuarantinePartition {
  const byReason = new Map<string, LoopNodeLifecycle[]>();
  const genericNodes: LoopNodeLifecycle[] = [];

  for (const node of nodes) {
    if (!node.quarantined) continue;
    const reason = node.quarantineEntry?.reason?.trim() ?? "";
    if (reason === "") {
      genericNodes.push(node);
      continue;
    }
    const bucket = byReason.get(reason);
    if (bucket) bucket.push(node);
    else byReason.set(reason, [node]);
  }

  const sortedReasons = [...byReason.keys()].sort((left, right) => {
    const leftOrder = UPGRADE_REASON_ORDER.get(left) ?? Number.MAX_SAFE_INTEGER;
    const rightOrder = UPGRADE_REASON_ORDER.get(right) ?? Number.MAX_SAFE_INTEGER;
    return leftOrder !== rightOrder ? leftOrder - rightOrder : left.localeCompare(right);
  });

  const groups: QuarantineCauseGroup[] = sortedReasons.map(reason => {
    const members = byReason.get(reason) ?? [];
    const isWatchReason = isWatchQuarantineReason(reason);
    const changedCount = isWatchReason
      ? members.filter(node => !quarantineEntryNeedsWatchAmend(node.quarantineEntry)).length
      : members.length;
    return {
      reason,
      isUpgradeReason: UPGRADE_REASON_ORDER.has(reason),
      isWatchReason,
      nodes: members,
      changedCount,
      leftCount: Math.max(0, members.length - changedCount),
      singleNode: members.length === 1 ? members[0] : null,
    };
  });

  return { groups, genericNodes };
}

export interface QuarantineReasonCopy {
  title: string;
  detail: string;
  whatHappened: string;
  changeActionLabel: string;
  changeAllLabel: string;
  singleChangeLabel: string;
}

export function quarantineReasonCopy(
  reason: string,
  count: number,
  singleLabel?: string
): QuarantineReasonCopy {
  const single = count === 1;
  const subject = single ? (singleLabel ?? "This step") : `${count} steps`;
  switch (reason) {
    case "upgrade_unclassified":
      return {
        title: single
          ? `${subject} wasn't finished during the upgrade`
          : `${count} steps weren't finished during the upgrade`,
        detail: single
          ? "It stopped mid-step during the upgrade, so CompozyOS couldn't tell if it finished. Retry it or cancel it."
          : "They stopped mid-step during the upgrade, so CompozyOS couldn't tell if they finished. Retry them or cancel them.",
        whatHappened:
          "This step was still running when the upgrade started, so CompozyOS couldn't tell whether it finished. It won't rerun on its own — retry it if you want it to run again, or cancel it.",
        changeActionLabel: "Change…",
        changeAllLabel: "Change all…",
        singleChangeLabel: "Change…",
      };
    case "retired_task_gate":
      return {
        title: single
          ? `${subject} is blocked on a retired task check`
          : `${count} steps are blocked on a retired task check`,
        detail: single
          ? "The task check this step waited on was removed. Retry it to run under the current step model, or cancel it."
          : "The task check these steps waited on was removed. Retry them to run under the current step model, or cancel them.",
        whatHappened:
          "This step was held on a task gate that was removed in the upgrade. Retry it to re-run it now, or cancel it.",
        changeActionLabel: "Change…",
        changeAllLabel: "Change all…",
        singleChangeLabel: "Change…",
      };
    case "retired_watch_event":
      return {
        title: single
          ? `${subject} is waiting on an event that no longer exists`
          : `${count} steps are waiting on an event that no longer exists`,
        detail: single
          ? "Pick a new event for this step to wait on, then retry it."
          : "Pick a new event for these steps to wait on, then retry them.",
        whatHappened:
          "This step was waiting for a retired task event that no longer fires. Choose what it should wait for now, then retry it.",
        changeActionLabel: "Choose what to wait for…",
        changeAllLabel: "Change all…",
        singleChangeLabel: "Choose what to wait for…",
      };
    case "retired_watch_field":
      return {
        title: single
          ? `${subject} uses a filter field that no longer exists`
          : `${count} steps use a filter field that no longer exists`,
        detail: single
          ? "Update the filter to use the new field and value, then retry it."
          : "Update the filter to use the new field and value, then retry them.",
        whatHappened:
          "This step's filter references a retired task field. Update the filter with the replacement field and value, then retry it.",
        changeActionLabel: "Change the filter…",
        changeAllLabel: "Change all…",
        singleChangeLabel: "Change the filter…",
      };
    default:
      return {
        title: single ? `${subject} needs a decision` : `${count} steps need a decision`,
        detail: single
          ? "Review what happened, then retry it or cancel it."
          : "Review what happened, then retry them or cancel them.",
        whatHappened: "This step needs your decision before the run can continue past it.",
        changeActionLabel: "Change…",
        changeAllLabel: "Change all…",
        singleChangeLabel: "Change…",
      };
  }
}

export interface BulkResultRow {
  key: string;
  nodeId: string;
  itemIndex: number;
  label: string;
  outcome: "failed" | "skipped" | "succeeded";
  code: string;
  detail: string;
}

export interface BulkQuarantineFailedTarget {
  nodeId: string;
  itemIndex: number;
  label: string;
}

export interface BulkQuarantineReport {
  action: BulkQuarantineAction;
  reason: string;
  succeeded: number;
  skipped: number;
  failed: number;
  rows: BulkResultRow[];
  /** Exact failed `(nodeId, itemIndex)` targets so repeating only touches remaining failed items. */
  failedTargets: BulkQuarantineFailedTarget[];
  /** Submitted watch overrides for `amend`, enabling repeat without a second dialog. */
  submittedEvents?: LoopWatchEventOverride[];
  /** Submitted operator note, forwarded when repeating failed nodes. */
  submittedNote?: string;
}

function bulkRowDetail(
  outcome: string,
  code: string | undefined,
  message: string | undefined
): string {
  switch (code) {
    case "node_amend_required":
      return "Still uses a retired event or filter — change it first.";
    case "node_not_quarantined":
      return "Already left the decision queue.";
    case "node_busy":
      return "Busy when the request ran — try again.";
    default:
      if (message && message.trim() !== "") return message.trim();
      if (outcome === "requeued") return "Queued to run again.";
      if (outcome === "canceled") return "Canceled.";
      if (outcome === "amended") return "Updated and ready to retry.";
      if (outcome === "skipped") return "Skipped.";
      return "Didn't go through.";
  }
}

/** Builds a bulk-shaped response from targeted single-node recovery attempts. */
export function buildTargetedQuarantineResponse(
  action: BulkQuarantineAction,
  reason: string,
  results: readonly LoopBulkNodeResultItem[]
): LoopBulkNodeResponse {
  let succeeded = 0;
  let skipped = 0;
  let failed = 0;
  for (const item of results) {
    if (item.outcome === "failed") failed += 1;
    else if (item.outcome === "skipped") skipped += 1;
    else succeeded += 1;
  }
  return {
    action,
    reason,
    succeeded,
    skipped,
    failed,
    results: [...results],
  };
}

/** Projects a bulk response into sorted result rows: failed first, then skipped, then done. */
export function projectBulkQuarantineReport(
  response: LoopBulkNodeResponse,
  action: BulkQuarantineAction,
  reason: string,
  nodes: readonly LoopNodeLifecycle[],
  submittedEvents?: LoopWatchEventOverride[],
  submittedNote?: string
): BulkQuarantineReport {
  const labelsById = new Map(nodes.map(node => [node.nodeId, node.label]));
  const failed: BulkResultRow[] = [];
  const skipped: BulkResultRow[] = [];
  const succeeded: BulkResultRow[] = [];

  response.results.forEach((item, index) => {
    const label = labelsById.get(item.node_id) ?? humanizeLoopNodeId(item.node_id);
    const itemIndex = item.item_index ?? 0;
    const kind: BulkResultRow["outcome"] =
      item.outcome === "failed" ? "failed" : item.outcome === "skipped" ? "skipped" : "succeeded";
    const row: BulkResultRow = {
      key: `${item.node_id}:${item.item_index ?? index}`,
      nodeId: item.node_id,
      itemIndex,
      label,
      outcome: kind,
      code: item.code ?? "",
      detail: bulkRowDetail(item.outcome, item.code, item.message),
    };
    if (kind === "failed") failed.push(row);
    else if (kind === "skipped") skipped.push(row);
    else succeeded.push(row);
  });

  return {
    action,
    reason: response.reason || reason,
    succeeded: response.succeeded,
    skipped: response.skipped,
    failed: response.failed,
    rows: [...failed, ...skipped, ...succeeded],
    failedTargets: failed.map(({ nodeId, itemIndex, label }) => ({ nodeId, itemIndex, label })),
    submittedEvents,
    submittedNote,
  };
}
