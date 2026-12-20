import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  partitionQuarantinedNodes,
  projectBulkQuarantineReport,
  useAmendLoopNode,
  useBulkAmendLoopNodes,
  useBulkCancelLoopNodes,
  useBulkRequeueLoopNodes,
  type BulkQuarantineReport,
  type LoopNodeLifecycle,
  type LoopQuarantineDialogRequest,
  type LoopQuarantineGroupAction,
  type LoopWatchEventOverride,
  type QuarantineCauseGroup,
} from "@/systems/loops";

function errorText(failure: unknown, locale: Locale = getLocale()): string {
  return failure instanceof Error
    ? failure.message
    : m.shell_apps_the_request_did_not_go_through({}, { locale });
}

function successCountMessage(verb: string, count: number, locale: Locale = getLocale()): string {
  return `${verb} ${count} ${count === 1 ? m.shell_apps_step({}, { locale }) : m.shell_apps_steps_2({}, { locale })}`;
}

function findGroupByReason(
  groups: readonly QuarantineCauseGroup[],
  reason: string | null
): QuarantineCauseGroup | null {
  if (reason === null) return null;
  return groups.find(group => group.reason === reason) ?? null;
}

function buildFallbackRetryGroup(
  prevReport: BulkQuarantineReport,
  nodeLifecycles: readonly LoopNodeLifecycle[]
): QuarantineCauseGroup {
  return {
    reason: prevReport.reason,
    isUpgradeReason: true,
    isWatchReason: true,
    nodes: nodeLifecycles.filter(
      node => node.quarantined && node.quarantineEntry?.reason === prevReport.reason
    ),
    changedCount: prevReport.succeeded,
    leftCount: prevReport.failed,
    singleNode: null,
  };
}

function anyTrue(flags: readonly boolean[]): boolean {
  return flags.some(Boolean);
}

interface RecoveryHandlersContext {
  workspaceId: string;
  runId: string;
  nodeLifecycles: readonly LoopNodeLifecycle[];
  bulkRequeue: ReturnType<typeof useBulkRequeueLoopNodes>;
  bulkCancel: ReturnType<typeof useBulkCancelLoopNodes>;
  bulkAmend: ReturnType<typeof useBulkAmendLoopNodes>;
  singleAmend: ReturnType<typeof useAmendLoopNode>;
  setOpenCauseReason: (reason: string | null) => void;
  setReport: (report: BulkQuarantineReport | null) => void;
  setDialogError: (error: string | undefined) => void;
  closeDialog: () => void;
}

async function runBulkReasonMutation(
  ctx: RecoveryHandlersContext,
  action: "requeue" | "cancel",
  reason: string,
  note?: string
): Promise<void> {
  const trimmed = note?.trim() ?? "";
  const data = { reason, note: trimmed === "" ? undefined : trimmed };
  ctx.setDialogError(undefined);
  try {
    const response =
      action === "requeue"
        ? await ctx.bulkRequeue.mutateAsync({
            workspaceId: ctx.workspaceId,
            runId: ctx.runId,
            data,
          })
        : await ctx.bulkCancel.mutateAsync({
            workspaceId: ctx.workspaceId,
            runId: ctx.runId,
            data,
          });
    ctx.closeDialog();
    if (response.failed === 0 && response.skipped === 0) {
      ctx.setOpenCauseReason(null);
      if (response.succeeded > 0) {
        toast.success(
          successCountMessage(
            action === "requeue"
              ? m.shell_apps_retried({}, { locale: getLocale() })
              : m.shell_apps_canceled_2({}, { locale: getLocale() }),
            response.succeeded,
            getLocale()
          )
        );
      }
      return;
    }
    ctx.setReport(
      projectBulkQuarantineReport(
        response,
        action,
        reason,
        ctx.nodeLifecycles,
        undefined,
        data.note
      )
    );
  } catch (failure) {
    const message = errorText(failure, getLocale());
    toast.error(message);
    ctx.setDialogError(message);
  }
}

