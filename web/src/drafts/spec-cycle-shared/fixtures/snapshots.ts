import type { SpecCycleSnapshot, SpecSlice } from "../model";

export {
  AUTHORING_SPEC,
  BLOCKED_SPEC,
  CONFLICT_SPEC,
  PLAN_WAITING_SPEC,
  RUNNING_SPEC,
  SEND_BACK_SPEC,
} from "./snapshots-core";
export {
  DELIVERING_BOTS_SPEC,
  DELIVERING_CHECKS_SPEC,
  DELIVERING_QA_SPEC,
  LOCAL_VERIFIED_SPEC,
  READY_TO_MERGE_SPEC,
  REVIEW_VERIFIED_SPEC,
} from "./snapshots-delivery";
export {
  CI_RED_SPEC,
  DELIVERED_SPEC,
  FAILED_SPEC,
  REVIEW_OPEN_SPEC,
  VOLUME_24_SPEC,
} from "./snapshots-late";

export interface SpecRunCounts {
  slicesTotal: number;
  slicesIntegrated: number;
  slicesRunning: number;
  slicesBlocked: number;
  liveSessions: number;
  sessionsNeedYou: number;
  openAttention: number;
  totalSendBacks: number;
  totalTokens: number;
  totalCostUsd: number;
}

/** Single selector driving rail counts, window head toggle badge, header metrics, and tab counts. */
export function selectSpecCounts(snapshot: SpecCycleSnapshot): SpecRunCounts {
  const slicesIntegrated = snapshot.slices.filter(s => s.state === "integrated").length;
  const slicesRunning = snapshot.slices.filter(
    s => s.state === "running" || s.state === "integrating"
  ).length;
  const slicesBlocked = snapshot.slices.filter(
    s => s.state === "blocked" || s.state === "conflict" || s.state === "failed"
  ).length;
  const liveSessions = snapshot.children.filter(
    c => c.state === "running" || c.state === "waiting" || c.state === "needs_you"
  ).length;
  const sessionsNeedYou = snapshot.children.filter(c => c.state === "needs_you").length;
  const openAttention = snapshot.attention.filter(item => item.status !== "answered").length;
  const totalSendBacks = snapshot.sendBacks.reduce((sum, sb) => sum + sb.count, 0);
  const totalTokens =
    snapshot.usage.implementersTokens +
    snapshot.usage.reviewersTokens +
    snapshot.usage.conductorTokens;
  const totalCostUsd =
    snapshot.usage.implementersCostUsd +
    snapshot.usage.reviewersCostUsd +
    snapshot.usage.conductorCostUsd;

  return {
    slicesTotal: snapshot.slices.length,
    slicesIntegrated,
    slicesRunning,
    slicesBlocked,
    liveSessions,
    sessionsNeedYou,
    openAttention,
    totalSendBacks,
    totalTokens,
    totalCostUsd,
  };
}

export function sliceStateToCriticalStatus(
  state: SpecSlice["state"]
): "done" | "running" | "waiting" | "attention" | "failed" | "queued" {
  switch (state) {
    case "integrated":
      return "done";
    case "running":
    case "integrating":
      return "running";
    case "blocked":
    case "conflict":
      return "attention";
    case "failed":
      return "failed";
    case "waiting":
      return "waiting";
    case "proposed":
    case "queued":
      return "queued";
  }
}
