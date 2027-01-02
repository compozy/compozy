/**
 * The head of the devbox transcript: the copied earlier conversation in the inherited
 * conversation pattern (collapsed by default so arrival stays in the first viewport), the move
 * divider with its structured detail popover, the arrival notice, and any post-arrival failure.
 */
import type { SessionMoveArrivalLine } from "@compozy/client-core/transcript";
import { Info } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { Marker, TranscriptDisclosure } from "@compozy/ui";

import { protoHref } from "@protohq/cli";

import { SessionAttachmentGallery } from "@/systems/session/components/session-attachment-gallery";
import {
  SessionMoveArrivalDetail,
  SessionMoveArrivalNotice,
} from "@/systems/session/components/session-move-arrival-notice";
import { SessionMoveDivider } from "@/systems/session/components/session-move-divider";
import type { SessionAttachmentItem } from "@/systems/session/lib/session-attachment-items";
import {
  MOVE_CAPTURE,
  MOVE_MACBOOK,
  MOVE_WRITERS,
} from "@/systems/session/mocks/session-move-fixtures";

import { UserTurn } from "../always-on-agents-shared/transcript";
import { AgentBlock, type HandoffTurn } from "../session-machine-handoff-shared/handoff-transcript";
import { DEVBOX, DEVBOX_CWD } from "./arrived-fixtures";

export interface EarlierConversationProps {
  turns: readonly HandoffTurn[];
  /** Copied rows before the gap of a truncated copy (the first ask). */
  firstTurns?: readonly HandoffTurn[];
  /** Items left out of a long copy. */
  notCopied?: number;
  /** Attachments shown above one user turn, keyed by turn id. */
  attachments?: Readonly<Record<string, readonly SessionAttachmentItem[]>>;
  defaultExpanded?: boolean;
}

function TurnRows({ turns, attachments }: Pick<EarlierConversationProps, "turns" | "attachments">) {
  return turns.map(turn =>
    turn.role === "user" ? (
      <div className="flex flex-col" key={turn.id}>
        {attachments?.[turn.id] ? <SessionAttachmentGallery items={attachments[turn.id]!} /> : null}
        <UserTurn>{turn.text}</UserTurn>
      </div>
    ) : (
      <AgentBlock key={turn.id} turn={turn} />
    )
  );
}

/** "Earlier on MacBook": the copied transcript, read-only, on a hairline gutter. */
export function EarlierConversation({
  turns,
  firstTurns = [],
  notCopied = 0,
  attachments,
  defaultExpanded = false,
}: EarlierConversationProps) {
  const [expanded, setExpanded] = useState(defaultExpanded);
  const copied = firstTurns.length + turns.length;
  const label =
    notCopied > 0
      ? `Earlier on ${MOVE_MACBOOK.name} · ${copied} messages copied`
      : `Earlier on ${MOVE_MACBOOK.name} · ${copied} messages`;
  return (
    <section aria-label="Earlier conversation" className="flex flex-col">
      <TranscriptDisclosure
        expanded={expanded}
        icon={null}
        label={label}
        onToggle={() => setExpanded(value => !value)}
        variant="turn"
      />
      {expanded ? (
        <div className="mt-3 flex flex-col gap-5 border-s border-line-soft ps-5">
          <TurnRows attachments={attachments} turns={firstTurns} />
          {notCopied > 0 ? (
            <Marker data-testid="session-move-truncated" icon={<Info />}>
              <b>{notCopied.toLocaleString("en-US")} earlier items were not copied.</b> The copy
              keeps the first message and the newest part of the conversation.
            </Marker>
          ) : null}
          <TurnRows attachments={attachments} turns={turns} />
        </div>
      ) : null}
    </section>
  );
}

/** The MacBook side of the divider opens the read-only moved copy (screen 03). */
const openMovedCopy = () =>
  window.location.assign(protoHref("session-machine-handoff-03-moved-copy"));

export interface ArrivedHeadProps {
  earlier: EarlierConversationProps;
  lines?: readonly SessionMoveArrivalLine[];
  detailOpen?: boolean;
  /** Post-arrival failure notice (e.g. first turn failed), placed below the arrival notice. */
  notice?: ReactNode;
}

/** Earlier conversation, then "Session moved · MacBook → devbox", then arrival notice and failure. */
export function ArrivedHead({ earlier, lines, detailOpen = false, notice }: ArrivedHeadProps) {
  return (
    <>
      <EarlierConversation {...earlier} />
      <div className="flex flex-col gap-2">
        <SessionMoveDivider
          detail={
            <SessionMoveArrivalDetail
              capture={MOVE_CAPTURE}
              durationLabel="4.7 s"
              from={MOVE_MACBOOK}
              onOpenSource={openMovedCopy}
              source={MOVE_MACBOOK.name}
              stopped={MOVE_WRITERS}
              to={DEVBOX}
              whenLabel="22:41"
            />
          }
          detailOpen={detailOpen}
          from={MOVE_MACBOOK}
          onOpen={side => {
            if (side === "from") openMovedCopy();
          }}
          reachable={{ from: true, to: false }}
          to={DEVBOX}
        />
        <SessionMoveArrivalNotice
          capture={MOVE_CAPTURE}
          cwd={DEVBOX_CWD}
          lines={lines}
          source={MOVE_MACBOOK.name}
          target={DEVBOX.name}
        />
      </div>
      {notice}
    </>
  );
}