async function runBulkAmendMutation(
  ctx: RecoveryHandlersContext,
  reason: string,
  events: LoopWatchEventOverride[],
  note?: string
): Promise<void> {
  const trimmed = note?.trim() ?? "";
  ctx.setDialogError(undefined);
  try {
    const response = await ctx.bulkAmend.mutateAsync({
      workspaceId: ctx.workspaceId,
      runId: ctx.runId,
      data: { reason, events, note: trimmed === "" ? undefined : trimmed },
    });
    ctx.closeDialog();
    if (response.failed === 0 && response.skipped === 0) {
      toast.success(
        successCountMessage(
          m.shell_apps_updated({}, { locale: getLocale() }),
          response.succeeded,
          getLocale()
        )
      );
    }
    ctx.setReport(
      projectBulkQuarantineReport(
        response,
        "amend",
        reason,
        ctx.nodeLifecycles,
        events,
        trimmed === "" ? undefined : trimmed
      )
    );
  } catch (failure) {
    const message = errorText(failure, getLocale());
    toast.error(message);
    ctx.setDialogError(message);
  }
}

async function runSingleAmendMutation(
  ctx: RecoveryHandlersContext,
  node: LoopNodeLifecycle,
  events: LoopWatchEventOverride[],
  note?: string
): Promise<void> {
  const trimmed = note?.trim() ?? "";
  ctx.setDialogError(undefined);
  try {
    await ctx.singleAmend.mutateAsync({
      workspaceId: ctx.workspaceId,
      runId: ctx.runId,
      nodeId: node.nodeId,
      data: {
        events,
        item_index: node.itemIndex ?? undefined,
        reason: trimmed === "" ? undefined : trimmed,
      },
    });
    toast.success(
      m.shell_apps_updated_ready_to_retry({ label: node.label }, { locale: getLocale() })
    );
    ctx.closeDialog();
  } catch (failure) {
    const message = errorText(failure, getLocale());
    toast.error(message);
    ctx.setDialogError(message);
  }
}

function collectFailedNodeIds(prevReport: BulkQuarantineReport): string[] {
  const seen = new Set<string>();
  const nodeIds: string[] = [];
  for (const target of prevReport.failedTargets) {
    const trimmed = target.nodeId.trim();
    if (trimmed === "" || seen.has(trimmed)) continue;
    seen.add(trimmed);
    nodeIds.push(trimmed);
  }
  return nodeIds;
}

async function runRepeatFailedMutation(
  ctx: RecoveryHandlersContext,
  prevReport: BulkQuarantineReport
): Promise<void> {
  const nodeIds = collectFailedNodeIds(prevReport);
  if (nodeIds.length === 0) return;
  if (prevReport.action === "amend" && !prevReport.submittedEvents?.length) return;
  const note = prevReport.submittedNote?.trim() || undefined;
  try {
    const response =
      prevReport.action === "requeue"
        ? await ctx.bulkRequeue.mutateAsync({
            workspaceId: ctx.workspaceId,
            runId: ctx.runId,
            data: { reason: prevReport.reason, note, node_ids: nodeIds },
          })
        : prevReport.action === "cancel"
          ? await ctx.bulkCancel.mutateAsync({
              workspaceId: ctx.workspaceId,
              runId: ctx.runId,
              data: { reason: prevReport.reason, note, node_ids: nodeIds },
            })
          : await ctx.bulkAmend.mutateAsync({
              workspaceId: ctx.workspaceId,
              runId: ctx.runId,
              data: {
                reason: prevReport.reason,
                events: prevReport.submittedEvents ?? [],
                note,
                node_ids: nodeIds,
              },
            });
    if (prevReport.action !== "amend" && response.failed === 0 && response.skipped === 0) {
      if (response.succeeded > 0) {
        toast.success(
          successCountMessage(
            prevReport.action === "requeue"
              ? m.shell_apps_retried({}, { locale: getLocale() })
              : m.shell_apps_canceled_2({}, { locale: getLocale() }),
            response.succeeded,
            getLocale()
          )
        );
      }
      ctx.setReport(null);
      ctx.setOpenCauseReason(null);
      return;
    }
    if (
      prevReport.action === "amend" &&
      response.failed === 0 &&
      response.skipped === 0 &&
      response.succeeded > 0
    ) {
      toast.success(
        successCountMessage(
          m.shell_apps_updated({}, { locale: getLocale() }),
          response.succeeded,
          getLocale()
        )
      );
    }
    ctx.setReport(
      projectBulkQuarantineReport(
        response,
        prevReport.action,
        prevReport.reason,
        ctx.nodeLifecycles,
        prevReport.submittedEvents,
        note
      )
    );
  } catch (failure) {
    toast.error(errorText(failure, getLocale()));
  }
}

