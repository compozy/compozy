import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner, TalkKindIcon } from "@compozy/ui";
import { ArrowLeft, UserRound, Waypoints, X } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import { useTeamPart } from "../../../hooks/use-team-part";
import { isOperator } from "../../../lib/team-run/activity-people";
import {
  authorText,
  readersText,
  type ConversationTalk,
} from "../../../lib/team-run/conversation-talk";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamMessage } from "../../../lib/team-run/conversation-types";
import { MarkLadder } from "../activity/messages-view";
import { LongText } from "../parts/long-text";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";
import { MessageFigures } from "./message-images";
import { MessageReceipts } from "./message-receipts";

/** The author, the readers and the time. A message without a time keeps its readers. */
function ReaderHead({ message, talk }: { message: TeamMessage; talk: ConversationTalk }) {
  const locale = useLocale();
  const { from, to, at, kind } = message;
  const readers = readersText(to, locale);
  return (
    <>
      {isOperator(from) ? (
        <span className="grid size-9 shrink-0 place-items-center rounded-pill bg-surface-2">
          <UserRound aria-hidden="true" className="size-4.5" />
        </span>
      ) : (
        <MemberMark name={from} provider={talk.personOf.get(from)?.provider} size={36} />
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="text-body font-medium wrap-anywhere text-fg-strong">
          {authorText(message, locale)}
        </span>
        <span className="text-meta text-muted-foreground tabular-nums">
          {at === undefined
            ? `${m.swarm_conversation_to({}, { locale })} ${readers}`
            : m.swarm_conversation_to_at(
                { readers, time: formatTeamClock(at, locale) },
                { locale }
              )}
        </span>
      </div>
      {kind === "system" ? null : <TalkKindIcon kind={kind} withWord />}
    </>
  );
}

function MessageContent({
  message,
  talk,
  onSelect,
}: {
  message: TeamMessage;
  talk: ConversationTalk;
  onSelect: (number: number) => void;
}) {
  const locale = useLocale();
  const { number, headline, body, images, receipts } = message;
  // The size limit of the list can remove images. The part of the message has all of them.
  const part = useTeamPart("text", body.truncated ? body.part : undefined);
  const complete = part.content?.images ?? [];
  const thread = talk.threadOf.get(number) ?? [];
  const threadTitle = m.swarm_conversation_thread({}, { locale });
  return (
    <>
      <h2 className="m-0 text-heading font-medium text-balance wrap-anywhere text-fg-strong">
        {headline}
      </h2>
      {body.truncated || body.text.trim() !== headline ? (
        <LongText className="max-w-prose text-body text-fg-2" complete key={number} text={body} />
      ) : null}
      <MessageFigures images={complete.length > 0 ? complete : images} />
      <MessageReceipts receipts={receipts} />
      {thread.length > 1 ? (
        <section
          aria-label={threadTitle}
          className="flex min-w-0 flex-col gap-2 border-t border-line-soft pt-4"
        >
          <SectionHead count={thread.length} icon={Waypoints} title={threadTitle} />
          <MarkLadder
            hideFilter
            marks={thread}
            onSelect={onSelect}
            people={talk.people}
            selected={number}
          />
        </section>
      ) : null}
    </>
  );
}

function LoadingMessage() {
  const locale = useLocale();
  return (
    <p className="m-0 flex items-center gap-2 text-meta text-muted-foreground" role="status">
      <Spinner aria-hidden="true" className="size-3.5" />
      {m.swarm_conversation_message_loading({}, { locale })}
    </p>
  );
}

export interface MessageReaderProps {
  number: number;
  /** Absent while the program sends the page of the message. */
  message?: TeamMessage;
  talk: ConversationTalk;
  onSelect: (number: number) => void;
  onClose: () => void;
}

/** One message with its complete text. It covers a narrow chat, and stands beside a wide one. */
export function MessageReader({ number, message, talk, onSelect, onClose }: MessageReaderProps) {
  const locale = useLocale();
  const rootRef = useRef<HTMLElement>(null);
  useEffect(() => {
    rootRef.current?.focus({ preventScroll: true });
    rootRef.current?.parentElement?.scrollTo({ top: 0 });
  }, [number]);
  return (
    <article
      aria-label={
        message
          ? m.swarm_conversation_message_of({ author: authorText(message, locale) }, { locale })
          : m.swarm_conversation_message_loading({}, { locale })
      }
      className="flex min-w-0 flex-col gap-5 outline-none"
      data-testid="team-message-reader"
      onKeyDown={event => {
        if (event.key !== "Escape" || event.defaultPrevented) return;
        event.stopPropagation();
        onClose();
      }}
      ref={rootRef}
      tabIndex={-1}
    >
      <Button
        className="-ml-2.5 self-start @min-[56rem]/team-panel:hidden"
        onClick={onClose}
        size="sm"
        type="button"
        variant="quiet"
      >
        <ArrowLeft aria-hidden="true" />
        {m.swarm_conversation_back({}, { locale })}
      </Button>
      <header className="flex items-center gap-3">
        {message ? <ReaderHead message={message} talk={talk} /> : <LoadingMessage />}
        <Button
          aria-label={m.swarm_conversation_close_message({}, { locale })}
          className="-mr-1.5 ml-auto hidden @min-[56rem]/team-panel:inline-flex"
          onClick={onClose}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      {message ? <MessageContent message={message} onSelect={onSelect} talk={talk} /> : null}
    </article>
  );
}
