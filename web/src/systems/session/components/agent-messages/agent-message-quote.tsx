import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";

import { getDeletedSessionLabel } from "@/systems/session/components/session-messages/session-message-party";
import { useSessionLabel } from "@/systems/session/components/session-messages/use-session-label";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import type { AgentMessagePeer } from "@/systems/session/lib/agent-message-types";

import type { AgentMessageQuoteSpec } from "./agent-message-rows";

export interface AgentMessageQuoteProps {
  quote: AgentMessageQuoteSpec;
  /** Plain-text preview of the quoted message. */
  preview: string;
  /** This session's resolved agent label, used when the quoted item was written by this session. */
  selfLabel: string;
  onTarget: (target: Omit<MessagesDrawerTarget, "seq">) => void;
}

function AgentMessageQuoteView({
  kind,
  itemKey,
  writerName,
  preview,
  onTarget,
}: {
  kind: AgentMessageQuoteSpec["kind"];
  itemKey: string;
  writerName: string;
  preview: string;
  onTarget: (target: Omit<MessagesDrawerTarget, "seq">) => void;
}) {
  const locale = useLocale();

  if (kind === "question") {
    return (
      <blockquote data-testid="agent-message-question" data-find-skip="" className="mb-1.5 min-w-0">
        <button
          type="button"
          aria-label={m.transcript_messages_agent_go_to_question({ name: writerName }, { locale })}
          onClick={() => onTarget({ itemKey, ring: true })}
          className="flex w-full min-w-0 flex-col rounded-r-md rounded-l-xs border-l-2 border-line-strong bg-canvas/60 px-2.5 py-1.5 text-left text-transcript-meta outline-none transition-colors hover:bg-canvas focus-visible:shadow-focus-ring"
        >
          <span className="truncate font-medium text-fg-2" dir="auto">
            {writerName}
          </span>
          {preview ? (
            <span className="line-clamp-2 text-muted-foreground" dir="auto">
              {preview}
            </span>
          ) : null}
        </button>
      </blockquote>
    );
  }

  return (
    <div
      role="note"
      data-testid="agent-message-context"
      data-find-skip=""
      className="mb-1.5 min-w-0"
    >
      <button
        type="button"
        aria-label={m.transcript_messages_agent_go_to_context({ name: writerName }, { locale })}
        onClick={() => onTarget({ itemKey, ring: true })}
        className="flex w-full min-w-0 items-baseline gap-1.5 border-l-2 border-line-strong pl-2 text-left text-transcript-meta outline-none transition-colors hover:text-fg focus-visible:shadow-focus-ring"
      >
        <span className="shrink-0 font-medium text-fg-2" dir="auto">
          {writerName}
        </span>
        {preview ? (
          <span className="min-w-0 truncate text-muted-foreground" dir="auto">
            {preview}
          </span>
        ) : null}
      </button>
    </div>
  );
}

function PeerAgentMessageQuote({
  kind,
  itemKey,
  peer,
  preview,
  onTarget,
}: {
  kind: AgentMessageQuoteSpec["kind"];
  itemKey: string;
  peer: AgentMessagePeer;
  preview: string;
  onTarget: (target: Omit<MessagesDrawerTarget, "seq">) => void;
}) {
  const locale = useLocale();
  const renderContext = useSessionRuntimeRenderContext();
  const party = useSessionLabel({
    sessionId: peer.sessionId,
    workspaceId: peer.workspaceId,
    currentWorkspaceId: renderContext?.workspaceId ?? "",
    agentName: peer.agentName,
    titleAtSend: peer.titleAtSend,
    address: peer,
  });
  const writerName = party.pending
    ? (peer.titleAtSend ?? peer.agentName ?? peer.sessionId)
    : (party.title ?? getDeletedSessionLabel({}, { locale }));

  return (
    <AgentMessageQuoteView
      kind={kind}
      itemKey={itemKey}
      writerName={writerName}
      preview={preview}
      onTarget={onTarget}
    />
  );
}

/**
 * Links a drawer message to the recorded question it answers (`blockquote`, tinted box) or to the
 * inferred message it likely responds to (`note`, plain line). Pressing either rings the target.
 */
export function AgentMessageQuote({ quote, preview, selfLabel, onTarget }: AgentMessageQuoteProps) {
  const peer = quote.item.direction === "in" ? quote.item.peers[0] : undefined;
  if (peer) {
    return (
      <PeerAgentMessageQuote
        kind={quote.kind}
        itemKey={quote.item.key}
        peer={peer}
        preview={preview}
        onTarget={onTarget}
      />
    );
  }
  return (
    <AgentMessageQuoteView
      kind={quote.kind}
      itemKey={quote.item.key}
      writerName={selfLabel}
      preview={preview}
      onTarget={onTarget}
    />
  );
}
