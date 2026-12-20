import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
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
  singleLabel?: string,
  locale = getLocale()
): QuarantineReasonCopy {
  const single = count === 1;
  const subject = single
    ? (singleLabel ?? m.loops_this_step({}, { locale }))
    : m.loops_count_steps({ count }, { locale });
  switch (reason) {
    case "upgrade_unclassified":
      return {
        title: single
          ? m.loops_subject_wasnt_finished_during_the_upgrade({ subject }, { locale })
          : m.loops_count_steps_werent_finished_during_the_upgrade({ count }, { locale }),
        detail: single
          ? m.loops_it_stopped_mid_step_during_the_upgrade_so({}, { locale })
          : m.loops_they_stopped_mid_step_during_the_upgrade_so({}, { locale }),
        whatHappened: m.loops_this_step_was_still_running_when_the_upgrade({}, { locale }),
        changeActionLabel: m.loops_change({}, { locale }),
        changeAllLabel: m.loops_change_all({}, { locale }),
        singleChangeLabel: m.loops_change({}, { locale }),
      };
    case "retired_task_gate":
      return {
        title: single
          ? m.loops_subject_is_blocked_on_a_retired_task_check({ subject }, { locale })
          : m.loops_count_steps_are_blocked_on_a_retired_task({ count }, { locale }),
        detail: single
          ? m.loops_the_task_check_this_step_waited_on_was({}, { locale })
          : m.loops_the_task_check_these_steps_waited_on_was({}, { locale }),
        whatHappened: m.loops_this_step_was_held_on_a_task_gate({}, { locale }),
        changeActionLabel: m.loops_change({}, { locale }),
        changeAllLabel: m.loops_change_all({}, { locale }),
        singleChangeLabel: m.loops_change({}, { locale }),
      };
    case "retired_watch_event":
      return {
        title: single
          ? m.loops_subject_is_waiting_on_an_event_that_no({ subject }, { locale })
          : m.loops_count_steps_are_waiting_on_an_event_that({ count }, { locale }),
        detail: single
          ? m.loops_pick_a_new_event_for_this_step_to({}, { locale })
          : m.loops_pick_a_new_event_for_these_steps_to({}, { locale }),
        whatHappened: m.loops_this_step_was_waiting_for_a_retired_task({}, { locale }),
        changeActionLabel: m.loops_choose_what_to_wait_for({}, { locale }),
        changeAllLabel: m.loops_change_all({}, { locale }),
        singleChangeLabel: m.loops_choose_what_to_wait_for({}, { locale }),
      };
    case "retired_watch_field":
      return {
        title: single
          ? m.loops_subject_uses_a_filter_field_that_no_longer({ subject }, { locale })
          : m.loops_count_steps_use_a_filter_field_that_no({ count }, { locale }),
        detail: single
          ? m.loops_update_the_filter_to_use_the_new_field_2({}, { locale })
          : m.loops_update_the_filter_to_use_the_new_field({}, { locale }),
        whatHappened: m.loops_this_steps_filter_references_a_retired_task_field({}, { locale }),
        changeActionLabel: m.loops_change_the_filter({}, { locale }),
        changeAllLabel: m.loops_change_all({}, { locale }),
        singleChangeLabel: m.loops_change_the_filter({}, { locale }),
      };
    default:
      return {
        title: single
          ? m.loops_subject_needs_a_decision({ subject }, { locale })
          : m.loops_count_steps_need_a_decision({ count }, { locale }),
        detail: single
          ? m.loops_review_what_happened_then_retry_it_or_cancel({}, { locale })
          : m.loops_review_what_happened_then_retry_them_or_cancel({}, { locale }),
        whatHappened: m.loops_this_step_needs_your_decision_before_the_run({}, { locale }),
        changeActionLabel: m.loops_change({}, { locale }),
        changeAllLabel: m.loops_change_all({}, { locale }),
        singleChangeLabel: m.loops_change({}, { locale }),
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
  message: string | undefined,
  locale = getLocale()
): string {
  switch (code) {
    case "node_amend_required":
      return m.loops_still_uses_a_retired_event_or_filter_change({}, { locale });
    case "node_not_quarantined":
      return m.loops_already_left_the_decision_queue({}, { locale });
    case "node_busy":
      return m.loops_busy_when_the_request_ran_try_again({}, { locale });
    default:
      if (message && message.trim() !== "") return message.trim();
      if (outcome === "requeued") return m.loops_queued_to_run_again({}, { locale });
      if (outcome === "canceled") return m.loops_canceled_2({}, { locale });
      if (outcome === "amended") return m.loops_updated_and_ready_to_retry({}, { locale });
      if (outcome === "skipped") return m.loops_skipped_3({}, { locale });
      return m.loops_didnt_go_through({}, { locale });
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
  submittedNote?: string,
  locale = getLocale()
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
      detail: bulkRowDetail(item.outcome, item.code, item.message, locale),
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
