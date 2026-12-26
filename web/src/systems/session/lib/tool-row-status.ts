import type { ToolCallStatus } from "@compozy/ui";

export function resolveRowStatus({
  outcome,
  interrupted,
  turnFailed,
  derivedStatus,
  hasMessagingState,
}: {
  outcome: string | undefined;
  interrupted: boolean;
  turnFailed: boolean;
  derivedStatus: ToolCallStatus;
  hasMessagingState: boolean;
}): ToolCallStatus {
  if (outcome === "declined" || outcome === "timed_out") return outcome;
  if (outcome === "canceled" || interrupted) return "stopped";
  if (outcome === "failed") return turnFailed ? "failed" : "absorbed";
  if (outcome === "completed" || outcome === "success") {
    return derivedStatus === "empty" && !hasMessagingState ? "empty" : "success";
  }
  if (derivedStatus === "failed" && !turnFailed) return "absorbed";
  if (derivedStatus === "empty" && hasMessagingState) return "success";
  return derivedStatus;
}
