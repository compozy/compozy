import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import type { KeyboardEvent } from "react";

import { cn } from "../../../lib/utils";
import { TalkKindIcon } from "./talk-kinds";
import { type LadderColumns, ladderStep } from "./talk-ladder-model";
import { namesText } from "./talk-texts";
import type { RenderTalkMark, TalkMessage, TalkParticipant } from "./talk-types";

const LINE_Y = 22;
const AUTHOR_PX = 20;
const READER_PX = 16;
/** Free part between the head of an arrow and the middle of the reader. */
const TIP_PX = 11;

export interface TalkLadderRowProps {
  message: TalkMessage;
  columns: LadderColumns | null;
  people: ReadonlyMap<string, TalkParticipant>;
  clock: string;
  selected: boolean;
  locale: Locale;
  renderMark: RenderTalkMark;
  tabIndex: number;
  registerRow: (element: HTMLButtonElement | null) => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
  onSelect: (seq: number) => void;
}

function inkOf(message: TalkMessage, people: TalkLadderRowProps["people"]): string {
  if (message.kind === "problem") return "var(--color-destructive)";
  const self = [message.from, ...message.to].some(id => people.get(id)?.self);
  if (self) return "var(--color-attn)";
  return people.get(message.from)?.color ?? "var(--color-subtle)";
}

function Face({
  id,
  x,
  size,
  renderMark,
}: {
  id: string;
  x: number;
  size: number;
  renderMark: RenderTalkMark;
}) {
  return (
    <span
      className="absolute grid place-items-center rounded-pill bg-canvas text-attn"
      style={{ left: x - size / 2, top: LINE_Y - size / 2, width: size, height: size }}
    >
      {renderMark(id, size)}
    </span>
  );
}

function Arrows({
  message,
  columns,
  people,
  renderMark,
}: Pick<TalkLadderRowProps, "message" | "people" | "renderMark"> & { columns: LadderColumns }) {
  const ink = inkOf(message, people);
  const { from, to } = ladderStep(message, columns);
  const own = new Set(columns.participants.map(item => item.id));
  return (
    <span aria-hidden="true" className="relative block" style={{ height: LINE_Y * 2 }}>
      <svg className="absolute inset-0 overflow-visible" height={LINE_Y * 2} width={columns.width}>
        {to.map(end => {
          const way = end > from ? 1 : -1;
          const tip = end - way * TIP_PX;
          return (
            <g fill="none" key={end} stroke={ink} strokeWidth={1.5}>
              <line x1={from} x2={tip} y1={LINE_Y} y2={LINE_Y} />
              <path
                d={`M ${tip - way * 5} ${LINE_Y - 4} L ${tip} ${LINE_Y} L ${tip - way * 5} ${LINE_Y + 4}`}
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </g>
          );
        })}
      </svg>
      {message.to.map(id =>
        own.has(id) && id !== message.from ? (
          <Face id={id} key={id} renderMark={renderMark} size={READER_PX} x={columns.xOf(id)} />
        ) : null
      )}
      <Face id={message.from} renderMark={renderMark} size={AUTHOR_PX} x={from} />
    </span>
  );
}

/** One message: its time, a step from the author to the readers, and its words. */
export function TalkLadderRow({
  message,
  columns,
  people,
  clock,
  selected,
  locale,
  renderMark,
  tabIndex,
  registerRow,
  onKeyDown,
  onSelect,
}: TalkLadderRowProps) {
  const nameOf = (id: string) => people.get(id)?.name ?? id;
  const readers = message.to.map(nameOf);
  return (
    <button
      aria-current={selected ? "true" : undefined}
      className={cn(
        "relative -mx-2 grid w-[calc(100%+1rem)] grid-cols-[var(--ladder)] items-start gap-x-3 rounded-md px-2 text-left outline-none",
        "transition-colors duration-fast ease-out hover:bg-surface-2/60 focus-visible:shadow-focus-inset",
        selected && "bg-surface-2"
      )}
      data-message={message.seq}
      onClick={() => onSelect(message.seq)}
      onKeyDown={onKeyDown}
      ref={registerRow}
      tabIndex={tabIndex}
      type="button"
    >
      <span className="pt-3.5 text-meta text-subtle tabular-nums">{clock}</span>
      {columns ? (
        <Arrows columns={columns} message={message} people={people} renderMark={renderMark} />
      ) : null}
      <span className="flex min-w-0 flex-col gap-0.5 py-3">
        <span className="flex items-start gap-1.5 text-meta text-muted-foreground">
          <TalkKindIcon className="mt-px" kind={message.kind} />
          <span className="min-w-0" title={readers.join(", ")}>
            <span className="font-medium text-fg-2">{nameOf(message.from)}</span>
            {readers.length > 0
              ? ` ${m.ui_trace_charts_to_readers({ names: namesText(readers, locale) }, { locale })}`
              : null}
          </span>
        </span>
        <span
          className={cn(
            "text-small-body wrap-anywhere",
            message.kind === "note" ? "text-muted-foreground" : "text-fg"
          )}
          dir="auto"
        >
          {message.headline}
        </span>
      </span>
    </button>
  );
}
