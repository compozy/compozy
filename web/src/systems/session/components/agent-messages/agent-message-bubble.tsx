import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Scissors } from "@compozy/ui/icons";
import { useReducedMotionConfig } from "motion/react";

import { Avatar, AvatarFallback, Button, KindIcon, cn } from "@compozy/ui";

import { MessageClampToggle } from "@/components/assistant-ui/message-clamp-toggle";
import {
  MESSAGE_CLAMPED_CLASS,
  useMessageClamp,
} from "@/components/assistant-ui/use-message-clamp";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { AgentIdentityMark, AgentMark, type AgentIdentity } from "@/systems/agent";
import { SessionAttachmentGallery } from "@/systems/session/components/session-attachment-gallery";
import {
  SessionMessagePartyLabel,
  SessionMessageTime,
} from "@/systems/session/components/session-messages/session-message-frame";
import {
  canOpenSessionParty,
  getDeletedSessionLabel,
  sessionPartyFace,
  sessionPartyNoReply,
  type SessionMessageOpen,
  type SessionMessageParty,
} from "@/systems/session/components/session-messages/session-message-party";
import { DisclosureOwner } from "@/systems/session/contexts/disclosure-owner";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import type { AgentMessageContent } from "@/systems/session/lib/agent-message-content";
import type {
  AgentMessageItem,
  AgentMessagePeer,
  AgentMessageVerb,
} from "@/systems/session/lib/agent-message-types";
import { userMessageAttachmentItems } from "@/systems/session/lib/session-attachment-items";

import { AgentMessageQuote } from "./agent-message-quote";
import type { AgentMessageQuoteSpec } from "./agent-message-rows";
import { AgentMessageBodyContent, AgentMessageStatusChips } from "./agent-message-status";
import { useAgentMessagePeer, type AgentMessagePeerView } from "./hooks/use-agent-message-peer";

const EMPTY_PEER: AgentMessagePeer = {
  sessionId: "",
  workspaceId: "",
  agentName: null,
  titleAtSend: null,
};

const INLINE_PARTY_CLASS =
  "inline-flex min-w-0 max-w-full flex-[0_2_auto] items-baseline [&_[data-slot=session-message-party]]:inline-flex [&_[data-slot=session-message-party]]:min-w-0 [&_[data-slot=session-message-party]]:max-w-full [&_[data-slot=session-message-party]]:flex-1 [&_[data-slot=session-message-party]]:items-baseline [&_[data-slot=session-message-party]]:gap-1 [&_[data-slot=session-message-party]>span:first-child]:hidden [&_[data-testid=session-message-party-link]]:shrink";

const WRITER_PARTY_CLASS = `${INLINE_PARTY_CLASS} [&_[data-testid=session-message-party-link]]:text-current [&_[data-slot=session-message-party]>span[title]]:text-current`;

export interface AgentMessageSelfInfo {
  identity: AgentIdentity;
  label: string;
  writerInk: string;
}

export interface AgentMessageBubbleProps {
  item: AgentMessageItem;
  content: AgentMessageContent;
  self: AgentMessageSelfInfo;
  quote: AgentMessageQuoteSpec | null;
  quotePreview: string;
  /** Continuation of the previous bubble in the same section within 4 minutes. */
  continues: boolean;
  /** Active ring target (face click, quote press, find jump, "See the talk"). */
  rung: boolean;
  onTarget: (target: MessagesDrawerTarget) => void;
  onOpen?: SessionMessageOpen;
}

function verbCopy(verb: AgentMessageVerb, locale: Locale): string {
  switch (verb) {
    case "asks":
      return m.transcript_messages_agent_asks({}, { locale });
    case "answers":
      return m.transcript_messages_agent_answers({}, { locale });
    case "tells":
      return m.transcript_messages_agent_tells({}, { locale });
  }
}

function peerKey(peer: AgentMessagePeer): string {
  return `${peer.computerId ?? peer.computerName ?? ""}:${peer.sessionId}`;
}

function peerReadableName(
  party: SessionMessageParty,
  peer: AgentMessagePeer,
  locale: Locale
): string {
  if (party.pending) return peer.titleAtSend ?? peer.agentName ?? peer.sessionId;
  return party.title ?? getDeletedSessionLabel({}, { locale });
}

function AgentMessageFace({
  direction,
  self,
  primaryPeer,
}: {
  direction: "in" | "out";
  self: AgentMessageSelfInfo;
  primaryPeer: AgentMessagePeerView | null;
}) {
  if (direction === "out") {
    return (
      <AgentMark
        aria-hidden="true"
        appearance={self.identity.appearance}
        label={self.label}
        quietIdle
        size={28}
        state="unknown"
      />
    );
  }
  const party = primaryPeer?.party;
  if (party?.alwaysOn) {
    return (
      <AgentMark
        aria-hidden="true"
        appearance={party.alwaysOn.appearance}
        label={party.alwaysOn.label}
        quietIdle
        size={28}
        state="unknown"
      />
    );
  }
  const face = party ? sessionPartyFace(party) : { agent: null, provider: null };
  if (face.agent) {
    return (
      <AgentIdentityMark
        aria-hidden="true"
        agentScope={face.agentScope}
        name={face.agent}
        quietIdle
        size={28}
      />
    );
  }
  return (
    <Avatar className="size-7 after:border-line-strong">
      <AvatarFallback className="bg-surface-2">
        <KindIcon kind={face.provider ?? undefined} size="xs" tone="muted" />
      </AvatarFallback>
    </Avatar>
  );
}

