import { use } from "react";

import type { SteerProvenance } from "@/systems/session";

import { AgentMessageMark } from "@/systems/session/components/agent-messages/agent-message-mark";
import { TimelineMessageIdContext, resolveAgentMessageRow } from "./session-agent-message-parts";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import { SessionAutomatedCard } from "@/systems/session/components/session-messages/session-automated-card";
import { SessionMessageCard } from "@/systems/session/components/session-messages/session-message-card";
import { SessionMessageReplyTo } from "@/systems/session/components/session-messages/session-message-reply-to";
import type { SessionMessageOrigin } from "@/systems/session/lib/session-message-payload";
import { useSessionSender } from "./hooks/use-session-agent-message";
import { SessionUserSteerMeta } from "./session-user-steer-meta";
import { UserMessageBubble } from "./user-message-bubble";

/**
 * Guidance the daemon recorded but never dispatched as a normal message — a
 * steer still waiting on the current tool, or one superseded before delivery —
 * uses the marker's own `authored_text` and sender. Exactly one per identity;
 * it disappears the moment the real user message is loaded.
 */
export function SessionSteerReceipt({ provenance }: { provenance: SteerProvenance }) {
  const { sender } = provenance;
  if (sender && "source" in sender) {
    return (
      <SessionAutomatedCard
        source={sender.source}
        receipt={
          provenance.kind === "superseded"
            ? "Superseded"
            : provenance.kind === "interrupt_fallback"
              ? "Interrupted"
              : "Pending"
        }
      >
        <span className="whitespace-pre-wrap">{provenance.authoredText}</span>
      </SessionAutomatedCard>
    );
  }
  if (sender) {
    return <SessionPeerReceipt provenance={provenance} origin={sender} />;
  }
  const superseded = provenance.kind === "superseded";
  return (
    <div
      className="flex w-full min-w-0 justify-end"
      data-message-id-receipt={provenance.messageId}
      data-steer={provenance.kind}
      data-testid="user-message-receipt"
    >
      <div className="flex max-w-[80%] min-w-0 flex-col items-end gap-transcript-meta-gap">
        <UserMessageBubble subdued={superseded}>
          <span className="whitespace-pre-wrap">{provenance.authoredText}</span>
        </UserMessageBubble>
        <SessionUserSteerMeta kind={provenance.kind} />
      </div>
    </div>
  );
}

function SessionPeerReceipt({
  provenance,
  origin,
}: {
  provenance: SteerProvenance;
  origin: SessionMessageOrigin;
}) {
  const messageId = use(TimelineMessageIdContext);
  const drawer = use(AgentMessagesDrawerContext);
  const agentMessages = use(AgentMessageIndexContext);
  const rowMark =
    resolveAgentMessageRow(drawer, agentMessages, messageId, provenance.messageId) ??
    resolveAgentMessageRow(drawer, agentMessages, messageId, `steer:${provenance.messageId}`);
  if (rowMark?.kind === "mark") return <AgentMessageMark mark={rowMark.mark} />;
  if (rowMark?.kind === "hidden") return null;
  return <SessionPeerReceiptCard provenance={provenance} origin={origin} />;
}

function SessionPeerReceiptCard({
  provenance,
  origin,
}: {
  provenance: SteerProvenance;
  origin: SessionMessageOrigin;
}) {
  const { sender, onOpen } = useSessionSender(origin);
  return (
    <SessionMessageCard
      sender={sender}
      onOpenSender={onOpen}
      timestampMs={null}
      delivery={
        provenance.kind === "superseded"
          ? "superseded"
          : provenance.kind === "interrupt_fallback"
            ? "interrupted"
            : "pending"
      }
      replyRequested={origin.notifyOnComplete}
      replyTo={
        origin.inReplyTo ? (
          <SessionMessageReplyTo
            replyDirection="incoming"
            inReplyTo={origin.inReplyTo}
            peer={origin}
          />
        ) : undefined
      }
    >
      <span className="whitespace-pre-wrap">{provenance.authoredText}</span>
    </SessionMessageCard>
  );
}
