import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, TalkKindIcon } from "@compozy/ui";
import { CircleHelp, FileText, Reply, UserRound, Waypoints } from "@compozy/ui/icons";

import { isOperator } from "../../../lib/team-run/activity-people";
import {
  authorText,
  needsOperator,
  readerText,
  type ConversationTalk,
} from "../../../lib/team-run/conversation-talk";
import { formatTeamClock } from "../../../lib/team-run/format";
import type { TeamMessage } from "../../../lib/team-run/conversation-types";
import { MemberMark } from "../parts/member-mark";
import { MessageThumbs } from "./message-images";
import { MessageReceipts } from "./message-receipts";

/** A longer text is a report. The chat then has a button that opens it. */
const REPORT_FROM = 700;

/** Readers with a name before the others become a number. */
const READERS = 3;

/** The moves of the chat. */
export interface ConversationMoves {
  /** Opens the message in the reader. */
  open: (message: TeamMessage) => void;
  /** Shows the message in the list. */
  jump: (number: number) => void;
  openMember: (name: string) => void;
  /** Goes to the controls that answer this question. */
  answer: (number: number) => void;
}

function KindTag({ message, asks }: { message: TeamMessage; asks: boolean }) {
  const locale = useLocale();
  if (asks) {
    return (
      <span className="inline-flex h-5.5 shrink-0 items-center gap-1.5 rounded-sm bg-attn-tint px-1.75 text-meta font-medium text-attn">
        <CircleHelp aria-hidden="true" className="size-3.5" />
        {m.swarm_conversation_needs_you({}, { locale })}
      </span>
    );
  }
  if (message.kind === "note" || message.kind === "system") return null;
  return (
    <TalkKindIcon className="h-5.5 rounded-sm bg-current/13 px-1.75" kind={message.kind} withWord />
  );
}

function Readers({ names }: { names: readonly string[] }) {
  const locale = useLocale();
  if (names.length === 0) return null;
  const more = names.length - READERS;
  return (
    <p className="m-0 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-meta text-subtle">
      {m.swarm_conversation_to({}, { locale })}
      {names.slice(0, READERS).map(name => (
        <span className="inline-flex items-center gap-1.5 text-fg-2" key={name}>
          {isOperator(name) ? (
            <UserRound aria-hidden="true" className="size-3.5" />
          ) : (
            <MemberMark name={name} size={16} />
          )}
          {readerText(name, locale)}
        </span>
      ))}
      {more > 0 ? (
        <span title={names.slice(READERS).join(", ")}>
          {m.swarm_conversation_more_readers({ count: more }, { locale })}
        </span>
      ) : null}
    </p>
  );
}

interface QuoteProps {
  /** Number of the message that this one answers. */
  number: number;
  talk: ConversationTalk;
  onJump: (number: number) => void;
}

function quoteLabel(parent: TeamMessage | undefined, locale: Locale): string {
  if (!parent) return m.swarm_conversation_earlier_message({}, { locale });
  return m.swarm_conversation_go_to_message(
    { author: authorText(parent, locale), text: parent.headline },
    { locale }
  );
}

/** What the message answers. The edge has the color of its author. */
function Quote({ number, talk, onJump }: QuoteProps) {
  const locale = useLocale();
  const parent = talk.messages.get(number);
  const label = quoteLabel(parent, locale);
  const color = parent ? talk.personOf.get(parent.from)?.color : undefined;
  return (
    <button
      aria-label={label}
      className="grid min-w-0 gap-px rounded-sm border-l-2 bg-surface-2/70 py-1.5 pr-2.5 pl-2.5 text-left text-meta outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset"
      onClick={() => onJump(number)}
      style={{ borderLeftColor: color ?? "var(--color-line-strong)" }}
      type="button"
    >
      {parent ? (
        <>
          <span className="font-medium text-fg-2">{authorText(parent, locale)}</span>
          <span className="truncate text-muted-foreground">{parent.headline}</span>
        </>
      ) : (
        <span className="text-muted-foreground">{label}</span>
      )}
    </button>
  );
}

interface MessageActionsProps {
  message: TeamMessage;
  asks: boolean;
  threadSize: number;
  moves: ConversationMoves;
}

function MessageActions({ message, asks, threadSize, moves }: MessageActionsProps) {
  const locale = useLocale();
  const report = message.body.truncated || message.body.text.length > REPORT_FROM;
  if (!asks && !report && threadSize < 2) return null;
  const open = () => moves.open(message);
  return (
    <span className="flex flex-wrap items-center gap-2 pt-0.5">
      {asks ? (
        <Button
          onClick={() => moves.answer(message.number)}
          size="sm"
          type="button"
          variant="primary"
        >
          <Reply aria-hidden="true" />
          {m.swarm_conversation_answer({}, { locale })}
        </Button>
      ) : null}
      {report ? (
        <Button onClick={open} size="sm" type="button" variant="secondary">
          <FileText aria-hidden="true" />
          {m.swarm_conversation_full_report({}, { locale })}
        </Button>
      ) : null}
      {threadSize > 1 ? (
        <Button
          className={asks || report ? undefined : "-ml-2.5"}
          onClick={open}
          size="sm"
          type="button"
          variant="quiet"
        >
          <Waypoints aria-hidden="true" />
          {m.swarm_conversation_in_thread({ count: threadSize }, { locale })}
        </Button>
      ) : null}
    </span>
  );
}

