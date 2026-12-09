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

/**
 * Coordinates S8 grouped quarantine review, bulk retry/cancel/amend dialogs,
 * single-step watch amendments, and per-step bulk results with direct retry of failed items.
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

  const isPending =
    bulkRequeue.isPending || bulkCancel.isPending || bulkAmend.isPending || singleAmend.isPending;

  const { groups } = partitionQuarantinedNodes(nodeLifecycles);
  const activeGroup: QuarantineCauseGroup | null =
    openCauseReason === null
      ? null
      : (groups.find(group => group.reason === openCauseReason) ?? null);
  const reportGroup: QuarantineCauseGroup | null =
    report === null ? null : (groups.find(group => group.reason === report.reason) ?? null);

  const openGroup = (reason: string) => setOpenCauseReason(reason);
  const closeGroup = () => setOpenCauseReason(null);

  const openGroupAction = ({ action, group }: LoopQuarantineGroupAction) => {
    setDialogError(undefined);
    setDialogRequest({ kind: "bulk", action, group });
  };

  const openSingleWatchAmend = (node: LoopNodeLifecycle) => {
    setDialogError(undefined);
    setDialogRequest({ kind: "single-amend", node });
  };

  const closeDialog = () => {
    setDialogRequest(null);
    setDialogError(undefined);
  };

  const closeReport = () => setReport(null);

  const confirmBulkReason = async (action: "requeue" | "cancel", reason: string, note?: string) => {
    const trimmed = note?.trim() ?? "";
    setDialogError(undefined);
    try {
      const response =
        action === "requeue"
          ? await bulkRequeue.mutateAsync({
              workspaceId,
              runId,
              data: { reason, note: trimmed === "" ? undefined : trimmed },
            })
          : await bulkCancel.mutateAsync({
              workspaceId,
              runId,
              data: { reason, note: trimmed === "" ? undefined : trimmed },
            });
      closeDialog();
      if (response.failed === 0 && response.skipped === 0) {
        setOpenCauseReason(null);
        const verb = action === "requeue" ? "Retried" : "Canceled";
        toast.success(
          `${verb} ${response.succeeded} ${response.succeeded === 1 ? "step" : "steps"}`
        );
        return;
      }
      setReport(projectBulkQuarantineReport(response, action, reason, nodeLifecycles));
    } catch (failure) {
      const message = failure instanceof Error ? failure.message : "The request did not go through";
      toast.error(message);
      setDialogError(message);
    }
  };

  const confirmBulkAmend = async (
    reason: string,
    events: LoopWatchEventOverride[],
    note?: string
  ) => {
    const trimmed = note?.trim() ?? "";
    setDialogError(undefined);
    try {
      const response = await bulkAmend.mutateAsync({
        workspaceId,
        runId,
        data: { reason, events, note: trimmed === "" ? undefined : trimmed },
      });
      closeDialog();
      if (response.failed === 0 && response.skipped === 0) {
        toast.success(
          `Updated ${response.succeeded} ${response.succeeded === 1 ? "step" : "steps"}`
        );
      }
      setReport(projectBulkQuarantineReport(response, "amend", reason, nodeLifecycles, events));
    } catch (failure) {
      const message = failure instanceof Error ? failure.message : "The request did not go through";
      toast.error(message);
      setDialogError(message);
    }
  };

  const confirmSingleAmend = async (
    node: LoopNodeLifecycle,
    events: LoopWatchEventOverride[],
    note?: string
  ) => {
    const trimmed = note?.trim() ?? "";
    setDialogError(undefined);
    try {
      await singleAmend.mutateAsync({
        workspaceId,
        runId,
        nodeId: node.nodeId,
        data: {
          events,
          expected_revision: node.revision,
          reason: trimmed === "" ? undefined : trimmed,
        },
      });
      toast.success(`Updated ${node.label} — ready to retry`);
      closeDialog();
    } catch (failure) {
      const message = failure instanceof Error ? failure.message : "The request did not go through";
      toast.error(message);
      setDialogError(message);
    }
  };

  const repeatFailed = async (prevReport: BulkQuarantineReport) => {
    try {
      if (prevReport.action === "requeue") {
        const response = await bulkRequeue.mutateAsync({
          workspaceId,
          runId,
          data: { reason: prevReport.reason },
        });
        if (response.failed === 0 && response.skipped === 0) {
          toast.success(
            `Retried ${response.succeeded} ${response.succeeded === 1 ? "step" : "steps"}`
          );
          setReport(null);
          setOpenCauseReason(null);
          return;
        }
        setReport(
          projectBulkQuarantineReport(response, "requeue", prevReport.reason, nodeLifecycles)
        );
        return;
      }
      if (prevReport.action === "cancel") {
        const response = await bulkCancel.mutateAsync({
          workspaceId,
          runId,
          data: { reason: prevReport.reason },
        });
        if (response.failed === 0 && response.skipped === 0) {
          toast.success(
            `Canceled ${response.succeeded} ${response.succeeded === 1 ? "step" : "steps"}`
          );
          setReport(null);
          setOpenCauseReason(null);
          return;
        }
        setReport(
          projectBulkQuarantineReport(response, "cancel", prevReport.reason, nodeLifecycles)
        );
        return;
      }
      if (prevReport.action === "amend" && prevReport.submittedEvents?.length) {
        const response = await bulkAmend.mutateAsync({
          workspaceId,
          runId,
          data: { reason: prevReport.reason, events: prevReport.submittedEvents },
        });
        setReport(
          projectBulkQuarantineReport(
            response,
            "amend",
            prevReport.reason,
            nodeLifecycles,
            prevReport.submittedEvents
          )
        );
      }
    } catch (failure) {
      toast.error(failure instanceof Error ? failure.message : "The request did not go through");
    }
  };

  const retryAfterAmend = (prevReport: BulkQuarantineReport) => {
    const liveGroup = groups.find(group => group.reason === prevReport.reason);
    const group: QuarantineCauseGroup = liveGroup ?? {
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
    setReport(null);
    setDialogError(undefined);
    setDialogRequest({ kind: "bulk", action: "requeue", group });
  };

  return {
    activeGroup,
    openCauseReason,
    dialogRequest,
    dialogError,
    report,
    remainingUnchangedForReport: reportGroup?.leftCount ?? 0,
    isPending,
    openGroup,
    closeGroup,
    openGroupAction,
    openSingleWatchAmend,
    closeDialog,
    closeReport,
    confirmBulkReason,
    confirmBulkAmend,
    confirmSingleAmend,
    repeatFailed,
    retryAfterAmend,
  };
}