function AgentMessageExtraPeer({
  peer,
  onOpen,
}: {
  peer: AgentMessagePeer;
  onOpen?: SessionMessageOpen;
}) {
  const { party } = useAgentMessagePeer(peer);
  return (
    <span className="inline-flex min-w-0 max-w-full items-baseline">
      <span aria-hidden="true" className="-ms-1 me-1 text-subtle">
        ,
      </span>
      <span className={INLINE_PARTY_CLASS}>
        <SessionMessagePartyLabel verb="" party={party} onOpen={onOpen} />
      </span>
    </span>
  );
}

function AgentMessageHeader({
  item,
  self,
  primaryPeer,
  extraPeers,
  onOpen,
}: {
  item: AgentMessageItem;
  self: AgentMessageSelfInfo;
  primaryPeer: AgentMessagePeerView | null;
  extraPeers: readonly AgentMessagePeer[];
  onOpen?: SessionMessageOpen;
}) {
  const locale = useLocale();
  const verb = verbCopy(item.verb, locale);
  const outgoing = item.direction === "out";

  return (
    <div
      data-testid="agent-message-header"
      className={cn(
        "mb-1 flex min-h-6 max-w-full flex-nowrap items-baseline gap-x-1 text-transcript-meta text-subtle",
        outgoing ? "justify-end" : "justify-start"
      )}
    >
      {outgoing ? (
        <>
          <span
            className="min-w-0 shrink truncate font-medium"
            style={{ color: self.writerInk }}
            dir="auto"
          >
            {self.label}
          </span>
          {primaryPeer ? (
            <SessionMessagePartyLabel verb={verb} party={primaryPeer.party} onOpen={onOpen} />
          ) : (
            <span className="shrink-0 whitespace-nowrap">{verb}</span>
          )}
          {extraPeers.map(peer => (
            <AgentMessageExtraPeer key={peerKey(peer)} peer={peer} onOpen={onOpen} />
          ))}
        </>
      ) : (
        <>
          {primaryPeer ? (
            <span style={{ color: primaryPeer.writerInk }} className={WRITER_PARTY_CLASS}>
              <SessionMessagePartyLabel verb="" party={primaryPeer.party} onOpen={onOpen} />
            </span>
          ) : null}
          <span className="shrink-0 whitespace-nowrap">{verb}</span>
          <span className="min-w-0 shrink truncate font-medium text-fg-strong" dir="auto">
            {self.label}
          </span>
        </>
      )}
      <SessionMessageTime timestampMs={item.timestampMs} />
    </div>
  );
}

function AgentMessageBubbleBody({
  item,
  content,
  primaryPeer,
  showHeld,
  onOpen,
}: {
  item: AgentMessageItem;
  content: AgentMessageContent;
  primaryPeer: AgentMessagePeerView | null;
  showHeld: boolean;
  onOpen?: SessionMessageOpen;
}) {
  const locale = useLocale();
  const { contentRef, clampable, clamped, expanded, toggle } = useMessageClamp();
  const renderContext = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();

  const attachments =
    item.source === "received" && content.sourceMessage
      ? userMessageAttachmentItems(
          content.sourceMessage.content,
          content.sourceMessage.metadata,
          renderContext?.workspaceId ?? "",
          renderContext?.sessionId ?? "",
          computerId,
          locale
        )
      : [];
  const noReply =
    item.source === "received" && primaryPeer
      ? sessionPartyNoReply(primaryPeer.party, locale)
      : null;
  const subdued = content.delivery === "superseded";
  const showTruncated = item.source === "reply" && content.truncated;

  return (
    <>
      <AgentMessageStatusChips item={item} content={content} showHeld={showHeld} />
      <div
        ref={contentRef}
        data-testid="agent-message-body"
        data-clamped={clamped || undefined}
        className={cn(
          "min-w-0 [overflow-wrap:anywhere]",
          subdued ? "text-subtle [&_*]:text-subtle" : null,
          clamped ? MESSAGE_CLAMPED_CLASS : null
        )}
      >
        <AgentMessageBodyContent item={item} content={content} />
      </div>
      <MessageClampToggle
        clampable={clampable}
        expanded={expanded}
        onToggle={toggle}
        testId="agent-message-clamp-toggle"
        className="-ml-1 self-start"
      />
      {attachments.length > 0 ? (
        <SessionAttachmentGallery items={attachments} className="mt-1.5 mb-0 self-start" />
      ) : null}
      {noReply ? (
        <p
          className="mt-1 text-transcript-caption text-subtle [overflow-wrap:anywhere]"
          data-testid="session-message-no-reply"
        >
          {noReply}
        </p>
      ) : null}
      {showTruncated ? (
        <span
          className="mt-1.5 flex items-center gap-1.5 border-t border-line-soft pt-1.5 text-transcript-caption text-subtle"
          data-testid="session-reply-truncated"
        >
          <Scissors aria-hidden="true" className="size-3 text-faint" />
          {m.transcript_messages_reply_truncated({}, { locale })}
          {primaryPeer && canOpenSessionParty(primaryPeer.party) && onOpen ? (
            <>
              <span aria-hidden="true">·</span>
              <Button
                type="button"
                variant="link"
                size="xs"
                onClick={event =>
                  onOpen(primaryPeer.party, { newWindow: event.metaKey || event.ctrlKey })
                }
                className="h-auto px-0 text-transcript-caption text-fg-2"
                data-testid="session-reply-read-full"
              >
                {m.transcript_messages_read_the_full_turn({}, { locale })}
              </Button>
            </>
          ) : null}
        </span>
      ) : null}
    </>
  );
}