/**
 * Coordinates S8 grouped quarantine review, bulk retry/cancel/amend dialogs,
 * single-step watch amendments, and per-step bulk results with targeted retry of
 * only the remaining failed items.
 */
export function useLoopQuarantineRecovery(
  workspaceId: string,
  runId: string,
  nodeLifecycles: readonly LoopNodeLifecycle[]
) {
  const [openCauseReason, setOpenCauseReason] = useState<string | null>(null);
  const [dialogRequest, setDialogRequest] = useState<LoopQuarantineDialogRequest | null>(null);
  const [dialogError, setDialogError] = useState<string | undefined>(undefined);
  const [report, setReport] = useState<BulkQuarantineReport | null>(null);

  const bulkRequeue = useBulkRequeueLoopNodes();
  const bulkCancel = useBulkCancelLoopNodes();
  const bulkAmend = useBulkAmendLoopNodes();
  const singleAmend = useAmendLoopNode();

  const isPending = anyTrue([
    bulkRequeue.isPending,
    bulkCancel.isPending,
    bulkAmend.isPending,
    singleAmend.isPending,
  ]);

  const { groups } = partitionQuarantinedNodes(nodeLifecycles);
  const activeGroup = findGroupByReason(groups, openCauseReason);
  const reportGroup = findGroupByReason(groups, report?.reason ?? null);

  const closeDialog = () => {
    setDialogRequest(null);
    setDialogError(undefined);
  };

  const ctx: RecoveryHandlersContext = {
    workspaceId,
    runId,
    nodeLifecycles,
    bulkRequeue,
    bulkCancel,
    bulkAmend,
    singleAmend,
    setOpenCauseReason,
    setReport,
    setDialogError,
    closeDialog,
  };

  return {
    activeGroup,
    openCauseReason,
    dialogRequest,
    dialogError,
    report,
    remainingUnchangedForReport: reportGroup?.leftCount ?? 0,
    isPending,
    openGroup: (reason: string) => setOpenCauseReason(reason),
    closeGroup: () => setOpenCauseReason(null),
    openGroupAction: ({ action, group }: LoopQuarantineGroupAction) => {
      setDialogError(undefined);
      setDialogRequest({ kind: "bulk", action, group });
    },
    openSingleWatchAmend: (node: LoopNodeLifecycle) => {
      setDialogError(undefined);
      setDialogRequest({ kind: "single-amend", node });
    },
    closeDialog,
    closeReport: () => setReport(null),
    confirmBulkReason: (action: "requeue" | "cancel", reason: string, note?: string) =>
      runBulkReasonMutation(ctx, action, reason, note),
    confirmBulkAmend: (reason: string, events: LoopWatchEventOverride[], note?: string) =>
      runBulkAmendMutation(ctx, reason, events, note),
    confirmSingleAmend: (
      node: LoopNodeLifecycle,
      events: LoopWatchEventOverride[],
      note?: string
    ) => runSingleAmendMutation(ctx, node, events, note),
    repeatFailed: (prevReport: BulkQuarantineReport) => runRepeatFailedMutation(ctx, prevReport),
    retryAfterAmend: (prevReport: BulkQuarantineReport) => {
      const liveGroup = findGroupByReason(groups, prevReport.reason);
      setReport(null);
      setDialogError(undefined);
      setDialogRequest({
        kind: "bulk",
        action: "requeue",
        group: liveGroup ?? buildFallbackRetryGroup(prevReport, nodeLifecycles),
      });
    },
  };
}
