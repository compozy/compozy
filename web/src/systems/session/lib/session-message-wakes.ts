import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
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

function childOutcome(kind: string, reason: string | undefined, locale: Locale): string | null {
  if (kind === "session_ended_early") return m.transcript_status_stopped_early({}, { locale });
  // Explicit notify_creator wakes predate the kind discriminator.
  if (kind !== "" && kind !== "session_child" && kind !== "session_child_settled") return null;
  switch (reason) {
    case "needs_attention":
      return m.transcript_status_needs_attention({}, { locale });
    case "stopped":
      return m.transcript_status_stopped({}, { locale });
    case "failed":
      return m.transcript_status_failed({}, { locale });
    case "completed":
      return m.transcript_status_completed({}, { locale });
    default:
      return null;
  }
}

/** One visibility decision for thread routing, empty state and consecutive sender grouping. */
export function sessionMessageWake(metadata: unknown, locale: Locale) {
  const synthetic = sessionMessageMetadata(metadata)?.synthetic;
  if (!isRecord(synthetic)) return null;
  const reply = sessionReplyMeta(metadata);
  if (reply) return { kind: "reply", reply } as const;
  const monitor = sessionMonitorWakeMeta(metadata);
  if (monitor) return { kind: "monitor", monitor } as const;

  const kind = stringField(synthetic, "kind")?.trim() ?? "";
  const reason = stringField(synthetic, "reason")?.trim();
  const approvalId = stringField(synthetic, "wake_event_id")?.trim();
  if (kind === "approval_result" && approvalId) {
    return { kind: "approval", approvalId } as const;
  }
  if (kind === "subagent_wake" && reason === "subagent_settled") {
    return { kind: "subagent" } as const;
  }
  // The daemon merges the results of several children into one wake, so no single child owns the row.
  if (kind === "session_child" && reason === "children_coalesced") {
    return { kind: "children" } as const;
  }
  const sessionId = stringField(synthetic, "child_session_id")?.trim();
  const outcome = childOutcome(kind, reason, locale);
  if (!sessionId || !outcome) return null;
  const child: SessionChildWake = {
    sessionId,
    workspaceId: stringField(synthetic, "child_workspace_id")?.trim() ?? "",
    agentName: stringField(synthetic, "child_agent_name")?.trim() || null,
    outcome,
  };
  return { kind: "child", child } as const;
}
