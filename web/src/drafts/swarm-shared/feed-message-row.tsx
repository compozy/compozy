/**
 * Flat message row for S8 Messages feed (no card box, no hairline between messages).
 * Spacing rhythm: 16 px between author runs, 8 px inside an author run (consecutive
 * messages within 5 minutes). Inside a run with different recipients, avatar and author
 * name appear once while following messages show only the compact meta line
 * (`-> recipient`, kind tag, `#n`, time) aligned with the body.
 */
import "./swarm.css";

import { AlertCircle, CornerUpLeft, Info } from "@compozy/ui/icons";

import { Marker, Pill, StateGlyph, cn } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { FeedMessageBody } from "./feed-message-body";
import { formatNotWokenReason } from "./fixtures/messages";
import type { SwarmMessage, SwarmMessageKind } from "./model";
import { FeedClockTime } from "./swarm-time";

export interface FeedMessageRowProps {
  message: SwarmMessage;
  quotedMessage?: SwarmMessage;
  /** True when this message continues the previous author run within 5 minutes. */
  continued?: boolean;
  /** True when this continued message addresses the same recipients as the previous message. */
  sameRecipientsAsPrev?: boolean;
  /** True when this starts a new author run (adds 16 px spacing above, no hairline). */
  separated?: boolean;
  faded?: boolean;
  flashing?: boolean;
  marked?: boolean;
  highlightQuery?: string;
  onJumpToSeq?: (seq: number) => void;
  onSelectMember?: (name: string) => void;
}

const KIND_LABELS: Partial<Record<SwarmMessageKind, string>> = {
  brief: "Brief",
  blocked: "Blocked",
  done: "Done",
};

const MAX_RECIPIENTS = 3;

function InlineRecipients({
  recipients,
  onSelectMember,
}: {
  recipients: readonly string[];
  onSelectMember?: (name: string) => void;
}) {
  if (recipients.length === 0) return null;
  const isAll = recipients.includes("all");
  const shown = isAll ? [] : recipients.slice(0, MAX_RECIPIENTS);
  const extra = isAll ? 0 : Math.max(0, recipients.length - MAX_RECIPIENTS);

  return (
    <span className="inline-flex min-w-0 items-center gap-1 truncate text-micro text-subtle">
      <span aria-hidden="true">→</span>
      {isAll ? (
        <span className="text-muted-foreground">everyone</span>
      ) : (
        <span className="inline-flex min-w-0 items-center gap-1 truncate">
          {shown.map((name, idx) => (
            <span className="inline-flex items-center" key={name}>
              <button
                className="truncate text-muted-foreground outline-none hover:text-fg hover:underline focus-visible:shadow-focus-ring"
                onClick={() => onSelectMember?.(name)}
                type="button"
              >
                {name}
              </button>
              {idx < shown.length - 1 ? <span aria-hidden="true">,&nbsp;</span> : null}
            </span>
          ))}
          {extra > 0 ? (
            <span className="shrink-0 text-subtle" title={recipients.join(", ")}>
              +{extra}
            </span>
          ) : null}
        </span>
      )}
    </span>
  );
}

