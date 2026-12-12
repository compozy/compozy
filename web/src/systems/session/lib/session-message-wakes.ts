import {
  sessionMessageMetadata,
  sessionMonitorWakeMeta,
  sessionReplyMeta,
} from "./session-message-payload";
import { isRecord, stringField } from "./timeline-message-parts";

export interface SessionChildWake {
  sessionId: string;
  workspaceId: string;
  agentName: string | null;
  outcome: string;
}

function childOutcome(kind: string, reason: string | undefined): string | null {
  if (kind === "session_ended_early") return "Stopped early";
  // Explicit notify_creator wakes predate the kind discriminator.
  if (kind !== "" && kind !== "session_child" && kind !== "session_child_settled") return null;
  switch (reason) {
    case "needs_attention":
      return "Needs attention";
    case "stopped":
      return "Stopped";
    case "failed":
      return "Failed";
    case "completed":
      return "Completed";
    default:
      return null;
  }
}

/** One visibility decision for thread routing, empty state and consecutive sender grouping. */
export function sessionMessageWake(metadata: unknown) {
  const synthetic = sessionMessageMetadata(metadata)?.synthetic;
  if (!isRecord(synthetic)) return null;
  const reply = sessionReplyMeta(metadata);
  if (reply) return { kind: "reply", reply } as const;
  const monitor = sessionMonitorWakeMeta(metadata);
  if (monitor) return { kind: "monitor", monitor } as const;

  const kind = stringField(synthetic, "kind")?.trim() ?? "";
  const reason = stringField(synthetic, "reason")?.trim();
  if (kind === "subagent_wake" && reason === "subagent_settled") {
    return { kind: "subagent" } as const;
  }
  const sessionId = stringField(synthetic, "child_session_id")?.trim();
  const outcome = childOutcome(kind, reason);
  if (!sessionId || !outcome) return null;
  const child: SessionChildWake = {
    sessionId,
    workspaceId: stringField(synthetic, "child_workspace_id")?.trim() ?? "",
    agentName: stringField(synthetic, "child_agent_name")?.trim() || null,
    outcome,
  };
  return { kind: "child", child } as const;
}
