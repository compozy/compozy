"use client";

/**
 * The messages in order. Each row draws who wrote to whom, and its words stand beside the drawing.
 * Based on the AffectUI component "collaboration-stream", clean style. AffectUI owns the original and its licence.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps, CSSProperties } from "react";

import { cn } from "../../../lib/utils";
import { Button } from "../../button";
import { useTalkLadder } from "./hooks/use-talk-ladder";
import { formatChartClock } from "./shared/format";
import type { LadderColumns } from "./talk-ladder-model";
import { TalkLadderRow } from "./talk-ladder-row";
import { messageCountText } from "./talk-texts";
import type { RenderTalkMark, TalkMessage, TalkParticipant } from "./talk-types";

export interface TalkLadderProps extends Omit<ComponentProps<"section">, "children" | "onSelect"> {
  /** Order of the columns. Participants without a message have no column. */
  participants: readonly TalkParticipant[];
  messages: readonly TalkMessage[];
  renderMark: RenderTalkMark;
  /** Number of the selected message. */
  selected?: number | null;
  onSelect: (seq: number) => void;
  /** Leaves out the row of faces that filters the messages. */
  hideFilter?: boolean;
}

function LadderHead({
  columns,
  count,
  only,
  locale,
  renderMark,
  onToggle,
  onShowAll,
}: {
  columns: LadderColumns;
  count: number;
  only: string | null;
  locale: Locale;
  renderMark: RenderTalkMark;
  onToggle: (id: string) => void;
  onShowAll: () => void;
}) {
  const name = [...columns.participants, ...columns.rest].find(item => item.id === only)?.name;
  const messages = messageCountText(count, locale);
  return (
    <div className="grid grid-cols-[var(--ladder)] items-end gap-x-3 pb-2">
      <span />
      <div aria-label={m.ui_trace_charts_only_one({}, { locale })} className="flex" role="group">
        {columns.participants.map(item => (
          <button
            aria-label={item.name}
            aria-pressed={only === item.id}
            className={cn(
              "flex h-9 flex-col items-center justify-between rounded-sm pt-1 outline-none transition-opacity duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset",
              item.self && "text-attn",
              only !== null && only !== item.id && "opacity-40"
            )}
            key={item.id}
            onClick={() => onToggle(item.id)}
            style={{ width: columns.column }}
            title={item.name}
            type="button"
          >
            <span className="grid size-5 place-items-center">{renderMark(item.id, 20)}</span>
            <span
              className="h-0.5 w-3/5 rounded-pill"
              style={{ background: item.self ? "var(--color-attn)" : item.color }}
            />
          </button>
        ))}
        {columns.rest.length > 0 ? (
          <span
            className="grid h-9 place-items-center text-micro text-subtle tabular-nums"
            style={{ width: columns.column }}
            title={columns.rest.map(item => item.name).join(", ")}
          >
            +{columns.rest.length}
          </span>
        ) : null}
      </div>
      <span className="flex min-w-0 items-center justify-between gap-2 pb-1 text-meta text-muted-foreground tabular-nums">
        <span className="truncate">
          {name === undefined
            ? messages
            : m.ui_trace_charts_messages_with({ messages, name }, { locale })}
        </span>
        {only === null ? null : (
          <Button onClick={onShowAll} size="sm" type="button" variant="quiet">
            {m.ui_trace_charts_show_all({}, { locale })}
          </Button>
        )}
      </span>
    </div>
  );
}

/** Messages as steps from their author to their readers. Equal times keep the order of the numbers. */
export function TalkLadder({
  participants,
  messages,
  renderMark,
  selected = null,
  onSelect,
  hideFilter = false,
  className,
  style,
  ...props
}: TalkLadderProps) {
  const locale = useLocale();
  const ladder = useTalkLadder({ participants, messages });
  const { columns, rows, roving } = ladder;
  const people = new Map(participants.map(item => [item.id, item]));
  const grid = columns ? `2.75rem ${columns.width}px minmax(0,1fr)` : "2.75rem minmax(0,1fr)";
  if (messages.length === 0) {
    return (
      <p className={cn("m-0 py-4 text-small-body text-muted-foreground", className)}>
        {m.ui_trace_charts_no_messages({}, { locale })}
      </p>
    );
  }
  return (
    <section
      aria-label={m.ui_trace_charts_ladder_title({}, { locale })}
      className={cn("min-w-0", className)}
      data-slot="talk-ladder"
      ref={ladder.measureRef}
      style={{ ...style, "--ladder": grid } as CSSProperties}
      {...props}
    >
      {columns && !hideFilter ? (
        <LadderHead
          columns={columns}
          count={rows.length}
          locale={locale}
          onShowAll={ladder.showAll}
          onToggle={ladder.toggleOnly}
          only={ladder.only}
          renderMark={renderMark}
        />
      ) : null}
      <div className="relative">
        {columns ? (
          <div aria-hidden="true" className="pointer-events-none absolute inset-y-0 left-14">
            {[...columns.participants, ...columns.rest.slice(0, 1)].map(item => (
              <span
                className="absolute inset-y-0 w-px bg-line-soft"
                key={item.id}
                style={{ left: columns.xOf(item.id) }}
              />
            ))}
          </div>
        ) : null}
        <ol className="relative m-0 flex list-none flex-col p-0">
          {rows.map((message, index) => (
            <li key={message.seq}>
              <TalkLadderRow
                clock={formatChartClock(message.at, locale)}
                columns={columns}
                locale={locale}
                message={message}
                onKeyDown={event => roving.handleKeyDown(event, index)}
                onSelect={seq => {
                  roving.setActiveIndex(index);
                  onSelect(seq);
                }}
                people={people}
                registerRow={roving.registerRow(index)}
                renderMark={renderMark}
                selected={selected === message.seq}
                tabIndex={roving.tabIndexFor(index)}
              />
            </li>
          ))}
        </ol>
      </div>
    </section>
  );
}
