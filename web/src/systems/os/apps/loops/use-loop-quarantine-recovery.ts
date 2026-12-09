import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  buildTargetedQuarantineResponse,
  partitionQuarantinedNodes,
  projectBulkQuarantineReport,
  useAmendLoopNode,
  useBulkAmendLoopNodes,
  useBulkCancelLoopNodes,
  useBulkRequeueLoopNodes,
  useCancelLoopNode,
  useRequeueLoopNode,
  type BulkQuarantineFailedTarget,
  type BulkQuarantineReport,
  type LoopBulkNodeResponse,
  type LoopBulkNodeResultItem,
  type LoopNodeLifecycle,
  type LoopQuarantineDialogRequest,
  type LoopQuarantineGroupAction,
  type LoopWatchEventOverride,
  type QuarantineCauseGroup,
} from "@/systems/loops";

const SKIPPED_REPEAT_CODES = new Set(["node_not_quarantined", "node_amend_required"]);

function errorText(failure: unknown): string {
  return failure instanceof Error ? failure.message : "The request did not go through";
}

function errorCode(failure: unknown): string | undefined {
  if (typeof failure === "object" && failure !== null && "code" in failure) {
    const candidate = (failure as { code?: unknown }).code;
    return typeof candidate === "string" && candidate !== "" ? candidate : undefined;
  }
  return undefined;
}

function successCountMessage(verb: string, count: number): string {
  return `${verb} ${count} ${count === 1 ? "step" : "steps"}`;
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
  singleRequeue: ReturnType<typeof useRequeueLoopNode>;
  singleCancel: ReturnType<typeof useCancelLoopNode>;
  setOpenCauseReason: (reason: string | null) => void;
  setReport: (report: BulkQuarantineReport | null) => void;
  setDialogError: (error: string | undefined) => void;
  setIsRepeating: (repeating: boolean) => void;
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
      toast.success(
        successCountMessage(action === "requeue" ? "Retried" : "Canceled", response.succeeded)
      );
      return;
    }
    ctx.setReport(projectBulkQuarantineReport(response, action, reason, ctx.nodeLifecycles));
  } catch (failure) {
    const message = errorText(failure);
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
      toast.success(successCountMessage("Updated", response.succeeded));
    }
    ctx.setReport(
      projectBulkQuarantineReport(response, "amend", reason, ctx.nodeLifecycles, events)
    );
  } catch (failure) {
    const message = errorText(failure);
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
    toast.success(`Updated ${node.label} — ready to retry`);
    ctx.closeDialog();
  } catch (failure) {
    const message = errorText(failure);
    toast.error(message);
    ctx.setDialogError(message);
  }
}

async function executeSingleTargetAction(
  ctx: RecoveryHandlersContext,
  prevReport: BulkQuarantineReport,
  target: BulkQuarantineFailedTarget
): Promise<void> {
  if (prevReport.action === "requeue") {
    await ctx.singleRequeue.mutateAsync({
      workspaceId: ctx.workspaceId,
      runId: ctx.runId,
      nodeId: target.nodeId,
      data: { item_index: target.itemIndex },
    });
    return;
  }
  if (prevReport.action === "cancel") {
    await ctx.singleCancel.mutateAsync({
      workspaceId: ctx.workspaceId,
      runId: ctx.runId,
      nodeId: target.nodeId,
      data: { item_index: target.itemIndex },
    });
    return;
  }
  await ctx.singleAmend.mutateAsync({
    workspaceId: ctx.workspaceId,
    runId: ctx.runId,
    nodeId: target.nodeId,
    data: { events: prevReport.submittedEvents, item_index: target.itemIndex },
  });
}

async function runTargetedRepeatBatch(
  ctx: RecoveryHandlersContext,
  prevReport: BulkQuarantineReport
): Promise<LoopBulkNodeResponse> {
  const successOutcome =
    prevReport.action === "requeue"
      ? "requeued"
      : prevReport.action === "cancel"
        ? "canceled"
        : "amended";
  const results: LoopBulkNodeResultItem[] = [];
  for (const target of prevReport.failedTargets) {
    try {
      await executeSingleTargetAction(ctx, prevReport, target);
      results.push({
        node_id: target.nodeId,
        item_index: target.itemIndex,
        outcome: successOutcome,
      });
    } catch (failure) {
      const code = errorCode(failure);
      results.push({
        node_id: target.nodeId,
        item_index: target.itemIndex,
        outcome: code && SKIPPED_REPEAT_CODES.has(code) ? "skipped" : "failed",
        code,
        message: errorText(failure),
      });
    }
  }
  return buildTargetedQuarantineResponse(prevReport.action, prevReport.reason, results);
}

async function runRepeatFailedMutation(
  ctx: RecoveryHandlersContext,
  prevReport: BulkQuarantineReport
): Promise<void> {
  if (prevReport.failedTargets.length === 0) return;
  if (prevReport.action === "amend" && !prevReport.submittedEvents?.length) return;
  ctx.setIsRepeating(true);
  try {
    const response = await runTargetedRepeatBatch(ctx, prevReport);
    if (prevReport.action !== "amend" && response.failed === 0 && response.skipped === 0) {
      toast.success(
        successCountMessage(
          prevReport.action === "requeue" ? "Retried" : "Canceled",
          response.succeeded
        )
      );
      ctx.setReport(null);
      ctx.setOpenCauseReason(null);
      return;
    }
    if (prevReport.action === "amend" && response.failed === 0 && response.skipped === 0) {
      toast.success(successCountMessage("Updated", response.succeeded));
    }
    ctx.setReport(
      projectBulkQuarantineReport(
        response,
        prevReport.action,
        prevReport.reason,
        ctx.nodeLifecycles,
        prevReport.submittedEvents
      )
    );
  } catch (failure) {
    toast.error(errorText(failure));
  } finally {
    ctx.setIsRepeating(false);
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
  const [isRepeating, setIsRepeating] = useState(false);

  const bulkRequeue = useBulkRequeueLoopNodes();
  const bulkCancel = useBulkCancelLoopNodes();
  const bulkAmend = useBulkAmendLoopNodes();
  const singleAmend = useAmendLoopNode();
  const singleRequeue = useRequeueLoopNode();
  const singleCancel = useCancelLoopNode();

  const isPending = anyTrue([
    isRepeating,
    bulkRequeue.isPending,
    bulkCancel.isPending,
    bulkAmend.isPending,
    singleAmend.isPending,
    singleRequeue.isPending,
    singleCancel.isPending,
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
    singleRequeue,
    singleCancel,
    setOpenCauseReason,
    setReport,
    setDialogError,
    setIsRepeating,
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
