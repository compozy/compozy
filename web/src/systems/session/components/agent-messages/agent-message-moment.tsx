import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";

import { SessionMessageTime } from "@/systems/session/components/session-messages/session-message-frame";

export interface AgentMessageMomentProps {
  writer: "operator" | "agent";
  /** This session's resolved agent label, shown when `writer === "agent"`. */
  agentLabel: string;
  text: string;
  timestampMs: number | null;
}

/**
 * Sticky single-line marker of a main-conversation moment inside the messages drawer:
 * "You" or this session's agent name, one plain line of text, and its time.
 */
export function AgentMessageMoment({
  writer,
  agentLabel,
  text,
  timestampMs,
}: AgentMessageMomentProps) {
  const locale = useLocale();
  const label =
    writer === "operator" ? m.transcript_messages_agent_you({}, { locale }) : agentLabel;

  return (
    <div
      data-testid="agent-message-moment"
      data-writer={writer}
      className="sticky top-0 z-10 flex items-baseline gap-2 border-b border-line bg-canvas px-5 py-2 text-transcript-meta text-muted-foreground"
    >
      <span className="shrink-0 font-medium text-fg-2" dir="auto">
        {label}
      </span>
      {text ? (
        <span className="min-w-0 flex-1 truncate" dir="auto" title={text}>
          {text}
        </span>
      ) : null}
      <SessionMessageTime timestampMs={timestampMs} />
    </div>
  );
}