function AgentMessageWaitingNote({
  item,
  selfLabel,
  primaryPeer,
  firstPeer,
}: {
  item: AgentMessageItem;
  selfLabel: string;
  primaryPeer: AgentMessagePeerView | null;
  firstPeer: AgentMessagePeer | undefined;
}) {
  const locale = useLocale();
  if (item.wait !== "open" || item.send === "failed" || item.send === "sending") return null;

  const readerName =
    item.direction === "out"
      ? primaryPeer && firstPeer
        ? peerReadableName(primaryPeer.party, firstPeer, locale)
        : ""
      : selfLabel;
  if (!readerName) return null;

  return (
    <p data-testid="agent-message-waiting" className="mt-1 text-transcript-caption text-subtle">
      {m.transcript_messages_agent_not_answered_yet({ name: readerName }, { locale })}
    </p>
  );
}

/**
 * One neutral chat bubble in the messages drawer: 28 px face, "{writer} asks|answers|tells {reader}",
 * optional question box or context line, Markdown body with clamp, files, status chips and waiting note.
 */
export function AgentMessageBubble({
  item,
  content,
  self,
  quote,
  quotePreview,
  continues,
  rung,
  onTarget,
  onOpen,
}: AgentMessageBubbleProps) {
  const firstPeer = item.peers[0];
  const peerView = useAgentMessagePeer(firstPeer ?? EMPTY_PEER, content.profileId);
  const reduced = useReducedMotionConfig();

  const primaryPeer = firstPeer ? peerView : null;
  const extraPeers = item.peers.slice(1);
  const outgoing = item.direction === "out";
  const showHeld =
    item.held &&
    item.send !== "failed" &&
    (primaryPeer?.paused ?? false) &&
    (item.wait === null || item.wait === "open");

  return (
    <article
      data-testid="agent-message-bubble"
      data-item-key={item.key}
      data-message-id={item.key}
      data-direction={item.direction}
      data-ring={rung ? "true" : undefined}
      className={cn(
        "flex gap-2.5 px-5",
        outgoing && "flex-row-reverse",
        continues ? "pt-1" : "pt-5"
      )}
    >
      <div className="w-7 shrink-0 pt-0.5">
        {continues ? null : (
          <AgentMessageFace direction={item.direction} self={self} primaryPeer={primaryPeer} />
        )}
      </div>
      <div
        className={cn("flex max-w-[82%] min-w-0 flex-col", outgoing ? "items-end" : "items-start")}
      >
        {continues ? null : (
          <AgentMessageHeader
            item={item}
            self={self}
            primaryPeer={primaryPeer}
            extraPeers={extraPeers}
            onOpen={onOpen}
          />
        )}
        <div
          className={cn(
            "max-w-full rounded-xl px-3.5 py-2.5 text-small-body leading-relaxed text-fg",
            outgoing ? "bg-surface-2" : "bg-surface-2/50",
            !continues && (outgoing ? "rounded-tr-xs" : "rounded-tl-xs"),
            rung && "ring-2 ring-line-focus",
            !reduced && "transition-shadow duration-slow"
          )}
        >
          {quote ? (
            <AgentMessageQuote
              quote={quote}
              preview={quotePreview}
              selfLabel={self.label}
              onTarget={onTarget}
            />
          ) : null}
          <DisclosureOwner id={item.key}>
            <AgentMessageBubbleBody
              item={item}
              content={content}
              primaryPeer={primaryPeer}
              showHeld={showHeld}
              onOpen={onOpen}
            />
          </DisclosureOwner>
        </div>
        <AgentMessageWaitingNote
          item={item}
          selfLabel={self.label}
          primaryPeer={primaryPeer}
          firstPeer={firstPeer}
        />
      </div>
    </article>
  );
}