export function FeedMessageRow({
  message,
  quotedMessage,
  continued = false,
  sameRecipientsAsPrev = true,
  separated = false,
  faded = false,
  flashing = false,
  marked = false,
  highlightQuery,
  onJumpToSeq,
  onSelectMember,
}: FeedMessageRowProps) {
  if (message.kind === "system") {
    return (
      <div
        className={cn(
          "transition-opacity duration-fast ease-out",
          separated ? "pt-4" : "pt-2",
          faded && "opacity-30"
        )}
        data-message-seq={message.seq}
      >
        <Marker icon={<Info aria-hidden="true" className="size-3" />}>
          <span className="mr-1.5 font-mono text-mono-id text-faint">#{message.seq}</span>
          {message.text}
        </Marker>
      </div>
    );
  }

  const kindLabel = KIND_LABELS[message.kind];
  const isError = message.kind === "error";
  const isOperator = message.author.kind === "operator";
  const showContinuedMeta = continued && !sameRecipientsAsPrev;
  const notWoken = message.wakeResult?.notWoken ?? [];
  const hasFooter = Boolean(message.captures?.length) || notWoken.length > 0;
  const kindBadge = isError ? (
    <span className="inline-flex shrink-0 items-center gap-1 text-micro font-medium text-destructive">
      <StateGlyph size="sm" state="failed" still />
      <span>Failed</span>
    </span>
  ) : kindLabel ? (
    <Pill className="shrink-0" size="xs" tone="neutral">
      {kindLabel}
    </Pill>
  ) : null;

  return (
    <article
      className={cn(
        "relative grid grid-cols-[24px_minmax(0,1fr)] gap-x-2.5 rounded-md px-1 transition-opacity duration-fast ease-out",
        continued ? "pt-2" : separated ? "pt-4" : "pt-1",
        faded && "opacity-30"
      )}
      data-continued={continued ? "true" : undefined}
      data-marked={marked ? "true" : undefined}
      data-message-seq={message.seq}
      data-slot="swarm-feed-message"
    >
      {flashing ? (
        <span
          aria-hidden="true"
          className="swarm-jump-ring pointer-events-none absolute -inset-px z-10 rounded-md ring-1 ring-line-strong"
        />
      ) : null}
      {marked && !flashing ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute -inset-px z-10 rounded-md bg-surface-2/40 ring-1 ring-line-strong"
        />
      ) : null}

      <div className="self-start pt-0.5">
        {!continued ? (
          <AgentAvatar
            appearance={{
              avatar: "generated",
              seed: isOperator ? "operator-you" : message.author.name,
            }}
            label={isOperator ? "You" : message.author.name}
            quietIdle
            size={24}
            still
          />
        ) : null}
      </div>

      <div className="flex min-w-0 flex-col gap-1">
        {!continued ? (
          <div className="flex min-w-0 items-center gap-1.5">
            <button
              className="max-w-[24ch] shrink-0 truncate text-small-body font-medium text-fg-strong outline-none hover:underline focus-visible:shadow-focus-ring"
              onClick={() => onSelectMember?.(message.author.name)}
              title={isOperator ? "You" : message.author.name}
              type="button"
            >
              {isOperator ? "You" : message.author.name}
            </button>
            <InlineRecipients onSelectMember={onSelectMember} recipients={message.recipients} />
            {kindBadge}
            <span className="ml-auto flex shrink-0 items-center gap-1.5 text-micro text-subtle">
              <span className="font-mono text-mono-id text-subtle tabular-nums">
                #{message.seq}
              </span>
              <FeedClockTime className="text-micro text-subtle" iso={message.time} />
            </span>
          </div>
        ) : showContinuedMeta ? (
          <div className="flex min-w-0 items-center gap-1.5">
            <InlineRecipients onSelectMember={onSelectMember} recipients={message.recipients} />
            {kindBadge}
            <span className="ml-auto flex shrink-0 items-center gap-1.5 text-micro text-subtle">
              <span className="font-mono text-mono-id text-subtle tabular-nums">
                #{message.seq}
              </span>
              <FeedClockTime className="text-micro text-subtle" iso={message.time} />
            </span>
          </div>
        ) : null}

        {quotedMessage ? (
          <button
            className="flex w-full items-center gap-1.5 border-l-2 border-line-strong py-0.5 pl-2 text-left text-micro text-muted-foreground outline-none transition-colors hover:text-fg focus-visible:shadow-focus-ring"
            data-testid={`message-quote-${message.seq}`}
            onClick={() => onJumpToSeq?.(quotedMessage.seq)}
            type="button"
          >
            <CornerUpLeft aria-hidden="true" className="size-3 shrink-0 text-subtle" />
            <span className="shrink-0 font-mono text-mono-id text-subtle">
              #{quotedMessage.seq}
            </span>
            <span className="shrink-0 font-medium text-fg-2">{quotedMessage.author.name}</span>
            <span className="min-w-0 flex-1 truncate">{quotedMessage.text}</span>
          </button>
        ) : null}

        {continued && sameRecipientsAsPrev ? (
          <div className="flex items-start gap-2">
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              {kindBadge}
              <FeedMessageBody
                highlightQuery={highlightQuery}
                onJumpToSeq={onJumpToSeq}
                onSelectMember={onSelectMember}
                text={message.text}
                tone="default"
              />
            </div>
            <span className="flex shrink-0 items-center gap-1.5 pt-0.5 text-micro text-faint">
              <span className="font-mono text-mono-id tabular-nums">#{message.seq}</span>
              <FeedClockTime className="text-micro text-faint" iso={message.time} />
            </span>
          </div>
        ) : (
          <FeedMessageBody
            highlightQuery={highlightQuery}
            onJumpToSeq={onJumpToSeq}
            onSelectMember={onSelectMember}
            text={message.text}
            tone="default"
          />
        )}

        {hasFooter ? (
          <div className="flex flex-col gap-1 pt-0.5">
            {message.captures && message.captures.length > 0 ? (
              <div className="flex flex-wrap gap-2">
                {message.captures.map(cap => (
                  <figure
                    className="m-0 flex items-center gap-2 rounded-sm border border-line bg-canvas-soft px-2 py-1"
                    key={cap.id}
                  >
                    <img
                      alt={cap.caption}
                      className="h-9 w-14 rounded-xxs object-cover"
                      src={cap.src}
                    />
                    <figcaption className="flex min-w-0 flex-col">
                      <span className="max-w-44 truncate text-micro font-medium text-fg">
                        {cap.caption}
                      </span>
                      <span className="text-micro text-subtle tabular-nums">
                        {cap.width}×{cap.height}
                      </span>
                    </figcaption>
                  </figure>
                ))}
              </div>
            ) : null}

            {notWoken.length > 0 ? (
              <div
                className="flex flex-col gap-0.5 text-micro text-muted-foreground"
                data-testid={`message-not-woken-${message.seq}`}
              >
                {notWoken.map(entry => (
                  <span
                    className="flex items-center gap-1.5"
                    key={`${entry.name}-${entry.reason}`}
                  >
                    <AlertCircle aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                    <span>{formatNotWokenReason(entry.name, entry.reason)}</span>
                  </span>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </article>
  );
}