/** The face of the author. It opens the member view. */
function AuthorMark({
  name,
  talk,
  onOpen,
}: {
  name: string;
  talk: ConversationTalk;
  onOpen: (name: string) => void;
}) {
  const locale = useLocale();
  const person = talk.personOf.get(name);
  return (
    <span className="grid h-11 place-items-center">
      <button
        aria-label={m.swarm_conversation_open_member({ member: name }, { locale })}
        className="rounded-pill outline-none focus-visible:shadow-focus-ring"
        disabled={!person?.canOpen}
        onClick={() => onOpen(name)}
        type="button"
      >
        <MemberMark name={name} provider={person?.provider} size={28} />
      </button>
    </span>
  );
}

/** A line of Swarm itself. Nobody of the team wrote it. */
function SystemLine({ message, onOpen }: { message: TeamMessage; onOpen: () => void }) {
  const locale = useLocale();
  return (
    <article className="flex justify-center" data-message={message.number}>
      <button
        className="max-w-[42rem] rounded-sm px-2 py-1 text-center text-meta wrap-anywhere text-subtle outline-none transition-colors duration-fast ease-out hover:text-fg-2 focus-visible:shadow-focus-inset"
        onClick={onOpen}
        type="button"
      >
        {message.headline}
        {message.at === undefined ? null : (
          <span className="pl-2 tabular-nums">{formatTeamClock(message.at, locale)}</span>
        )}
      </button>
    </article>
  );
}

/** The author, the kind and the time. */
function MessageHead({ message, asks }: { message: TeamMessage; asks: boolean }) {
  const locale = useLocale();
  const { at } = message;
  const author = authorText(message, locale);
  return (
    <header className="flex min-w-0 items-center gap-2">
      <span className="truncate text-small-body font-medium text-fg-strong" title={author}>
        {author}
      </span>
      <KindTag asks={asks} message={message} />
      {at === undefined ? null : (
        <time
          className="ml-auto shrink-0 pl-3 text-meta text-subtle tabular-nums"
          dateTime={new Date(at).toISOString()}
        >
          {formatTeamClock(at, locale)}
        </time>
      )}
    </header>
  );
}

interface MessageContentProps extends Pick<
  MessageBubbleProps,
  "message" | "talk" | "moves" | "above"
> {
  asks: boolean;
}

/** The readers, what the message answers, its one line, and what comes with it. */
function MessageContent({ message, talk, moves, above, asks }: MessageContentProps) {
  const { number, replyTo } = message;
  const open = () => moves.open(message);
  const quoted = replyTo === above ? undefined : replyTo;
  const parent = quoted === undefined ? undefined : talk.messages.get(quoted);
  // The quote already names this reader.
  const readers = message.to.filter(name => name !== parent?.from);
  return (
    <>
      <Readers names={readers} />
      {quoted === undefined ? null : <Quote number={quoted} onJump={moves.jump} talk={talk} />}
      <button
        className="rounded-xs text-left text-body leading-normal wrap-anywhere text-fg outline-none hover:text-fg-strong focus-visible:shadow-focus-ring"
        onClick={open}
        type="button"
      >
        {message.headline}
      </button>
      <MessageThumbs images={message.images} onOpen={open} />
      <MessageActions
        asks={asks}
        message={message}
        moves={moves}
        threadSize={talk.threadOf.get(number)?.length ?? 1}
      />
      {isOperator(message.from) ? <MessageReceipts receipts={message.receipts} /> : null}
    </>
  );
}

export interface MessageBubbleProps {
  message: TeamMessage;
  talk: ConversationTalk;
  moves: ConversationMoves;
  /** Number of the message right above. Its own words are then the quote. */
  above?: number;
  selected: boolean;
  /** The bubble flashes one time after a jump. */
  marked?: boolean;
  onMarkEnd?: () => void;
}

/** One message in the chat: who told whom, one plain line, and what comes with it. */
export function MessageBubble({
  message,
  talk,
  moves,
  above,
  selected,
  marked = false,
  onMarkEnd,
}: MessageBubbleProps) {
  const { number, from } = message;
  if (message.kind === "system") {
    return <SystemLine message={message} onOpen={() => moves.open(message)} />;
  }
  const mine = isOperator(from);
  const asks = needsOperator(message, talk);
  return (
    <article
      aria-current={selected ? "true" : undefined}
      className={cn(
        "group/message grid items-start gap-x-3",
        mine ? "grid-cols-1" : "grid-cols-[1.75rem_minmax(0,1fr)]"
      )}
      data-message={number}
    >
      {mine ? null : <AuthorMark name={from} onOpen={moves.openMember} talk={talk} />}
      <div
        className={cn(
          "relative grid w-fit max-w-[min(100%,42rem)] min-w-[min(100%,20rem)] grid-cols-1 gap-2 rounded-xl px-3.5 py-3 shadow-card transition-colors duration-base ease-out",
          mine ? "justify-self-end bg-surface-2" : "bg-card group-hover/message:bg-surface-2/60",
          selected && "bg-surface-2",
          asks && "bg-attn/7 shadow-none ring-1 ring-attn/38 ring-inset"
        )}
      >
        {marked ? (
          <span
            aria-hidden="true"
            className="panel-feed-cite-flash pointer-events-none absolute inset-0 rounded-xl ring-1 ring-brand ring-inset"
            onAnimationEnd={onMarkEnd}
          />
        ) : null}
        <MessageHead asks={asks} message={message} />
        <MessageContent above={above} asks={asks} message={message} moves={moves} talk={talk} />
      </div>
    </article>
  );
}
