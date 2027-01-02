// The state that one agent message shows next to its text. Each app writes the words.

import type { AgentMessageContent } from "./agent-message-content";
import type { AgentMessageItem } from "./agent-message-types";
import type { SessionReplyOutcome } from "./session-message-payload";

/** How a message got to its session, when that is not the usual way. */
export type AgentMessageDeliveryKind =
  | "interim"
  | "held"
  | "steered"
  | "interrupted"
  | "superseded";

/** How the turn behind a reply ended. */
export function agentMessageReplyOutcome(
  item: AgentMessageItem,
  content: AgentMessageContent
): SessionReplyOutcome {
  if (content.outcome !== null) return content.outcome;
  if (item.wait !== null && item.wait !== "open") return item.wait;
  return "completed";
}

/** The outcome that a message shows. A completed reply shows none. */
export function agentMessageShownOutcome(
  item: AgentMessageItem,
  content: AgentMessageContent
): SessionReplyOutcome | null {
  if (item.source === "reply") {
    const outcome = agentMessageReplyOutcome(item, content);
    return outcome === "completed" ? null : outcome;
  }
  if (item.source !== "sent" || item.send === "failed" || item.send === "sending") {
    return null;
  }
  if (item.wait === null || item.wait === "open" || item.wait === "completed") {
    return null;
  }
  return item.wait;
}

/** `held`: the other agent is paused. The caller knows that. */
export function agentMessageDeliveryKinds(
  item: AgentMessageItem,
  content: AgentMessageContent,
  held: boolean
): readonly AgentMessageDeliveryKind[] {
  const chips: AgentMessageDeliveryKind[] = [];
  if (item.interim) chips.push("interim");
  if (held) chips.push("held");
  if (content.mode === "steer" || content.delivery === "steered") chips.push("steered");
  if (content.mode === "interrupt" || content.delivery === "interrupted") chips.push("interrupted");
  if (content.delivery === "superseded") chips.push("superseded");
  return chips;
}
